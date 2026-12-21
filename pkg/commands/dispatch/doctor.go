package dispatch

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/ekristen/guppi/pkg/common"
	d "github.com/ekristen/guppi/pkg/dispatch"
)

func init() {
	common.RegisterCommand(&cli.Command{
		Name: "doctor",
		Usage: "check, read only, that the portfolio can run: each account's token and reach, the repositories " +
			"in scope, the inbox, and each repository's labels",
		ArgsUsage: "[REPO...]",
		Action: func(ctx context.Context, c *cli.Command) error {
			dp, err := setup()
			if err != nil {
				return fail(err)
			}
			failed := false
			for _, f := range dp.Doctor(ctx, c.Args().Slice()) {
				fmt.Printf("%-4s  %s\n", f.Level, f.Text)
				failed = failed || f.Level == "FAIL"
			}
			if failed {
				return common.Exit(1, "")
			}
			return nil
		},
	})

	common.RegisterCommand(&cli.Command{
		Name: "secrets",
		Usage: "check the discobox secrets the portfolio's boxes hold: each persona's forge credential and " +
			"signing key. --fix creates a missing App secret (its value comes from guppi token) and corrects " +
			"one that has drifted; Forgejo tokens and signing keys are a person's to make",
		Flags: []cli.Flag{
			&cli.BoolFlag{Name: "fix", Usage: "create missing App secrets and correct drifted ones"},
		},
		Action: func(ctx context.Context, c *cli.Command) error {
			dp, err := setup()
			if err != nil {
				return fail(err)
			}
			failed := false
			for _, f := range dp.Secrets(ctx, c.Bool("fix")) {
				fmt.Printf("%-4s  %s\n", f.Level, f.Text)
				failed = failed || f.Level == "FAIL"
			}
			if failed {
				return common.Exit(1, "")
			}
			return nil
		},
	})

	common.RegisterCommand(&cli.Command{
		Name: "token",
		Usage: "print a fresh App installation token for WHO on the portfolio's owner, and nothing else: a " +
			"discobox token secret's --refresh-command (GitHub portfolios, accounts with an App)",
		ArgsUsage: "WHO",
		Action: func(ctx context.Context, c *cli.Command) error {
			who := c.Args().First()
			if who == "" || c.Args().Len() > 1 {
				return common.Exit(2, "give one WHO: the dispatcher or a persona")
			}
			dp, err := setup()
			if err != nil {
				return fail(err)
			}
			tok, err := dp.AppToken(ctx, who)
			if err != nil {
				return fail(err)
			}
			fmt.Println(tok)
			return nil
		},
	})

	common.RegisterCommand(&cli.Command{
		Name: "labels",
		Usage: "compare each repository's labels with the vocabulary (roles/labels.json); with --apply, create " +
			"the missing ones and fix the ones that differ, as the dispatcher. A repository's own labels stay",
		ArgsUsage: "[REPO...]",
		Flags:     []cli.Flag{&cli.BoolFlag{Name: "apply", Usage: "create and fix labels (default: only say what)"}},
		Action: func(ctx context.Context, c *cli.Command) error {
			dp, err := setup()
			if err != nil {
				return fail(err)
			}
			repos := c.Args().Slice()
			if len(repos) == 0 {
				if repos, err = dp.Repos(ctx); err != nil {
					return fail(err)
				}
				sort.Strings(repos)
			}
			want, err := d.Vocabulary()
			if err != nil {
				return fail(err)
			}
			for _, r := range repos {
				diff, err := dp.DiffLabels(ctx, r, want)
				if err != nil {
					return fail(err)
				}
				printLabelDiff(diff, dp.P.Kind == "forgejo")
				if c.Bool("apply") && len(diff.Missing)+len(diff.Differ) > 0 {
					if err := dp.ApplyLabels(ctx, diff); err != nil {
						return fail(err)
					}
					fmt.Printf("%s: applied: %d created, %d fixed\n", r, len(diff.Missing), len(diff.Differ))
				}
			}
			return nil
		},
	})
}

func printLabelDiff(diff *d.LabelDiff, exclusive bool) {
	if len(diff.Missing)+len(diff.Differ) == 0 {
		fmt.Printf("%s: every label of the vocabulary\n", diff.Repo)
	}
	for _, l := range diff.Missing {
		fmt.Printf("%s: missing  %s\n", diff.Repo, l.Name)
	}
	for _, ch := range diff.Differ {
		fmt.Printf("%s: differs  %s (%s)\n", diff.Repo, ch.Want.Name, ch.What(exclusive))
	}
	if len(diff.Extra) > 0 {
		fmt.Printf("%s: its own, left alone: %s\n", diff.Repo, strings.Join(diff.Extra, ", "))
	}
}
