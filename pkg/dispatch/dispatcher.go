// Package dispatch is the deterministic half of the dispatcher. It does the parts of the pipeline that need no
// judgment, so no agent box is spent on them:
//
//   - transcription: read the stage artifact's first line and author, move the
//     issue's status/ label as skills/plan-issue (Part 2) says, apply the send-back
//     cap, and say when Khan is still needed;
//   - claims: the `claimed` label goes on before a stage box launches and comes off
//     on every move, so nothing launches a second box on the same stage. Which box
//     holds it, and what Khan was launched on, are the boxes' own tags (item,
//     persona, stage, event): nothing about a claim is written on the issue;
//   - the end of a run: Khan files every "Found, not caused by this change" entry
//     once, and the run's boxes and usage go in a `Run record: ITEM` issue in
//     lab/ops.
//
// Everything is written as guppi, the dispatcher's own account: an Issues and Pull
// Requests writer that can't push. Anything outside the table is refused, never
// guessed: it says KHAN: with the event to launch him on.
//
// GUPPI's voice, in the few lines it writes: dry, literal, deadpan. It states what
// it did and why, in the fewest words, and signs as GUPPI with its version.
package dispatch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/ekristen/guppi/pkg/boxlog"
	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/discobox"
	"github.com/ekristen/guppi/pkg/forgeapi"
	"github.com/ekristen/guppi/pkg/forgejo"
	"github.com/ekristen/guppi/pkg/github"
	"github.com/ekristen/guppi/pkg/persona"
	"github.com/ekristen/guppi/pkg/portfolio"
	"github.com/ekristen/guppi/pkg/state"
	"github.com/ekristen/guppi/pkg/usage"
)

// Version is GUPPI's version, which it signs with. Each upgrade (a version bump,
// with a line in docs/lab.md) may add a little attitude; never opinions about the
// work, which are Khan's and the operator's.
const Version = "2.0"

// Sign is GUPPI's signature.
const Sign = "GUPPI v" + Version

// Claim is the label that marks an item a box holds.
const Claim = "claimed"

// An outside contributor's PR enters only when the operator (the policy's human_reviewer)
// adds this label to the PR themselves. The dispatcher files a tracking issue for it.
const (
	ExtLabel = "review/requested"
	ExtTitle = "External PR "
)

// Dispatcher holds the clients the pipeline's moves are made with, and the
// portfolio it makes them in.
type Dispatcher struct {
	F forgeapi.Forge
	D *discobox.Client

	P   *portfolio.Portfolio // where the work is: forge host, owner, inbox
	Who Roster               // who holds each stage there

	cfgHash string         // the configuration inputs Recompile last compiled or refused
	notes   map[string]int // item ref -> its private notes issue in the inbox, once opened
	U       *usage.Service
	Store   *state.Store // optional: the watch loop's picture, for the API and TUI
	Out     io.Writer    // the log; stdout when nil

	minter *github.Minter // GitHub App tokens, kept across portfolio reloads

	// pollEvery is how often wait-for-box polls; tests shorten it.
	pollEvery time.Duration
}

// New returns a dispatcher on the real forge and discobox, for the portfolio
// guppi runs (config.Portfolio), from the installed build's snapshot. The
// configuration is built first, so the snapshot is the configuration as it is now
// (a new guppi may not read the snapshot an older one left). A configuration that
// fails its check leaves the last good build, which is used, with a warning; with
// no build at all, New fails.
func New() (*Dispatcher, error) {
	dc := discobox.New()
	d := &Dispatcher{D: dc, U: usage.New(dc), Out: os.Stdout, pollEvery: 10 * time.Second}
	if stale, err := buildStale(); err != nil || stale {
		if _, err := d.Recompile(); err != nil {
			if _, serr := os.Stat(config.SnapshotDir()); errors.Is(serr, fs.ErrNotExist) {
				return nil, fmt.Errorf("no build to dispatch from: %w", err)
			}
			fmt.Fprintf(os.Stderr, "guppi: %v\n", err)
		}
	}
	if err := d.LoadPortfolio(); err != nil {
		return nil, err
	}
	return d, nil
}

