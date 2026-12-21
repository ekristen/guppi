// Package personas registers the configuration commands: personas compile and
// config check.
package personas

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/ekristen/guppi/pkg/commands/setup"
	"github.com/ekristen/guppi/pkg/common"
	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/discobox"
	"github.com/ekristen/guppi/pkg/persona"
	"github.com/ekristen/guppi/pkg/setupgh"
	"github.com/ekristen/guppi/pkg/setupweb"
	"github.com/ekristen/guppi/pkg/starter"
)

// build compiles and checks the configuration in a scratch copy (persona.Build)
// and, with install, puts a clean build into the cache. It prints the report and
// fails on any check error.
func build(install bool) error {
	if err := config.CheckRoot(); err != nil {
		return err
	}
	out := io.Discard
	if install {
		out = os.Stdout
	}
	rep, err := persona.Build(config.Root(), config.CacheDir(), install, out)
	if err != nil {
		return err
	}
	rep.Print(os.Stdout)
	if len(rep.Errors) > 0 {
		if install {
			fmt.Printf("not installed: %s keeps the last build\n", config.DistDir())
		}
		return common.Exit(1, "")
	}
	if install {
		fmt.Printf("installed into %s\n", config.DistDir())
	}
	return nil
}

func runCompile(_ context.Context, c *cli.Command) error {
	if c.Args().Len() > 0 {
		return fmt.Errorf("compile builds every persona; drop %v", c.Args().Slice())
	}
	return build(true)
}

func runInit(ctx context.Context, c *cli.Command) error {
	if c.Bool("web") {
		if c.String("from") != "" {
			return fmt.Errorf("--web and --from: one or the other")
		}
		return runStarterWeb(ctx, c)
	}
	if c.Bool("starter") {
		if c.String("from") != "" {
			return fmt.Errorf("--starter and --from: one or the other")
		}
		return runStarter(ctx, c)
	}
	if c.String("from") == "" {
		return fmt.Errorf("init needs --from (a configuration to copy) or --starter (a new one from a few answers)")
	}
	dir := config.Root()
	res, err := config.Init(c.String("from"), dir)
	if err != nil {
		return err
	}
	fmt.Printf("copied into %s: %s\n", dir, strings.Join(res.Copied, ", "))
	if len(res.Keys) > 0 {
		fmt.Printf("tokens into .keys/: %s\n", strings.Join(res.Keys, ", "))
	}
	if len(res.Missing) > 0 {
		fmt.Printf("not in the checkout's .keys/, add them by hand: %s\n", strings.Join(res.Missing, ", "))
	}
	return build(true)
}

func runCheck(_ context.Context, _ *cli.Command) error { return build(false) }

// runStarterWeb serves the starter's answers on a page (pkg/setupweb), with
// setup github behind it on GitHub.
func runStarterWeb(ctx context.Context, c *cli.Command) error {
	root := config.Root()
	open := setup.OpenBrowser
	if c.Bool("no-open") {
		open = func(string) {} // Serve prints the link
	}
	return setupweb.Serve(ctx, setupweb.Config{
		Root: root, Port: int(c.Int("port")), AppsPort: appsPort(int(c.Int("port"))), Gitignore: config.Gitignore, Open: open, Out: os.Stdout,
		Build: func(w io.Writer) (bool, error) {
			rep, err := persona.Build(root, config.CacheDir(), true, w)
			if err != nil {
				return false, err
			}
			rep.Print(w)
			return len(rep.Errors) == 0, nil
		},
		Discobox: func(ctx context.Context) error {
			_, err := discobox.New().SecretNames(ctx)
			return err
		},
		SetupGitHub: func(ctx context.Context, r setupweb.Run) error {
			return setupgh.GitHub(ctx, setupgh.Setup{
				Options: setupgh.Options{Root: root, Portfolio: r.Portfolio, DryRun: r.Dry, Port: r.Port, Out: r.Out,
					Prefix: r.Prefix, Suffix: r.Suffix,
					Open: r.Open, Event: r.Event, Client: setupgh.NewClient()},
				Self: setup.Self(root, r.Portfolio),
			})
		},
	})
}

// appsPort is setup github's page's port beside the setup page's PORT: the next
// one, so both can be forwarded; 0 (pick one) with it.
func appsPort(port int) int {
	if port == 0 {
		return 0
	}
	return port + 1
}

