// Package dispatch is guppi's pipeline commands.
package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/ekristen/guppi/pkg/common"
	"github.com/ekristen/guppi/pkg/config"
	d "github.com/ekristen/guppi/pkg/dispatch"
	"github.com/ekristen/guppi/pkg/persona"
	"github.com/ekristen/guppi/pkg/policy"
)

const defaultRepo = "aws-nuke"

var dryFlag = &cli.BoolFlag{Name: "dry-run", Aliases: []string{"n"}, Usage: "say what it would do; change nothing"}

func setup() (*d.Dispatcher, error) {
	if err := config.CheckRoot(); err != nil {
		return nil, err
	}
	disp, err := d.New()
	if err != nil {
		return nil, err
	}
	// A one-shot command dispatches from the installed build, as watch does; say
	// when the configuration has moved on since.
	if h, err := config.InputsHash(config.Root()); err == nil {
		if info, err := persona.ReadBuildInfo(config.CacheDir()); err == nil && info.Inputs != "" && info.Inputs != h {
			fmt.Fprintln(os.Stderr, "note: the configuration changed since the installed build; this uses the build "+
				"(guppi personas compile to rebuild)")
		}
	}
	return disp, nil
}

// itemArgs reads ISSUE [REPO].
func itemArgs(c *cli.Command) (string, int, error) {
	args := c.Args().Slice()
	if len(args) < 1 {
		return "", 0, common.Exit(2, "give an ISSUE (and a REPO, default "+defaultRepo+")")
	}
	n, err := strconv.Atoi(strings.TrimPrefix(args[0], "#"))
	if err != nil {
		return "", 0, common.Exit(2, fmt.Sprintf("%q is not an issue number", args[0]))
	}
	repo := defaultRepo
	if len(args) > 1 {
		repo = args[1]
	}
	return repo, n, nil
}

func load(ctx context.Context, c *cli.Command) (*d.Dispatcher, *d.Item, error) {
	dp, err := setup()
	if err != nil {
		return nil, nil, err
	}
	repo, n, err := itemArgs(c)
	if err != nil {
		return nil, nil, err
	}
	it, err := dp.Load(ctx, repo, n)
	return dp, it, err
}

func printLines(it *d.Item) {
	for _, l := range it.Lines {
		fmt.Println(l)
	}
}

// fail turns a refusal into the CLI's message and exit code.
func fail(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := common.ExitCodeOf(err); ok {
		return err
	}
	return common.Exit(1, "guppi: "+err.Error())
}

func planCmd(name, usage string, forceDry bool) *cli.Command {
	return &cli.Command{
		Name:      name,
		Usage:     usage,
		ArgsUsage: "ISSUE [REPO]",
		Flags:     []cli.Flag{dryFlag},
		Action: func(ctx context.Context, c *cli.Command) error {
			_, it, err := load(ctx, c)
			if err != nil {
				return fail(err)
			}
			rc, err := it.Plan(forceDry || c.Bool("dry-run"))
			printLines(it)
			if err != nil {
				return fail(err)
			}
			if rc != 0 {
				return common.Exit(rc, "")
			}
			return nil
		},
	}
}

