// Package usage is `guppi usage`: scripts/claude-usage as subcommands.
package usage

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/ekristen/guppi/pkg/common"
	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/discobox"
	"github.com/ekristen/guppi/pkg/policy"
	u "github.com/ekristen/guppi/pkg/usage"
)

func setup() (*u.Service, *policy.Usage, error) {
	if err := config.CheckRoot(); err != nil {
		return nil, nil, err
	}
	cfg, err := policy.LoadUsage()
	if err != nil {
		return nil, nil, err
	}
	return u.New(discobox.New()), cfg, nil
}

func printJSON(v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(b))
	return nil
}

func status(ctx context.Context, c *cli.Command) error {
	s, cfg, err := setup()
	if err != nil {
		return err
	}
	r, err := s.LatestReading(ctx)
	if err != nil {
		return err
	}
	agent, err := s.PersonaBoxes(ctx)
	if err != nil {
		return err
	}
	portfolio := ""
	if lab, err := policy.Load(); err == nil {
		portfolio = lab.Portfolio
	}
	if cfg, err = cfg.Resolve(c.String("persona"), portfolio, time.Now(), r.R5); err != nil {
		return err
	}
	gate, pause := u.GateReasons(cfg, r, agent, ""), u.PauseReasons(cfg, r)
	report := map[string]any{"reading": r.JSON(), "stale": r.Stale(cfg),
		"pace_line_7d": math.Round(u.PaceLine(cfg, r)*1000) / 1000, "gate": "open", "pause": "no",
		"persona_boxes": agent, "launch": cfg.Launch, "pause_limits": cfg.Pause}
	if cfg.In != nil && cfg.In.Account != "" {
		report["account"], report["window"] = cfg.In.Account, cfg.In.Window
	}
	if len(gate) > 0 {
		report["gate"] = gate
	}
	if len(pause) > 0 {
		report["pause"] = pause
	}
	var tokens []tokenRow
	if c.Bool("boxes") {
		tokens, err = boxTokens(ctx, s, c.String("since"), c.Int("limit"))
		if err != nil {
			return err
		}
		report["tokens_since"] = c.String("since")
		m := map[string]any{}
		for _, t := range tokens {
			m[t.ID] = t
		}
		report["tokens"] = m
	}
	if c.Bool("json") {
		return printJSON(report)
	}
	if r.Known() {
		fmt.Printf("5h  %6s   resets %s\n", pctS(*r.H5), localS(r.R5))
		fmt.Printf("7d  %6s   resets %s   agent pace line %s\n", pctS(*r.H7), localS(r.R7), pctS(u.PaceLine(cfg, r)))
		st := r.Status
		if st == "" {
			st = "None"
		}
		stale := ""
		if r.Stale(cfg) {
			stale = "  (STALE)"
		}
		fmt.Printf("read %.0f min ago from %s, status %s%s\n", r.AgeMinutes(), r.Sandbox, st, stale)
		where := "global limits"
		if cfg.In != nil && cfg.In.Describe() != "" {
			where = cfg.In.Describe()
		}
		fmt.Printf("limits (%s): launch 5h %s, pause 5h %s / 7d %s, max running %d\n", where,
			pctS(cfg.Launch.Max5h), pctS(cfg.Pause.Max5h), pctS(cfg.Pause.Max7d), cfg.Launch.MaxRunning)
	} else {
		fmt.Println("no usage reading in the proxy's recent Anthropic requests")
	}
	if len(gate) == 0 {
		fmt.Println("gate  open")
	} else {
		fmt.Println("gate  closed: " + strings.Join(gate, "; "))
	}
	if len(pause) == 0 {
		fmt.Println("pause no")
	} else {
		fmt.Println("pause yes: " + strings.Join(pause, "; "))
	}
	for _, b := range agent {
		st := "stopped"
		switch {
		case b.Paused:
			st = "paused"
		case b.Working:
			st = "working"
		case b.Running:
			st = "running"
		}
		fmt.Printf("  %s  %-11s p%d  %-8s %s\n", b.ID, b.Persona, cfg.PriorityOf(b.Persona), st, b.Name)
	}
	if c.Bool("boxes") {
		fmt.Printf("\ntokens since %s (output-heavy first):\n", c.String("since"))
		fmt.Printf("  %-22s%-12s%5s%10s%10s%12s%11s\n", "box", "persona", "req", "input", "output", "cache rd", "cache wr")
		for _, t := range tokens {
			fmt.Printf("  %-22s%-12s%5d%10d%10d%12d%11d\n", t.ID, t.Persona, t.Requests, t.Input, t.Output,
				t.CacheRead, t.CacheWrite)
		}
	}
	return nil
}