// runStarter writes a newcomer's configuration (pkg/starter) and builds it.
func runStarter(_ context.Context, c *cli.Command) error {
	s := starter.Starter{Forge: c.String("forge"), Owner: c.String("owner"), Operator: c.String("operator"),
		Name: c.String("name"), Approvers: c.StringSlice("approvers"), Reviewers: c.StringSlice("reviewers"),
		Inbox: c.String("inbox"), Voice: c.String("voice"), Characters: c.Bool("characters"), Cast: c.String("cast"),
		Kind: c.String("kind"),
		Policy: starter.Policy{Community: c.String("community"), CommunitySince: c.String("community-since"),
			Preset: c.String("policy"), Intake: c.String("intake"), IntakePerDay: c.Int("intake-per-day"),
			IntakeSince: c.String("intake-since"), MaxInFlight: c.Int("max-in-flight"), MergeMethod: c.String("merge-method"),
			TrustedAuthors: c.StringSlice("trusted-authors")}}
	if c.IsSet("protected") {
		s.Policy.Protected = []string{}
		for _, v := range c.StringSlice("protected") {
			if v != "none" {
				s.Policy.Protected = append(s.Policy.Protected, strings.Split(v, ",")...)
			}
		}
	}
	if c.IsSet("community-ignore") {
		s.Policy.CommunityIgnore = []string{}
		for _, v := range c.StringSlice("community-ignore") {
			if v != "none" {
				s.Policy.CommunityIgnore = append(s.Policy.CommunityIgnore, v)
			}
		}
	}
	for _, kv := range c.StringSlice("names") {
		for _, p := range strings.Split(kv, ",") {
			k, v, ok := strings.Cut(p, "=")
			if !ok {
				return fmt.Errorf("--names %q: role=name", p)
			}
			if s.Names == nil {
				s.Names = map[string]string{}
			}
			s.Names[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	if len(s.Names) > 0 && s.Cast == "" {
		s.Cast = "custom"
	}
	if c.IsSet("portfolio") {
		s.Portfolio = c.String("portfolio")
	}
	dir := config.Root()
	written, err := starter.Write(dir, s, config.Gitignore)
	if err != nil {
		return err
	}
	_ = s.Normalize() // Write normalized its copy; this one is for the summary
	fmt.Printf("wrote into %s:\n", dir)
	for _, p := range written {
		fmt.Printf("  %s\n", p)
	}
	config.SetPortfolio(s.Portfolio)
	if err := build(true); err != nil {
		return err
	}
	fmt.Printf("\nThe policy starts cautious: mode off (an approver authorizes every build), merging and public\n"+
		"replies off. Loosen it in portfolios/%s.yaml when you trust it.\n", s.Portfolio)
	if s.Policy.Community == "auto" {
		left := "none"
		if len(s.Policy.CommunityIgnore) > 0 {
			left = strings.Join(s.Policy.CommunityIgnore, ", ")
		}
		fmt.Printf("Outside PRs opened from %s each get a safety read and a review; nothing of one runs until an\n"+
			"approver labels it review/requested. Left alone: %s.\n", s.Policy.CommunitySince, left)
	} else {
		fmt.Printf("Outside PRs are reviewed only when an approver labels one review/requested.\n")
	}
	fmt.Printf("\nNext:\n")
	if strings.TrimSpace(s.Voice) == "" {
		fmt.Printf("  1. Say how you want to be spoken to in personas/_shared/operator.local.md, and commit:\n")
	} else {
		fmt.Printf("  1. Commit it:\n")
	}
	fmt.Printf("     git -C %s init && git -C %s add -A && git -C %s commit -m 'guppi starter'\n", dir, dir, dir)
	if s.GitHub() {
		fmt.Printf("  2. guppi --portfolio %s setup github: a GitHub App per persona (%s) and one for guppi,\n"+
			"     made and installed on %s by GitHub's manifest flow (two clicks each), then the inbox, secrets,\n"+
			"     labels, a commit and doctor. --dry-run first shows each App's permissions.\n",
			s.Portfolio, strings.Join(s.Personas(), ", "), s.Owner)
		return nil
	}
	fmt.Printf("  2. A Forgejo user per persona (%s) and guppi, with access to %s, and each token a\n"+
		"     discobox secret <name>-forgejo; guppi's in .keys/forgejo-guppi-token.\n",
		strings.Join(s.Personas(), ", "), s.Owner)
	fmt.Printf("  3. The inbox repository %s/%s (private).\n", s.Owner, s.Inbox)
	fmt.Printf("  4. guppi --portfolio %s doctor, then guppi --portfolio %s labels --apply.\n", s.Portfolio, s.Portfolio)
	return nil
}

func init() {
	common.RegisterCommand(&cli.Command{
		Name:  "personas",
		Usage: "the persona compiler",
		Commands: []*cli.Command{{
			Name:   "compile",
			Usage:  "compile and check every persona in a scratch copy and install a clean build into the cache's dist/ (~/.cache/guppi)",
			Action: runCompile,
		}},
	})
	common.RegisterCommand(&cli.Command{
		Name:  "config",
		Usage: "the configuration: personas, skills, roles, portfolios, forges",
		Commands: append([]*cli.Command{{
			Name:   "check",
			Usage:  "check the configuration's invariants; exits 1 on any failure",
			Action: runCheck,
		}, {
			Name: "init",
			Usage: "copy a configuration (personas, skills, roles, portfolios, forges, usage.json) " +
				"and guppi's own token into the configuration directory, write a .gitignore, " +
				"and compile; the source is only read",
			Description: "With --from, copy another configuration. With --starter, write a new one from a few " +
				"answers: only your own files (a portfolio with its operator and a conservative policy, a forge, " +
				"the identities to fill, operator.local.md) over the personas, skills and roles guppi ships. " +
				"The portfolio's name is the global --portfolio when given (default oss on GitHub, lab on a Forgejo).",
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "from", Usage: "the configuration to copy from"},
				&cli.BoolFlag{Name: "starter", Usage: "write a new configuration from the answers below"},
				&cli.BoolFlag{Name: "web", Usage: "answer the starter on a page on 127.0.0.1 instead, and make the GitHub Apps from it"},
				&cli.IntFlag{Name: "port", Usage: "with --web: the page's port (0 picks one); setup github's page is the next one. Fix it to forward both"},
				&cli.BoolFlag{Name: "no-open", Usage: "with --web: print the page's link instead of opening a browser"},
				&cli.StringFlag{Name: "kind", Value: "public", Usage: "public (open source) or private (not open source, or anything else): " +
					"only the suggested portfolio name (oss, or lab on a Forgejo; private) and the starting policy; nothing reads it afterwards"},
				&cli.StringFlag{Name: "forge", Value: "github", Usage: "github, or a Forgejo's host"},
				&cli.StringFlag{Name: "owner", Usage: "the organization or user whose repositories guppi works"},
				&cli.StringFlag{Name: "operator", Usage: "how posted text names who decides: @alice, or a team @org/team"},
				&cli.StringFlag{Name: "name", Usage: "what a session calls the operator (default: the handle)"},
				&cli.StringSliceFlag{Name: "approvers", Usage: "logins whose decisions count (default: the operator's login)"},
				&cli.StringSliceFlag{Name: "reviewers", Usage: "whose review a PR waiting on a person's merge requests (default: the approvers)"},
				&cli.StringFlag{Name: "inbox", Usage: "the private repository for guppi's records (default ops-<portfolio>)"},
				&cli.StringFlag{Name: "voice", Usage: "how you want a session to speak to you (operator.local.md)"},
				&cli.StringFlag{Name: "cast", Usage: "who holds the stages: roles (the role personas), custom (with --names), or a cast: " +
					strings.Join(starter.CastIDs(), ", ")},
				&cli.StringSliceFlag{Name: "names", Usage: "a custom cast's names, role=name: pm=ada,researcher=grace,qa=linus,developer=ken,reviewer=barbara"},
				&cli.StringFlag{Name: "policy", Usage: "how much guppi does on its own: careful (an approver authorizes every build; a person merges), " +
					"trusted (the PM authorizes small bugs and chores), hands-off (and guppi merges green, reviewed PRs and replies on public issues)", Value: "careful"},
				&cli.StringFlag{Name: "intake", Usage: "how issues enter: label (a person labels status/triage), trusted (new issues from trusted authors), all (every new issue)", Value: "label"},
				&cli.IntFlag{Name: "intake-per-day", Usage: "with --intake all, at most this many a day (default 10)"},
				&cli.StringFlag{Name: "intake-since", Usage: "with --intake trusted or all, issues opened from this date, YYYY-MM-DD (default today)"},
				&cli.IntFlag{Name: "max-in-flight", Usage: "builds at once (default 2)"},
				&cli.StringFlag{Name: "merge-method", Usage: "squash, merge or rebase, when guppi merges (default squash)"},
				&cli.StringSliceFlag{Name: "protected", Usage: "the protected paths, globs, replacing the default list (none for no list)"},
				&cli.StringSliceFlag{Name: "trusted-authors", Usage: "whose issues the PM may authorize (default the approvers)"},
				&cli.StringFlag{Name: "community", Usage: "outside PRs: auto (each new one gets a safety read; the default when public) " +
					"or requested (only on an approver's review/requested label; the default when private)"},
				&cli.StringFlag{Name: "community-since", Usage: "with --community auto, PRs opened from this date, YYYY-MM-DD (default today)"},
				&cli.StringSliceFlag{Name: "community-ignore", Usage: "logins --community auto leaves alone, replacing the default " +
					strings.Join(starter.DefaultIgnore, ",") + " (none for no list)"},
				&cli.BoolFlag{Name: "characters", Usage: "the same as --cast bobiverse: guppi's own characters"},
			},
			Action: runInit,
		}}, reviewCommands()...),
	})
}
