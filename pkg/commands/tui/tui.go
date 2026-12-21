// Package tui registers the dashboard's commands: tui, state, pause, resume.
package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/ekristen/guppi/pkg/api"
	"github.com/ekristen/guppi/pkg/common"
	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/policy"
	"github.com/ekristen/guppi/pkg/state"
	dash "github.com/ekristen/guppi/pkg/tui"
	"github.com/ekristen/guppi/pkg/web"
)

func socketFlag() cli.Flag {
	return &cli.StringFlag{
		Name:    "socket",
		Usage:   "the daemon's control socket",
		Sources: cli.EnvVars("GUPPI_SOCKET"),
	}
}

func socket(c *cli.Command) string {
	if s := c.String("socket"); s != "" {
		return s
	}
	return config.SocketPath()
}

// unreachable is a failure to reach the daemon at all, as opposed to its refusal.
func unreachable(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) || errors.Is(err, os.ErrNotExist)
}

func runTUI(ctx context.Context, c *cli.Command) error {
	return dash.Run(ctx, dash.Options{Socket: socket(c), Rex: !c.Bool("no-rex") && !c.Bool("demo"), Demo: c.Bool("demo")})
}

func runWeb(ctx context.Context, c *cli.Command) error {
	if !c.Bool("demo") && !web.Answers(socket(c)) {
		msg := "no guppi daemon answers on " + socket(c) + " yet; the page retries until one does"
		if hint := web.SocketHint(socket(c)); hint != "" {
			msg = "no guppi daemon answers on " + socket(c) + "; " + hint
		}
		fmt.Fprintln(os.Stderr, "guppi web: "+msg)
	}
	addrs, hosts, err := web.ResolveListens(ctx, c.StringSlice("listen"), c.StringSlice("allow-host"))
	if err != nil {
		return err
	}
	o := web.Options{Socket: socket(c), Writes: c.Bool("allow-writes"), Demo: c.Bool("demo"), Hosts: hosts}
	if o.Demo {
		o.API, o.Writes = web.Demo(ctx, c.Duration("demo-tick")), false
	}
	return web.Serve(ctx, addrs, web.Handler(o), func(addr string) {
		what := "the daemon on " + o.Socket
		if o.Demo {
			what = "a made-up shift"
		}
		fmt.Printf("guppi web: http://%s/ shows %s (Ctrl-C to stop)\n", addr, what)
		host, port, _ := net.SplitHostPort(addr)
		if web.IsTailnet(host) {
			for _, h := range hosts {
				if !strings.Contains(h, ":") && h != host {
					fmt.Printf("  and http://%s/\n", net.JoinHostPort(h, port))
				}
			}
		}
	})
}

func runState(ctx context.Context, c *cli.Command) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	s, err := api.NewClient(socket(c)).Snapshot(ctx)
	if err != nil {
		if unreachable(err) {
			return common.Exit(1, "the guppi daemon isn't running (no answer on "+socket(c)+"); start it with `guppi watch`")
		}
		return err
	}
	if c.Bool("json") {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(s)
	}
	Summary(os.Stdout, s, time.Now())
	return nil
}

func pct(f *float64) string {
	if f == nil {
		return "?"
	}
	return fmt.Sprintf("%.0f%%", *f*100)
}

// Summary writes a short human summary of a snapshot.
func Summary(w io.Writer, s *state.Snapshot, now time.Time) {
	pol := "policy " + s.Policy.Mode
	if s.Policy.Paused {
		pol += ", PAUSED"
	}
	fmt.Fprintf(w, "guppi %s (%s), %s", s.Portfolio, s.Version, pol)
	if !s.PassAt.IsZero() {
		fmt.Fprintf(w, ", last pass %s ago", now.Sub(s.PassAt).Round(time.Second))
	}
	fmt.Fprintln(w)
	b := s.Budget
	gate := "open"
	if len(b.Gate) > 0 {
		gate = "closed: " + strings.Join(b.Gate, "; ")
	}
	fmt.Fprintf(w, "budget: 5h %s, 7d %s (pace %.0f%%), gate %s, working %d/%d\n",
		pct(b.FiveHour), pct(b.SevenDay), b.PaceLine*100, gate, b.Working, b.Cap)
	if s.Error != "" {
		fmt.Fprintf(w, "last pass failed: %s\n", s.Error)
	}
	counts := map[string]int{}
	for _, it := range s.Items {
		counts[strings.TrimPrefix(it.Status, "status/")]++
	}
	var parts []string
	for _, st := range dash.Stages {
		if counts[st] > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", st, counts[st]))
			delete(counts, st)
		}
	}
	for st, n := range counts {
		parts = append(parts, fmt.Sprintf("%s %d", st, n))
	}
	fmt.Fprintf(w, "items: %d active", len(s.Items))
	if len(parts) > 0 {
		fmt.Fprintf(w, " (%s)", strings.Join(parts, ", "))
	}
	fmt.Fprintln(w)
	for _, it := range s.Items {
		if it.Box != "" {
			fmt.Fprintf(w, "  working: %s %s, %s in %s\n", it.Ref, strings.TrimPrefix(it.Status, "status/"), it.Persona, it.Box)
		}
	}
	// Held: ready to launch, but the gate, the pause or the box limit says not now.
	var held []string
	why := ""
	for _, it := range s.Items {
		if (it.Kind == "gate" || it.Kind == "held") && it.Box == "" {
			held = append(held, it.Ref)
			why = it.Detail
		}
	}
	if len(held) > 0 {
		fmt.Fprintf(w, "held: %d (%s): %s\n", len(held), strings.Join(held, ", "), why)
	}
	waiting := s.Waiting()
	if len(waiting) == 0 {
		fmt.Fprintln(w, "waiting on the operator: none")
		return
	}
	fmt.Fprintf(w, "waiting on the operator: %d\n", len(waiting))
	for _, it := range waiting {
		fmt.Fprintf(w, "  %s: %s  %s\n", it.Ref, it.Waiting, it.URL)
	}
}