// buildStale is whether the installed build isn't of the configuration's inputs
// as they are now: none yet, one from before snapshots, or the inputs changed.
func buildStale() (bool, error) {
	if _, err := os.Stat(config.SnapshotDir()); err != nil {
		return true, nil
	}
	h, err := config.InputsHash(config.Root())
	if err != nil {
		return false, err
	}
	info, err := persona.ReadBuildInfo(config.CacheDir())
	return err != nil || info.Inputs != h, nil
}

// LoadPortfolio reads the portfolio from the installed build's snapshot and points
// the forge client at it. On an error, the dispatcher keeps what it had.
func (d *Dispatcher) LoadPortfolio() error {
	p, err := portfolio.Load(config.SnapshotDir(), config.Portfolio())
	if err != nil {
		return err
	}
	d.UsePortfolio(p)
	return nil
}

// UsePortfolio sets the portfolio the dispatcher works in, with a client for its
// forge's kind at its API. A client pointed elsewhere (a test's server) stays
// there, as the portfolio's dispatcher.
//
// The client answers in persona names (forgeapi.WithAccounts): a persona's
// account on the forge may be called otherwise, as a GitHub App's is.
func (d *Dispatcher) UsePortfolio(p *portfolio.Portfolio) {
	base := forgeapi.Unwrap(d.F)
	switch c := base.(type) {
	case *forgejo.Client:
		if p.Kind != "forgejo" {
			base = d.newForge(p)
			break
		}
		if c.Base == "" || (d.P != nil && c.Base == d.P.API()) {
			c.Base = p.API()
		}
		c.Self = p.Dispatcher
	case *github.Client:
		if p.Kind != "github" {
			base = d.newForge(p)
			break
		}
		if d.P != nil && c.Base == d.P.API() {
			c.Base = p.API()
		}
		c.Self = p.Dispatcher
		if c.Token == nil || d.minter != nil { // not a test's own tokens
			c.Token = d.appTokens(p)
		}
		c.Installed = p.Apps[p.Dispatcher] != ""
	default:
		base = d.newForge(p)
	}
	d.F = forgeapi.WithAccounts(base, p.Logins())
	d.P, d.Who = p, NewRoster(p)
}

// newForge is a client for P's forge, as its dispatcher.
func (d *Dispatcher) newForge(p *portfolio.Portfolio) forgeapi.Forge {
	if p.Kind == "github" {
		c := github.New(p.API(), p.Dispatcher)
		c.Token = d.appTokens(p)
		c.Installed = p.Apps[p.Dispatcher] != "" // the portfolio is what guppi's App is installed on
		c.MergeToken = d.mergeToken
		return c
	}
	return forgejo.New(p.API(), p.Dispatcher)
}

// appTokens is the token of each account of P on GitHub: its App's installation
// token, minted from .keys/<slug>.app.pem, for an account with an App, else its
// token file. The Minter outlives a reload, keeping the tokens it still may.
func (d *Dispatcher) appTokens(p *portfolio.Portfolio) func(ctx context.Context, who, owner string) (string, error) {
	apps := map[string]github.App{}
	for name, issuer := range p.Apps {
		// guppi's everyday token never writes code: its merges have their own.
		apps[name] = github.App{Issuer: issuer, Key: github.AppKey(p.Login(name)), ReadContents: name == p.Dispatcher}
	}
	if d.minter == nil {
		d.minter = &github.Minter{}
	}
	d.minter.Use(p.API(), apps)
	return d.minter.Token
}

// mergePerms is all a merge's token may do: write the repository's contents (the
// merge PUT). It reaches the one repository merged into, and is revoked after.
var mergePerms = map[string]string{"contents": "write"}

// workflowMergePerms is a merge's token when the PR changes a workflow: GitHub
// refuses an App's merge of one without the workflows permission.
var workflowMergePerms = map[string]string{"contents": "write", "workflows": "write"}

// mergeToken is the token a merge as WHO into OWNER/REPO is made with: for WHO's
// App, a token for that repository with mergePerms alone, revoked when the merge
// is done; for an account with no App, none (its token file merges).
func (d *Dispatcher) mergeToken(ctx context.Context, who, owner, repo string, workflows bool) (string, func(), error) {
	if d.minter == nil || d.P.Apps[who] == "" {
		return "", func() {}, nil
	}
	perms := mergePerms
	if workflows {
		perms = workflowMergePerms
	}
	tok, err := d.minter.Scoped(ctx, who, owner, repo, perms)
	if err != nil {
		return "", nil, err
	}
	return tok, func() {
		// Revoked on its own clock: the merge's context may be the one that ended.
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if err := d.minter.Revoke(rctx, tok); err != nil {
			d.sayf("%s/%s: revoking the merge token: %v (it expires within the hour)", owner, repo, err)
		}
	}, nil
}