func pctS(f float64) string { return fmt.Sprintf("%.0f%%", f*100) }

func localS(t time.Time) string {
	if t.IsZero() {
		return "?"
	}
	return t.Local().Format("Mon 15:04")
}

type tokenRow struct {
	ID      string `json:"-"`
	Persona string `json:"persona"`
	Name    string `json:"name"`
	u.Totals
}

func boxTokens(ctx context.Context, s *u.Service, since string, limit int) ([]tokenRow, error) {
	all, err := s.D.List(ctx, false)
	if err != nil {
		return nil, err
	}
	names := map[string][2]string{}
	for _, b := range all {
		p, n := b.Tags["persona"], b.DisplayName
		if p == "" {
			p = "-"
		}
		if n == "" {
			n = b.ID
		}
		names[b.ID] = [2]string{p, n}
	}
	per := map[string]*tokenRow{}
	var order []string
	xs, err := s.D.AuditHTTP(ctx, discobox.AuditQuery{Host: u.Host, Since: since, Limit: limit})
	if err != nil {
		return nil, err
	}
	for _, x := range xs {
		if !strings.Contains(x.URL, "/v1/messages") || x.Blocked {
			continue
		}
		t, _, err := s.ExchangeUsage(ctx, x.SandboxID, x.ID)
		if err != nil {
			return nil, err
		}
		row, ok := per[x.SandboxID]
		if !ok {
			nm, known := names[x.SandboxID]
			if !known {
				nm = [2]string{"?", "?"}
			}
			row = &tokenRow{ID: x.SandboxID, Persona: nm[0], Name: nm[1]}
			per[x.SandboxID] = row
			order = append(order, x.SandboxID)
		}
		row.Add(t)
	}
	out := make([]tokenRow, 0, len(order))
	for _, id := range order {
		out = append(out, *per[id])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Output > out[j].Output })
	return out, nil
}

func gate(ctx context.Context, c *cli.Command) error {
	if os.Getenv("USAGE_GATE") == "off" {
		fmt.Fprintln(os.Stderr, "usage: gate skipped (USAGE_GATE=off)")
		return nil
	}
	s, cfg, err := setup()
	if err != nil {
		return err
	}
	persona := c.String("persona")
	reasons, err := s.Gate(ctx, cfg, persona)
	if err != nil {
		fmt.Fprintln(os.Stderr, "usage: "+err.Error())
		return common.Exit(u.ExitRefused, "")
	}
	if len(reasons) > 0 {
		who := ""
		if persona != "" {
			who = " " + persona
		}
		fmt.Fprintf(os.Stderr, "usage: not launching%s: %s\n", who, strings.Join(reasons, "; "))
		fmt.Fprintln(os.Stderr, "  (USAGE_GATE=off launch.sh ... to override)")
		return common.Exit(u.ExitRefused, "")
	}
	return nil
}

func watch(ctx context.Context, c *cli.Command) error {
	s, _, err := setup()
	if err != nil {
		return err
	}
	for {
		cfg, err := policy.LoadUsage()
		if err == nil {
			err = s.WatchTick(ctx, cfg, c.Bool("dry-run"), nil)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "usage: watch tick failed: "+err.Error())
		}
		if c.Bool("once") {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Duration(c.Int("every")) * time.Second):
		}
	}
}

func run(ctx context.Context, c *cli.Command) error {
	if c.Args().Len() != 1 {
		return fmt.Errorf("usage run ITEM: give one item, owner/repo#N")
	}
	s, cfg, err := setup()
	if err != nil {
		return err
	}
	item := c.Args().First()
	rep, err := s.RunReport(ctx, item, c.StringSlice("box"), cfg)
	if err != nil {
		return err
	}
	if len(rep.Boxes) == 0 {
		return common.Exit(1, fmt.Sprintf("usage: no box is tagged item=%s; name older boxes with --box", item))
	}
	var missing []string
	for _, b := range rep.Boxes {
		if !b.Found {
			missing = append(missing, b.ID)
		}
	}
	if len(missing) > 0 {
		fmt.Fprintln(os.Stderr, "usage: not listed (purged?), counted from the audit log only: "+strings.Join(missing, " "))
	}
	if c.Bool("record") {
		if err := u.AppendLedger(rep); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "usage: recorded %s in %s\n", item, config.LedgerPath())
	}
	switch {
	case c.Bool("json"):
		return printJSON(rep)
	case c.Bool("markdown"):
		fmt.Println(u.RunTable(rep, true))
		fmt.Println("\n" + rep.Windows.Summary)
	default:
		fmt.Printf("%s  (%d boxes)\n\n", item, len(rep.Boxes))
		fmt.Println(u.RunTable(rep, false))
		fmt.Println("\n" + rep.Windows.Summary)
		for _, sw := range rep.Windows.SharedWith {
			fmt.Println("  also requesting meanwhile: " + sw)
		}
		var models []string
		for m, t := range rep.ByModel {
			models = append(models, fmt.Sprintf("%s %s out / %d req", m, u.FmtK(float64(t.Output)), t.Requests))
		}
		sort.Strings(models)
		fmt.Println("\nby model: " + strings.Join(models, "; "))
	}
	return nil
}

