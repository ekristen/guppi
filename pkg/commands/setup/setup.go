// Package setup registers `guppi setup github`: a GitHub portfolio's Apps made
// by the manifest flow (pkg/setupgh), then the steps guppi already has.
package setup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/ekristen/guppi/pkg/common"
	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/opskill"
	"github.com/ekristen/guppi/pkg/portfolio"
	"github.com/ekristen/guppi/pkg/setupgh"
)

func init() {
	common.RegisterCommand(&cli.Command{
		Name:  "setup",
		Usage: "make what a portfolio needs on its forge",
		Commands: []*cli.Command{{
			Name: "github",
			Usage: "make the GitHub portfolio's Apps by GitHub's manifest flow (one per persona holding a stage, and " +
				"the dispatcher's), install each on the owner, then make the inbox, the App secrets and the labels, " +
				"commit, and run doctor",
			Description: "Each App is private, with webhooks off, and may do no more than its persona's discobox " +
				"roles let a box: --dry-run prints each manifest. guppi serves a page on 127.0.0.1 that sends the " +
				"manifest to GitHub; you click Create, then Install. Each App's key goes to .keys/<slug>.app.pem and " +
				"its identity into the configuration at once, so a run that stops picks up where it left off. An " +
				"identity that already has an App is only checked for its installation; nothing is ever deleted. " +
				"The portfolio is --portfolio when given, else the one portfolio on GitHub.",
			Flags: []cli.Flag{
				&cli.BoolFlag{Name: "dry-run", Usage: "print what it would make and write; make nothing"},
				&cli.StringFlag{Name: "prefix", Usage: "put before each new App's name: <prefix><who>-<owner><suffix>"},
				&cli.StringFlag{Name: "suffix", Usage: "appended to each new App's name (App names are unique across GitHub; at most 34 characters)"},
				&cli.StringSliceFlag{Name: "only", Usage: "just these personas (or the dispatcher)"},
				&cli.IntFlag{Name: "port", Usage: "the local page's port on 127.0.0.1 (0 picks one; fix it to forward it over ssh)"},
				&cli.BoolFlag{Name: "no-open", Usage: "print each page to open instead of opening a browser"},
				&cli.BoolFlag{Name: "apps-only", Usage: "make and install the Apps, then stop: no inbox, secrets, labels, commit or doctor"},
				&cli.BoolFlag{Name: "no-commit", Usage: "leave the configuration's changes uncommitted"},
			},
			Action: runGitHub,
		}, {
			Name: "skill",
			Usage: "install the guppi-setup Claude Code skill, which interviews a newcomer and runs config init " +
				"--starter and setup github for them",
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "dir", Value: opskill.DefaultDir(), Usage: "the skills directory"},
				&cli.BoolFlag{Name: "force", Usage: "replace an installed copy that differs"},
			},
			Action: func(_ context.Context, c *cli.Command) error {
				did, err := opskill.Install(c.String("dir"), c.Bool("force"))
				for _, d := range did {
					fmt.Println(d)
				}
				if err != nil {
					return err
				}
				fmt.Println("In Claude Code, ask to set up guppi (or run /guppi-setup).")
				return nil
			},
		}},
	})
}

// githubPortfolio is --portfolio when given, else the one portfolio on GitHub.
func githubPortfolio(c *cli.Command) (string, error) {
	if c.IsSet("portfolio") {
		return c.String("portfolio"), nil
	}
	names, err := portfolio.Names(config.Root())
	if err != nil {
		return "", err
	}
	var gh []string
	for _, n := range names {
		if p, err := portfolio.Load(config.Root(), n); err == nil && p.Kind == "github" {
			gh = append(gh, n)
		}
	}
	if len(gh) != 1 {
		return "", fmt.Errorf("%d portfolios on GitHub (%s): name one with --portfolio", len(gh), strings.Join(gh, ", "))
	}
	return gh[0], nil
}

func runGitHub(ctx context.Context, c *cli.Command) error {
	name, err := githubPortfolio(c)
	if err != nil {
		return err
	}
	config.SetPortfolio(name)
	if err := config.CheckRoot(); err != nil {
		return err
	}
	open := OpenBrowser
	if c.Bool("no-open") {
		open = func(u string) { fmt.Printf("  open: %s\n", u) }
	}
	err = setupgh.GitHub(ctx, setupgh.Setup{
		Options: setupgh.Options{Root: config.Root(), Portfolio: name, Prefix: c.String("prefix"), Suffix: c.String("suffix"),
			Only: c.StringSlice("only"), DryRun: c.Bool("dry-run"), Port: int(c.Int("port")), Out: os.Stdout,
			Open: open, Client: setupgh.NewClient()},
		AppsOnly: c.Bool("apps-only"), NoCommit: c.Bool("no-commit"), Self: Self(config.Root(), name),
	})
	if errors.Is(err, setupgh.ErrConfig) {
		return common.Exit(1, err.Error())
	}
	return err
}

// Self runs this guppi on ROOT and portfolio NAME with the given arguments.
func Self(root, name string) func(ctx context.Context, w io.Writer, args ...string) error {
	return func(ctx context.Context, w io.Writer, args ...string) error {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		cmd := exec.CommandContext(ctx, exe, append([]string{"--root", root, "--portfolio", name}, args...)...) //nolint:gosec // ourselves
		cmd.Stdout, cmd.Stderr = w, w
		return cmd.Run()
	}
}

// OpenBrowser opens U, and prints it in case it can't.
func OpenBrowser(u string) {
	fmt.Printf("  open: %s\n", u)
	cmd := "xdg-open"
	if runtime.GOOS == "darwin" {
		cmd = "open"
	}
	if path, err := exec.LookPath(cmd); err == nil {
		_ = exec.Command(path, u).Start() //nolint:gosec // a URL we built
	}
}