func init() {
	common.RegisterCommand(planCmd("status", "what the item is, and what transcribe would do (read only)", true))
	common.RegisterCommand(planCmd("transcribe", "apply the next mechanical move, if any", false))
	common.RegisterCommand(&cli.Command{
		Name:      "history",
		Usage:     "the item's way through the pipeline: each status, who held it, the verdict (read only)",
		ArgsUsage: "ISSUE [REPO]",
		Flags:     []cli.Flag{&cli.BoolFlag{Name: "json", Usage: "print the steps as JSON"}},
		Action:    runHistory,
	})

	common.RegisterCommand(&cli.Command{
		Name:      "claim",
		Usage:     "add `claimed` (refuses if present)",
		ArgsUsage: "ISSUE [REPO]",
		Flags:     []cli.Flag{dryFlag},
		Action: func(ctx context.Context, c *cli.Command) error {
			_, it, err := load(ctx, c)
			if err != nil {
				return fail(err)
			}
			if it.Has(d.Claim) {
				return common.Exit(1, fmt.Sprintf("guppi: %s is already claimed", it.Ref))
			}
			err = it.Add(c.Bool("dry-run"), d.Claim)
			printLines(it)
			return fail(err)
		},
	})

	common.RegisterCommand(&cli.Command{
		Name:      "release",
		Usage:     "remove `claimed` and archive its box (a stale claim)",
		ArgsUsage: "ISSUE [REPO]",
		Flags:     []cli.Flag{dryFlag},
		Action: func(ctx context.Context, c *cli.Command) error {
			_, it, err := load(ctx, c)
			if err != nil {
				return fail(err)
			}
			box, err := it.ClaimedBox()
			if err == nil {
				err = it.Remove(d.Claim, c.Bool("dry-run"))
			}
			if err == nil {
				err = it.ArchiveBox(box, c.Bool("dry-run"))
			}
			printLines(it)
			return fail(err)
		},
	})

	common.RegisterCommand(&cli.Command{
		Name:      "launch",
		Usage:     "claim, then launch the persona that holds the current status",
		ArgsUsage: "ISSUE [REPO]",
		Flags:     []cli.Flag{dryFlag},
		Action: func(ctx context.Context, c *cli.Command) error {
			_, it, err := load(ctx, c)
			if err != nil {
				return fail(err)
			}
			_, err = it.Launch(c.Bool("dry-run"))
			printLines(it)
			var ge *d.GateError
			if errors.As(err, &ge) {
				return common.Exit(3, "guppi: "+ge.Error())
			}
			return fail(err)
		},
	})

	common.RegisterCommand(&cli.Command{
		Name:      "drive",
		Usage:     "run one item until it closes or needs the operator: transcribe, launch each stage and the PM, wait, archive",
		ArgsUsage: "ISSUE [REPO]",
		Flags:     []cli.Flag{&cli.FloatFlag{Name: "hours", Value: 6, Usage: "give up after this long"}},
		Action: func(ctx context.Context, c *cli.Command) error {
			dp, err := setup()
			if err != nil {
				return fail(err)
			}
			repo, n, err := itemArgs(c)
			if err != nil {
				return err
			}
			rc, err := dp.Drive(ctx, repo, n, c.Float("hours"))
			if err != nil {
				return fail(err)
			}
			if rc != 0 {
				return common.Exit(rc, "")
			}
			return nil
		},
	})

	common.RegisterCommand(&cli.Command{
		Name:    "watch",
		Aliases: []string{"daemon"},
		Usage:   "the portfolio loop, with the control API the TUI reads",
		Description: `Every pass, step every item with an active status, then launch the ready ones
(finishing work first) while boxes are free. An issue enters by getting
status/triage, or status/requested from the operator (the PM plans it). --items limits it
to those issues of aws-nuke, and --until-settled exits once each is closed or
waits on the operator. One watch runs at a time: it takes a lock.`,
		Flags: []cli.Flag{
			&cli.IntFlag{Name: "every", Value: 60, Usage: "seconds between passes"},
			&cli.BoolFlag{Name: "once", Usage: "one pass, then exit"},
			&cli.StringFlag{Name: "items", Usage: "only these issues of aws-nuke: N,N,..."},
			&cli.BoolFlag{Name: "until-settled", Usage: "with --items: exit once each is closed or waits on the operator"},
			&cli.BoolFlag{Name: "no-api", Usage: "don't serve the control API"},
			&cli.BoolFlag{Name: "usage-watch", Usage: "also pause and resume boxes against the usage limits (claude-usage watch)"},
		},
		Action: func(ctx context.Context, c *cli.Command) error {
			dp, err := setup()
			if err != nil {
				return fail(err)
			}
			o := d.WatchOptions{Every: time.Duration(c.Int("every")) * time.Second, Once: c.Bool("once"),
				UntilSettled: c.Bool("until-settled"), Serve: !c.Bool("no-api"), UsageWatch: c.Bool("usage-watch")}
			if s := c.String("items"); s != "" {
				for _, x := range strings.Split(s, ",") {
					n, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(x), "#"))
					if err != nil {
						return common.Exit(2, fmt.Sprintf("--items: %q is not an issue number", x))
					}
					o.Items = append(o.Items, n)
				}
			}
			return fail(dp.Watch(ctx, o))
		},
	})

	common.RegisterCommand(&cli.Command{
		Name:      "record",
		Usage:     "record the run's usage in the ledger and write its run record in the portfolio's inbox",
		ArgsUsage: "ISSUE [REPO]",
		Description: `A run that ends in status/done does this itself; use it for an item that ends
another way, or with --box for boxes launched before ITEM tagging.`,
		Flags: []cli.Flag{dryFlag,
			&cli.StringSliceFlag{Name: "box", Usage: "also count this box (ID or ID:stage); repeat"},
			&cli.BoolFlag{Name: "force", Usage: "rewrite an existing run record"},
		},
		Action: func(ctx context.Context, c *cli.Command) error {
			dp, it, err := load(ctx, c)
			if err != nil {
				return fail(err)
			}
			rc, err := dp.RecordUsage(it, c.Bool("dry-run"), c.StringSlice("box"), c.Bool("force"))
			printLines(it)
			if err != nil {
				return fail(err)
			}
			if rc != 0 {
				return common.Exit(rc, "")
			}
			return nil
		},
	})

	common.RegisterCommand(&cli.Command{
		Name:  "digest",
		Usage: "what the pipeline did in the last window, posted on the week's Digest issue in the portfolio's inbox",
		Description: `The digest runs at 07:00 and 14:00 local time. Each run covers the window that
just closed: 07:00 covers 14:00 the day before to 07:00 (overnight), 14:00 covers
07:00 to 14:00 (day).`,
		Flags: []cli.Flag{dryFlag,
			&cli.StringFlag{Name: "since", Usage: "window start (ISO)"},
			&cli.StringFlag{Name: "until", Usage: "window end (ISO)"},
		},
		Action: func(ctx context.Context, c *cli.Command) error {
			dp, err := setup()
			if err != nil {
				return fail(err)
			}
			_, err = dp.Digest(ctx, c.Bool("dry-run"), c.String("since"), c.String("until"))
			return fail(err)
		},
	})

	common.RegisterCommand(&cli.Command{
		Name:      "gate",
		Usage:     "run the merge gate's checklist on an item in status/merge, and merge as the dispatcher",
		ArgsUsage: "ISSUE [REPO]",
		Flags: []cli.Flag{dryFlag,
			&cli.IntFlag{Name: "replay", Usage: "check a merged PR (no status, open-PR or mergeable checks)"},
		},
		Action: func(ctx context.Context, c *cli.Command) error {
			_, it, err := load(ctx, c)
			if err != nil {
				return fail(err)
			}
			if pr := c.Int("replay"); pr != 0 {
				pol, err := policy.Load()
				if err != nil {
					return fail(err)
				}
				failed, f, err := it.GateChecks(pr, pol, true)
				if err != nil {
					return fail(err)
				}
				if failed != "" {
					fmt.Printf("%s: fail, check %s; %s\n", it.Ref, failed, f)
					return common.Exit(1, "")
				}
				fmt.Printf("%s: pass; %s\n", it.Ref, f)
				return nil
			}
			out, err := it.MergeGate(c.Bool("dry-run"))
			printLines(it)
			if err != nil {
				return fail(err)
			}
			fmt.Printf("%s: %s\n", it.Ref, out)
			return nil
		},
	})

	common.RegisterCommand(&cli.Command{
		Name: "intake",
		Usage: "file a tracking issue (status/review) for each outside PR the operator labeled review/requested, and " +
			"let new issues in (status/triage) under the policy's intake mode",
		Flags: []cli.Flag{dryFlag},
		Action: func(ctx context.Context, c *cli.Command) error {
			dp, err := setup()
			if err != nil {
				return fail(err)
			}
			filed, err := dp.Intake(ctx, c.Bool("dry-run"))
			if err != nil {
				return fail(err)
			}
			in, err := dp.IssueIntake(ctx, c.Bool("dry-run"))
			if err != nil {
				return fail(err)
			}
			filed = append(filed, in...)
			if len(filed) == 0 {
				fmt.Println("intake: nothing new")
			} else {
				fmt.Println("intake: " + strings.Join(filed, ", "))
			}
			return nil
		},
	})
}

func runHistory(ctx context.Context, c *cli.Command) error {
	_, it, err := load(ctx, c)
	if err != nil {
		return fail(err)
	}
	now := time.Now()
	steps, err := it.History(now)
	if err != nil {
		return fail(err)
	}
	if c.Bool("json") {
		b, _ := json.MarshalIndent(steps, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	fmt.Printf("%s  %s  %s\n", it.Ref, it.Issue.Title, it.Status)
	for _, s := range steps {
		end := s.End
		if end.IsZero() {
			end = now
		}
		who := s.Persona
		if s.Box != "" {
			who += " " + s.Box
		}
		fmt.Printf("  %-10s %-7s %s  %-8s %-36s %s\n", s.Stage, s.Outcome, s.Start.Local().Format("Jan 02 15:04"),
			end.Sub(s.Start).Round(time.Minute), who, s.Verdict)
	}
	return nil
}