// where is the portfolio's forge in an event's words: "Forgejo HOST", "GitHub HOST".
func (d *Dispatcher) where() string {
	kind := "Forgejo"
	if d.P.Kind == "github" {
		kind = "GitHub"
	}
	return kind + " " + d.P.Host
}

func (d *Dispatcher) out() io.Writer {
	if d.Out == nil {
		return os.Stdout
	}
	return d.Out
}

// Say logs a timestamped line, as the watch loop's log does, and records it as an
// event for the TUI.
func (d *Dispatcher) Say(ref, kind, detail, text string) {
	now := time.Now()
	fmt.Fprintf(d.out(), "[%s] %s\n", now.Format("15:04:05"), text)
	if d.Store != nil {
		d.Store.AddEvent(state.Event{At: now, Ref: ref, Kind: kind, Detail: detail, Text: text})
	}
}

// sayf logs a line that isn't about one item.
func (d *Dispatcher) sayf(format string, a ...any) {
	d.Say("", "", "", fmt.Sprintf(format, a...))
}

// Box is a box launched for an item, from its tags or the box log.
type Box struct {
	ID      string    `json:"id"`
	At      time.Time `json:"at"`
	Persona string    `json:"persona"`
	Stage   string    `json:"stage"`
	Event   string    `json:"event"`
	Item    string    `json:"item"`
}

func (b Box) tags() map[string]string {
	return map[string]string{"persona": b.Persona, "stage": b.Stage, "event": b.Event, "item": b.Item}
}

// utcSecond is a time as the dispatcher stores and compares them: UTC, whole seconds.
func utcSecond(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	return t.UTC().Truncate(time.Second)
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02T15:04:05Z")
}

func parseStamp(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05Z07:00", "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return utcSecond(t)
		}
	}
	return time.Time{}
}

// BoxesTagged is every box carrying every tag (KEY or KEY=VALUE), oldest first.
// Boxes discobox has purged (or archived: ls leaves those out) come from the box
// log; a persona box discobox lists that the log lacks is added to it, so the log
// keeps boxes launched by hand too.
func (d *Dispatcher) BoxesTagged(ctx context.Context, tags ...string) ([]Box, error) {
	listed, err := d.D.List(ctx, false, tags...)
	if err != nil {
		return nil, err
	}
	out := map[string]Box{}
	for i := range listed {
		b := listed[i]
		x := Box{ID: b.ID, At: utcSecond(b.CreatedAt), Persona: b.Tags["persona"], Stage: b.Tags["stage"],
			Event: b.Tags["event"], Item: b.Tags["item"]}
		out[b.ID] = x
		if x.Persona != "" {
			if _, err := boxlog.NoteBox(x.ID, stamp(x.At), x.tags()); err != nil {
				return nil, err
			}
		}
	}
	logged, err := boxlog.Launches()
	if err != nil {
		return nil, err
	}
	for id, e := range logged {
		if _, ok := out[id]; ok {
			continue
		}
		x := Box{ID: id, At: parseStamp(e.At), Persona: e.Persona, Stage: e.Stage, Event: e.Event, Item: e.Item}
		if matchTags(x.tags(), tags) {
			out[id] = x
		}
	}
	res := make([]Box, 0, len(out))
	for _, b := range out {
		res = append(res, b)
	}
	sort.SliceStable(res, func(i, j int) bool {
		if !res[i].At.Equal(res[j].At) {
			return res[i].At.Before(res[j].At)
		}
		return res[i].ID < res[j].ID
	})
	return res, nil
}

func matchTags(have map[string]string, tags []string) bool {
	for _, t := range tags {
		k, v, hasV := strings.Cut(t, "=")
		if have[k] == "" || (hasV && have[k] != v) {
			return false
		}
	}
	return true
}

// Repos is the portfolio's repositories, without its inbox.
func (d *Dispatcher) Repos(ctx context.Context) ([]string, error) {
	repos, err := d.F.Repos(ctx, d.P.Owner)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range repos {
		if r.Name != d.P.Inbox {
			out = append(out, r.Name)
		}
	}
	return out, nil
}