func runs(_ context.Context, c *cli.Command) error {
	if err := config.CheckRoot(); err != nil {
		return err
	}
	ents, err := u.LedgerEntries(c.String("since"), c.String("until"))
	if err != nil {
		return err
	}
	if c.Bool("json") {
		return printJSON(ents)
	}
	fmt.Print(u.RunsText(ents, config.LedgerPath()))
	return nil
}

func capture(ctx context.Context, c *cli.Command) error {
	if c.Args().Len() == 0 {
		return fmt.Errorf("usage capture BOX...: name at least one box")
	}
	s, _, err := setup()
	if err != nil {
		return err
	}
	bad := false
	for _, box := range c.Args().Slice() {
		if err := s.Capture(ctx, box, c.Bool("force")); err != nil {
			fmt.Fprintln(os.Stderr, "usage: "+err.Error())
			bad = true
		}
	}
	if bad {
		return common.Exit(1, "")
	}
	return nil
}

func init() {
	jsonFlag := &cli.BoolFlag{Name: "json", Usage: "print JSON"}
	common.RegisterCommand(&cli.Command{
		Name:  "usage",
		Usage: "track and cap how much of the Claude subscription persona boxes use",
		Description: "Every box reaches Claude through the discobox proxy, which records each request. Limits " +
			"live in usage.json (docs/usage.md). Only boxes tagged persona=<name> are counted, paused " +
			"or resumed.",
		Commands: []*cli.Command{
			{Name: "status", Usage: "show utilization, the gate, and persona boxes", Action: status,
				Flags: []cli.Flag{
					&cli.BoolFlag{Name: "boxes", Usage: "also sum token usage per box (reads every response body)"},
					&cli.StringFlag{Name: "since", Value: "5h", Usage: "window for --boxes"},
					&cli.IntFlag{Name: "limit", Value: 1000, Usage: "most requests to read for --boxes"},
					&cli.StringFlag{Name: "persona", Usage: "show the limits this persona's boxes run under"},
					jsonFlag,
				}},
			{Name: "gate", Usage: "exit 0 if a new persona box may start, 3 if not", Action: gate,
				Flags: []cli.Flag{&cli.StringFlag{Name: "persona"}}},
			{Name: "watch", Usage: "pause and resume persona boxes against the limits", Action: watch,
				Flags: []cli.Flag{
					&cli.IntFlag{Name: "every", Value: 60, Usage: "seconds between checks"},
					&cli.BoolFlag{Name: "once"},
					&cli.BoolFlag{Name: "dry-run", Usage: "say what would be paused or resumed, change nothing"},
				}},
			{Name: "run", Usage: "add up one item's usage across every box that worked on it", ArgsUsage: "ITEM",
				Action: run, Flags: []cli.Flag{
					&cli.StringSliceFlag{Name: "box", Usage: "also count this box (untagged or older), as ID or ID:stage"},
					&cli.BoolFlag{Name: "record", Usage: "append the report to the ledger"},
					jsonFlag,
					&cli.BoolFlag{Name: "markdown", Usage: "print the table as markdown, for a comment"},
				}},
			{Name: "runs", Usage: "recorded runs from the ledger, and cost per stage across them", Action: runs,
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "since", Usage: "only runs recorded at or after this ISO time"},
					&cli.StringFlag{Name: "until", Usage: "only runs recorded before this ISO time"},
					jsonFlag,
				}},
			{Name: "capture", Usage: "keep a box's usage in the box log, so a run report outlives its purge",
				ArgsUsage: "BOX...", Action: capture,
				Flags: []cli.Flag{&cli.BoolFlag{Name: "force", Usage: "capture again even if already captured"}}},
		},
	})
}
