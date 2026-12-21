package setupgh

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/ekristen/guppi/pkg/persona"
	"github.com/ekristen/guppi/pkg/portfolio"
)

// Setup is one `guppi setup github`: the Apps (Options, less Dist, which it
// builds), then the steps after them.
type Setup struct {
	Options
	AppsOnly bool // stop after the Apps
	NoCommit bool // leave the configuration's changes uncommitted
	// Self runs this guppi with arguments on the configuration and portfolio,
	// writing to the given writer: compile, secrets, labels, doctor.
	Self func(ctx context.Context, w io.Writer, args ...string) error
}

// ErrConfig is a configuration that doesn't build; the report is in the output.
var ErrConfig = errors.New("the configuration has errors; fix them first (guppi config check)")

// GitHub builds the configuration in a scratch cache (each persona's roles,
// without touching the installed build), makes and installs the Apps, and then,
// unless AppsOnly or DryRun, runs the steps after them.
func GitHub(ctx context.Context, s Setup) error {
	w := s.Out
	scratch, err := os.MkdirTemp("", "guppi-setup-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	rep, err := persona.Build(s.Root, scratch, true, io.Discard)
	if err != nil {
		return err
	}
	if len(rep.Errors) > 0 {
		rep.Print(w)
		return ErrConfig
	}
	s.Dist = filepath.Join(scratch, "dist")
	changed, err := Run(ctx, s.Options)
	if err != nil {
		if changed {
			fmt.Fprintln(w, "\nWhat was made is written down; run setup github again to go on.")
		}
		return err
	}
	if s.DryRun || s.AppsOnly {
		return nil
	}
	return s.finish(ctx, changed)
}

// finish is the steps after the Apps, each by guppi's own command: compile the
// new identities, the inbox, the App secrets, the labels, a commit, doctor.
func (s Setup) finish(ctx context.Context, changed bool) error {
	w := s.Out
	p, err := portfolio.Load(s.Root, s.Portfolio)
	if err != nil {
		return err
	}
	fmt.Fprintln(w, "\n== compile")
	if err := s.Self(ctx, w, "personas", "compile"); err != nil {
		return err
	}
	fmt.Fprintln(w, "\n== inbox")
	inbox(ctx, w, p)
	fmt.Fprintln(w, "\n== secrets")
	if err := s.Self(ctx, w, "secrets", "--fix"); err != nil {
		fmt.Fprintf(w, "secrets: %v (go on; doctor reports it)\n", err)
	}
	fmt.Fprintln(w, "\n== labels")
	if err := s.Self(ctx, w, "labels", "--apply"); err != nil {
		fmt.Fprintf(w, "labels: %v (go on; doctor reports it)\n", err)
	}
	if changed && !s.NoCommit {
		fmt.Fprintln(w, "\n== commit")
		Commit(ctx, w, s.Root, "setup github: "+s.Portfolio, "personas", "portfolios")
	}
	fmt.Fprintln(w, "\n== doctor")
	return s.Self(ctx, w, "doctor")
}

// inbox makes the private inbox repository with gh, as the operator, when it is
// missing: an App can't make a repository under a user.
func inbox(ctx context.Context, w io.Writer, p *portfolio.Portfolio) {
	repo := p.Owner + "/" + p.Inbox
	if _, err := exec.LookPath("gh"); err != nil {
		fmt.Fprintf(w, "no gh: make %s yourself (private), and install the Apps on it\n", repo)
		return
	}
	if exec.CommandContext(ctx, "gh", "repo", "view", repo, "--json", "name").Run() == nil { //nolint:gosec // a repository name
		fmt.Fprintf(w, "%s exists\n", repo)
		return
	}
	cmd := exec.CommandContext(ctx, "gh", "repo", "create", repo, "--private", "--description", //nolint:gosec // as above
		"guppi's records for "+p.Name)
	cmd.Stdout, cmd.Stderr = w, w
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(w, "gh repo create %s: %v: make it yourself (private)\n", repo, err)
		return
	}
	fmt.Fprintf(w, "made %s (private). An App installed on selected repositories needs it added: each App's "+
		"installation settings on GitHub\n", repo)
}

// Commit commits PATHS in ROOT with MSG, making ROOT a git repository first if
// it isn't one. Nothing to commit is not an error.
func Commit(ctx context.Context, w io.Writer, root, msg string, paths ...string) {
	git := func(args ...string) error {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...) //nolint:gosec // fixed arguments
		cmd.Stdout, cmd.Stderr = w, w
		return cmd.Run()
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); errors.Is(err, os.ErrNotExist) {
		if err := git("init", "-q"); err != nil {
			fmt.Fprintf(w, "git init: %v: nothing committed\n", err)
			return
		}
	}
	if err := git(append([]string{"add", "-A", "--"}, paths...)...); err != nil {
		fmt.Fprintf(w, "git add: %v\n", err)
		return
	}
	if exec.CommandContext(ctx, "git", "-C", root, "diff", "--cached", "--quiet").Run() == nil { //nolint:gosec // fixed
		fmt.Fprintln(w, "nothing to commit")
		return
	}
	if err := git("commit", "-q", "-m", msg); err != nil {
		fmt.Fprintf(w, "git commit: %v\n", err)
		return
	}
	fmt.Fprintf(w, "committed %q\n", msg)
}
