package personas

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/ekristen/guppi/pkg/common"
	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/defaults"
	"github.com/ekristen/guppi/pkg/persona"
)

// side is one build being looked at: its cache and what to call it.
type side struct {
	cache string
	label string
	info  persona.BuildInfo
}

// buildSide builds REF of the configuration (the working tree when empty) into
// a scratch cache under TMP. A build that fails the check is an error: what it
// would compile is not what a box would get.
func buildSide(tmp, ref string) (*side, error) {
	root := config.Root()
	cache, err := os.MkdirTemp(tmp, "build-")
	if err != nil {
		return nil, err
	}
	var rep *persona.Report
	s := &side{cache: cache, label: "working tree"}
	if ref == "" {
		if rep, err = persona.Build(root, cache, true, io.Discard); err == nil && len(rep.Errors) == 0 {
			s.info, err = persona.ReadBuildInfo(cache)
		}
	} else {
		s.label = ref
		rep, s.info, err = persona.BuildAt(root, ref, cache)
	}
	if err != nil {
		return nil, err
	}
	if n := len(rep.Errors); n > 0 {
		show := rep.Errors
		if n > 5 {
			show = append(show[:5:5], fmt.Sprintf("... and %d more", n-5))
		}
		return nil, fmt.Errorf("%s fails the check (%d errors):\n  %s", s.label, n, strings.Join(show, "\n  "))
	}
	if t := s.info.Tag(); t != "" && t != s.label {
		s.label += " (" + t + ")"
	}
	return s, nil
}

func runDiff(_ context.Context, c *cli.Command) error {
	if err := config.CheckRoot(); err != nil {
		return err
	}
	if c.Bool("shipped") {
		return runShippedDiff(c)
	}
	from, to := "HEAD", ""
	switch c.Args().Len() {
	case 0:
	case 1:
		from = c.Args().Get(0)
	case 2:
		from, to = c.Args().Get(0), c.Args().Get(1)
	default:
		return fmt.Errorf("diff takes at most two revisions, FROM and TO")
	}
	tmp, err := os.MkdirTemp("", "guppi-diff-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	a, err := buildSide(tmp, from)
	if err != nil {
		return err
	}
	b, err := buildSide(tmp, to)
	if err != nil {
		return err
	}
	changes, err := persona.DiffBuilds(a.cache, b.cache)
	if err != nil {
		return err
	}
	fmt.Printf("compiled configuration, %s -> %s\n", a.label, b.label)
	if len(changes) == 0 {
		fmt.Println("no compiled file changes")
		return nil
	}
	files := 0
	for _, ch := range changes {
		files += len(ch.Places)
	}
	fmt.Printf("%d %s in %d %s:\n", len(changes), plural(len(changes), "change", "changes"),
		files, plural(files, "file", "files"))
	persona.PrintStat(os.Stdout, changes)
	if !c.Bool("stat") {
		persona.PrintChanges(os.Stdout, changes, a.label, b.label)
	}
	if c.Bool("exit-code") {
		return common.Exit(1, "")
	}
	return nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func runShow(_ context.Context, c *cli.Command) error {
	if err := config.CheckRoot(); err != nil {
		return err
	}
	if c.Args().Len() > 2 {
		return fmt.Errorf("show takes a persona and a file, not %v", c.Args().Slice())
	}
	s := &side{cache: config.CacheDir(), label: "installed build"}
	if at := c.String("at"); at != "" {
		// A box tag says -dirty when its build had uncommitted changes: those aren't
		// in git, so the commit under them is the nearest there is.
		if base, ok := strings.CutSuffix(at, "-dirty"); ok {
			fmt.Fprintf(os.Stderr, "%s was built with uncommitted changes; showing %s as committed\n", at, base)
			at = base
		}
		tmp, err := os.MkdirTemp("", "guppi-show-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		if s, err = buildSide(tmp, at); err != nil {
			return err
		}
	} else {
		info, err := persona.ReadBuildInfo(s.cache)
		if err != nil {
			return err
		}
		if t := info.Tag(); t != "" {
			s.label += " (" + t + ")"
		}
	}
	dist := filepath.Join(s.cache, "dist")
	fmt.Fprintln(os.Stderr, s.label)
	switch c.Args().Len() {
	case 0:
		entries, err := os.ReadDir(dist)
		if err != nil {
			return fmt.Errorf("no build in %s (guppi personas compile): %w", s.cache, err)
		}
		for _, e := range entries {
			if e.IsDir() {
				fmt.Println(e.Name())
			}
		}
		return nil
	case 1:
		dir := filepath.Join(dist, c.Args().Get(0))
		var files []string
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() {
				rel, _ := filepath.Rel(dir, p)
				files = append(files, filepath.ToSlash(rel))
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("no persona %s in the build: %w", c.Args().Get(0), err)
		}
		slices.Sort(files)
		for _, f := range files {
			fmt.Println(f)
		}
		return nil
	}
	name, file := c.Args().Get(0), filepath.Clean(c.Args().Get(1))
	if filepath.IsAbs(file) || file == ".." || strings.HasPrefix(file, "../") {
		return fmt.Errorf("%s is not a file of the persona", file)
	}
	b, err := os.ReadFile(filepath.Join(dist, name, file))
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(b)
	return err
}

func reviewCommands() []*cli.Command {
	return []*cli.Command{{
		Name:      "diff",
		Usage:     "compile two revisions of the configuration and show how what each persona gets changes",
		ArgsUsage: "[FROM [TO]]",
		Description: "FROM is a git revision of the configuration directory (HEAD when left out); TO is " +
			"another, or the working tree when left out: what guppi watch would install. Both are " +
			"compiled and checked in scratch copies; the installed build is not touched. A change the " +
			"compiler writes to several files (AGENTS.md, CLAUDE.md, PERSONA.md; a skill shared by " +
			"personas) is shown once, with every file it is in.",
		Flags: []cli.Flag{
			&cli.BoolFlag{Name: "stat", Usage: "list the files that change, without the diffs"},
			&cli.BoolFlag{Name: "exit-code", Usage: "exit 1 when anything changes"},
			&cli.BoolFlag{Name: "shipped", Usage: "instead: each file the configuration replaces, against the one this guppi ships"},
		},
		Action: runDiff,
	}, {
		Name:      "show",
		Usage:     "list or print what a build gives a persona: the installed one, or the one of a commit",
		ArgsUsage: "[PERSONA [FILE]]",
		Description: "With no persona, the personas; with one, its files; with a file, the file. --at " +
			"compiles a commit instead of reading the installed build: a box's config= tag names the " +
			"commit it ran (with -dirty when the build had uncommitted changes, which are not in git).",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "at", Usage: "a git revision of the configuration, or a box's config= tag"},
		},
		Action: runShow,
	}}
}

// runShippedDiff prints how each file the configuration replaces differs from the
// one this guppi ships.
func runShippedDiff(c *cli.Command) error {
	if c.Args().Len() > 0 {
		return fmt.Errorf("--shipped compares the working tree; drop %v", c.Args().Slice())
	}
	text, err := persona.ShippedDiff(config.Root(), defaults.FS())
	if err != nil {
		return err
	}
	if text == "" {
		fmt.Println("no file of the configuration replaces a shipped one differently")
		return nil
	}
	fmt.Print(text)
	if c.Bool("exit-code") {
		return common.Exit(1, "")
	}
	return nil
}