func setPaused(paused bool) cli.ActionFunc {
	return func(ctx context.Context, c *cli.Command) error {
		word := map[bool]string{true: "paused", false: "resumed"}[paused]
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		cl := api.NewClient(socket(c))
		var err error
		if paused {
			_, err = cl.Pause(cctx)
		} else {
			_, err = cl.Resume(cctx)
		}
		if err == nil {
			fmt.Printf("policy %s (through the daemon)\n", word)
			return nil
		}
		if !unreachable(err) {
			return err
		}
		if err := config.CheckRoot(); err != nil {
			return err
		}
		if err := policy.SetPaused(paused); err != nil {
			return err
		}
		fmt.Printf("policy %s in %s (no daemon running)\n", word, config.PolicyFile())
		return nil
	}
}

func init() {
	common.RegisterCommand(&cli.Command{
		Name:  "tui",
		Usage: "the dashboard: the pipeline as the daemon sees it",
		Description: `Shows the board (items by stage), what waits on the operator, the persona boxes, the
log and the shift (items in columns, the budget, the totals since the daemon
started), live from the daemon's control socket. Its one write is pause/resume of
the policy (p / r, confirmed). In a terminal it also sends Program Status Protocol
records (OSC 7501), which Rex shows on its tabs; --no-rex turns that off.`,
		Flags: []cli.Flag{socketFlag(), &cli.BoolFlag{Name: "no-rex", Usage: "send no OSC 7501 status records"},
			&cli.BoolFlag{Name: "demo", Usage: "show a made-up pipeline, without the daemon"}},
		Action: runTUI,
	})
	common.RegisterCommand(&cli.Command{
		Name:  "web",
		Usage: "the shift view in a browser: the board, the log, the boxes and the budget",
		Description: `Serves a page on a loopback address that shows the daemon's picture of the
pipeline as a shift: items in columns by stage, the log, the persona boxes, the 5h
budget against its launch and pause limits, and the totals since the daemon
started. It reads the daemon's control socket; the daemon itself never listens on
TCP. Read-only unless --allow-writes, which lets the page pause and resume the
policy. --demo plays a made-up shift without the daemon.

It listens on loopback by default, which a port forward (ssh -L, Rex) reaches as
localhost. --listen tailscale serves on this machine's tailnet address and answers
to its MagicDNS name; a 100.x address works too. Repeat --listen for both:
--listen 127.0.0.1:7777 --listen tailscale. It answers only requests
addressed to those names; --allow-host adds one, such as the name a forward uses.`,
		Flags: []cli.Flag{socketFlag(),
			&cli.StringSliceFlag{Name: "listen", Value: []string{"127.0.0.1:7777"}, Sources: cli.EnvVars("GUPPI_WEB_LISTEN"),
				Usage: "where to serve (repeatable): a loopback or tailnet host:port, or tailscale[:port]"},
			&cli.StringSliceFlag{Name: "allow-host", Sources: cli.EnvVars("GUPPI_WEB_ALLOW_HOST"),
				Usage: "another Host name to answer to (repeatable)"},
			&cli.BoolFlag{Name: "allow-writes", Usage: "let the page pause and resume the policy"},
			&cli.BoolFlag{Name: "demo", Usage: "play a made-up shift, without the daemon"},
			&cli.DurationFlag{Name: "demo-tick", Value: 250 * time.Millisecond, Usage: "how long a demo minute takes"}},
		Action: runWeb,
	})
	common.RegisterCommand(&cli.Command{
		Name:   "state",
		Usage:  "the daemon's current picture of the pipeline",
		Flags:  []cli.Flag{socketFlag(), &cli.BoolFlag{Name: "json", Usage: "print the snapshot as JSON"}},
		Action: runState,
	})
	common.RegisterCommand(&cli.Command{
		Name:   "pause",
		Usage:  "pause the policy: nothing new launches (through the daemon, else in the portfolio's policy file)",
		Flags:  []cli.Flag{socketFlag()},
		Action: setPaused(true),
	})
	common.RegisterCommand(&cli.Command{
		Name:   "resume",
		Usage:  "resume the policy",
		Flags:  []cli.Flag{socketFlag()},
		Action: setPaused(false),
	})
}
