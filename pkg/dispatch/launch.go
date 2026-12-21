package dispatch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/ekristen/guppi/pkg/boxlog"
	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/forgeapi"
	"github.com/ekristen/guppi/pkg/persona"
	"github.com/ekristen/guppi/pkg/policy"
)

const cloneTail = " This box has no checkout: clone https://{host}/{owner}/{repo}.git as {who} with your " +
	"{forge} token, as the {skill} skill describes, and work there."

// boxToken writes a fresh installation token of WHO's GitHub App into WHO's
// discobox secret, so the box starts with the full hour: discobox can't mint App
// tokens itself yet. Nothing for a persona with no App (or on Forgejo).
func (d *Dispatcher) boxToken(ctx context.Context, who, repo string) error {
	secret := d.P.Secrets[who]
	if d.P.Kind != "github" || d.P.Apps[who] == "" || secret == "" {
		return nil
	}
	if d.minter == nil {
		d.appTokens(d.P)
	}
	if repo != "" {
		if err := d.minter.Reaches(ctx, who, d.P.Owner, repo); err != nil {
			return err
		}
	}
	tok, exp, err := d.minter.Fresh(ctx, who, d.P.Owner, true)
	if err != nil {
		return err
	}
	if err := d.D.SetToken(ctx, secret, tok, exp); err != nil {
		return fmt.Errorf("%s's secret %s: %w (guppi secrets --fix creates it)", who, secret, err)
	}
	return nil
}

// GateError is the usage gate's refusal of a launch: not now.
type GateError struct {
	Persona string
	Reasons []string
}

func (e *GateError) Error() string {
	return fmt.Sprintf("not launching %s: %s", e.Persona, strings.Join(e.Reasons, "; "))
}

// Refusal is a launch the dispatcher won't make.
type Refusal struct{ Msg string }

func (e *Refusal) Error() string { return e.Msg }

func refuse(format string, a ...any) error { return &Refusal{Msg: fmt.Sprintf(format, a...)} }

// HeadCommit is the commit a branch names, which a launch is pinned to. This host
// has no git login for the forge, and discobox would otherwise look the branch up
// with git here.
func (d *Dispatcher) HeadCommit(ctx context.Context, repo, branch string) (string, error) {
	b, err := d.F.Branch(ctx, d.P.Owner, repo, branch)
	if err != nil {
		return "", err
	}
	return b.Commit.ID, nil
}

// checkout is how a lab box for who gets the repository, by the policy's checkouts:
// the ref to launch on, env to add, and whether the prompt tells it to clone.
func (d *Dispatcher) checkout(ctx context.Context, who, repo string) (string, map[string]string, bool, error) {
	pol, err := policy.Load()
	if err != nil {
		return "", nil, false, err
	}
	mode := pol.CheckoutMode()
	if mode != "pool" && mode != "clone" {
		return "", nil, false, fmt.Errorf("policy checkouts is %q; want pool or clone", mode)
	}
	if mode == "pool" && d.Who.HasCheckout(who) {
		h, err := d.HeadCommit(ctx, repo, "main")
		return h, map[string]string{}, false, err
	}
	// Told to clone only when its role can fetch: Bill's and the merge gate's can't,
	// and Khan was never told to. GIT_CREDENTIALS=ask: with no source nothing is
	// pulled, and a discobox without the fork's ADR 512 refuses launch.sh's default.
	return "main", map[string]string{"NO_SOURCE": "1", "GIT_CREDENTIALS": "ask"}, d.Who.HasCheckout(who) && who != d.Who.PM, nil
}

var boxIDRe = regexp.MustCompile(`^sbx_\w+$`)

// launchInput is a portfolio launch of persona who on REPO at REF, with the checkout's
// settings (checkout's env: NO_SOURCE, GIT_CREDENTIALS) applied.
func (d *Dispatcher) launchInput(repo, ref, prompt string, co map[string]string) persona.LaunchInput {
	return persona.LaunchInput{Forge: d.P.Kind, Portfolio: d.P.Name, Owner: d.P.Owner, Repo: repo, Ref: ref, Prompt: prompt,
		NoSource: co["NO_SOURCE"] != "", GitCredentials: co["GIT_CREDENTIALS"]}
}

// grantPrompt tells a box the repository's grants it holds, which the shipped prose
// can't know: without it a persona reads "the box holds no real credential" and
// never tries the real service. "" without grants.
func grantPrompt(secrets, env map[string]string) string {
	if len(secrets) == 0 && len(env) == 0 {
		return ""
	}
	var parts []string
	for _, v := range sortedKeys(secrets) {
		parts = append(parts, fmt.Sprintf("%s (discobox secret %s: the proxy puts the real value on matching requests)", v, secrets[v]))
	}
	for _, v := range sortedKeys(env) {
		parts = append(parts, fmt.Sprintf("%s=%s", v, env[v]))
	}
	return " This box holds the repository's grants for this stage: " + strings.Join(parts, "; ") +
		". They are real credentials for the repository's own tests and the real service: where the item turns on " +
		"what the real service does, use them, and say in your report what you ran against it. This overrides any " +
		"line saying the box has no credentials."
}

// runLaunch launches a persona's box, after the usage gate, and returns its id. The
// discobox command is built from the persona's configuration as the installed
// build checked it (the snapshot, persona.LaunchCommand: what dist/<who>/launch.sh
// runs) and run here: no script in between.
func (d *Dispatcher) runLaunch(ctx context.Context, who string, in persona.LaunchInput) (string, error) {
	cfg, err := policy.LoadUsage()
	if err != nil {
		return "", err
	}
	if in.Prompt != "" {
		in.Prompt += fmt.Sprintf(" In anything you post on the forge, refer to the person who decides as %s, "+
			"never by name.", d.operator())
	}
	// Every stage box on an item may comment on that item's private notes, and
	// only there outside the item: opened here, at the item's first stage launch.
	// Not for Khan: he triages and parks most items, which would leave a notes
	// issue open for each; what is broken or sensitive stays in his session.
	if in.Item != "" && d.P != nil && d.P.PrivateNotes && d.P.Inbox != "" && who != d.Who.PM {
		n, err := d.notesIssue(ctx, in.Item)
		if err != nil {
			return "", err
		}
		in.Inbox, in.Notes = d.P.Inbox, strconv.Itoa(n)
		if in.Prompt != "" {
			in.Prompt += d.notesPrompt(n)
		}
	}
	// The repository's grants for the stage: credentials its own tests need.
	if d.P != nil && in.Secrets == nil && in.Env == nil {
		in.Secrets, in.Env = d.P.Grant(in.Repo, in.Stage)
		if in.Prompt != "" {
			in.Prompt += grantPrompt(in.Secrets, in.Env)
		}
	}
	reasons, err := d.U.Gate(ctx, cfg, who)
	if err != nil {
		return "", &GateError{Persona: who, Reasons: []string{"cannot read usage: " + err.Error()}}
	}
	if len(reasons) > 0 {
		return "", &GateError{Persona: who, Reasons: reasons}
	}
	// The box is tagged with the build it runs, so `guppi config show --at` can
	// rebuild what it saw.
	if in.Config == "" {
		info, err := persona.ReadBuildInfo(config.CacheDir())
		if err != nil {
			return "", fmt.Errorf("reading the build record: %w", err)
		}
		in.Config = info.Tag()
		in.Guppi = info.Guppi
	}
	l, err := persona.LaunchCommand(config.SnapshotDir(), config.DistDir(), who, in)
	if err != nil {
		return "", err
	}
	if err := d.boxToken(ctx, who, in.Repo); err != nil {
		return "", err
	}
	out, runErr := d.D.RunIn(ctx, l.Dir, l.Env, l.Args...)
	box := persona.BoxID(out)
	if box == "" {
		for _, f := range strings.Fields(string(out)) {
			if boxIDRe.MatchString(f) {
				box = f
				break
			}
		}
	}
	if runErr != nil || !boxIDRe.MatchString(box) {
		msg := tail(string(out), 800)
		if runErr != nil {
			msg += runErr.Error()
		}
		return "", fmt.Errorf("launch failed:\n%s", msg)
	}
	if l.Signing != "" {
		// A box that would push unsigned commits is no box to work in.
		if _, err := d.D.R.Run(ctx, "secret", "bind", l.Signing, box, "--as", "GIT_SIGNING_KEY", "--raw",
			"file"); err != nil {
			if aerr := d.D.Archive(ctx, box); aerr != nil {
				return "", fmt.Errorf("binding signing key %s to %s: %w; archiving it: %v", l.Signing, box, err, aerr)
			}
			return "", fmt.Errorf("binding signing key %s to %s (archived): %w", l.Signing, box, err)
		}
	}
	return box, nil
}

func tail(s string, n int) string {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}

func fill(tpl string, vals map[string]string) string {
	for k, v := range vals {
		tpl = strings.ReplaceAll(tpl, "{"+k+"}", v)
	}
	return tpl
}

// Launch claims the item and launches the persona that holds its status. dry says
// what it would launch. It returns the box.
func (it *Item) Launch(dry bool) (string, error) {
	st := it.Status
	stage, ok := it.d.Who.Stage(st)
	if !ok {
		return "", refuse("nothing to launch for %s in %s; %s's statuses are launched by hand", it.Ref, st, it.d.Who.PMName())
	}
	who := stage.Persona
	if it.Has(Claim) {
		return "", refuse("%s is already claimed; `release` it if its box is gone", it.Ref)
	}
	prs, err := it.PRs()
	if err != nil {
		return "", err
	}
	var open []forgeapi.PullRequest
	for _, p := range prs {
		if p.State == "open" {
			open = append(open, p)
		}
	}
	pr := ""
	if len(open) == 1 {
		pr = strconv.Itoa(open[0].Number)
	}
	if strings.Contains(stage.Tail, "{pr}") && pr == "" {
		return "", refuse("%s needs exactly one open PR to launch %s", it.Ref, who)
	}
	vals := map[string]string{"ref": it.Ref, "owner": it.d.P.Owner, "repo": it.Repo, "pr": pr,
		"host": it.d.P.Host, "who": who, "pm": it.d.Who.PMName(), "forge": "Forgejo", "skill": "fj"}
	if it.d.P.Kind == "github" {
		vals["forge"], vals["skill"] = "GitHub", "gh"
	}
	prompt := fmt.Sprintf("Event (dispatcher): %s on %s ", it.Ref, it.d.where()) + fill(stage.Tail, vals)
	if t := it.Tracks(); t != nil {
		if who == it.d.Who.Dev {
			return "", refuse("%s tracks an external PR; its author, not %s, changes it", it.Ref, it.d.Who.Dev)
		}
		p, err := it.PR(t.PR)
		if err != nil {
			return "", err
		}
		req, err := it.d.extRequest(it, it.Repo, p)
		if err != nil {
			return "", err
		}
		if req.Runnable() {
			prompt += fmt.Sprintf(" It is the tracking issue for an external PR by %s, which %s labeled %s: an "+
				"untrusted external PR.", t.Opener, req.By, ExtLabel)
		} else {
			if who != it.d.Who.Review {
				return "", refuse("%s tracks an outside PR no approver labeled %s; only %s reads it", it.Ref, ExtLabel,
					it.d.Who.Review)
			}
			prompt += fmt.Sprintf(" It is the tracking issue for an external PR by %s, which %s tracks: an "+
				"untrusted external PR, and nobody has asked for it to run.", t.Opener, req.Who(it.d.P.Name))
		}
		if who == it.d.Who.Review {
			prompt += communityPrompt(it.d.P.Owner, it.Repo, t.PR, p.Head.SHA)
			n, _ := strconv.Atoi(pr)
			cs, err := it.Comments(n)
			if err != nil {
				return "", err
			}
			prior := false
			for _, c := range cs {
				if c.User.Login == it.d.Who.Review && forgeapi.FirstLine(c.Body) == "**Review: HUMAN REVIEW**" {
					prior = true
				}
			}
			_, setBy, err := it.StatusSetAt()
			if err != nil {
				return "", err
			}
			approver, err := it.d.isApprover(setBy)
			if err != nil {
				return "", err
			}
			if prior && approver {
				prompt += fmt.Sprintf(" %s, an approver, moved it back to status/review after your HUMAN REVIEW: they have looked "+
					"at what you listed. Do the full review.", setBy)
				if it.Has("needs/decision") && !dry {
					if err := it.Remove("needs/decision", false); err != nil {
						return "", err
					}
				}
			}
		}
	}
	ref, srcEnv, clone, err := it.d.checkout(it.ctx, who, it.Repo)
	if err != nil {
		return "", err
	}
	if clone {
		prompt += fill(cloneTail, vals)
	}
	stageName := stage.Name
	in := it.d.launchInput(it.Repo, ref, prompt, srcEnv)
	in.Item, in.Stage, in.Role = it.Ref, stageName, it.d.Who.Role(stageName)
	if stageName == "research" {
		in.Issue = strconv.Itoa(it.N)
	}
	it.sayf("  launch %s: %s", who, prompt)
	if dry {
		return "", nil
	}
	if err := it.Add(false, Claim); err != nil {
		return "", err
	}
	box, err := it.d.runLaunch(it.ctx, who, in)
	if err != nil {
		if rerr := it.releaseAfterFailedLaunch(); rerr != nil {
			return "", rerr
		}
		var ge *GateError
		if errors.As(err, &ge) {
			return "", err
		}
		return "", fmt.Errorf("%w; claim released", err)
	}
	if _, err := boxlog.NoteBox(box, stamp(time.Now()), map[string]string{"persona": who, "stage": stageName,
		"item": it.Ref}); err != nil {
		return box, err
	}
	// The box's tags (persona, item, stage) are the claim's record; none on the issue.
	it.sayf("%s", box)
	return box, nil
}

func (it *Item) releaseAfterFailedLaunch() error {
	if err := it.Refresh(); err != nil {
		return err
	}
	return it.Remove(Claim, false)
}

// LaunchKhan launches Khan on an event, claimed like a stage box, without waiting
// for him; his box is tagged event=KEY. It returns "launched", or "gate" when the
// usage gate said not now.
func (it *Item) LaunchKhan(ev, key string) (string, error) {
	return it.launchKhan(ev, key, key)
}

// launchKhan launches Khan on event KEY (the box's tag), on the model his
// persona.yaml's event_models gives MODELKEY, if any.
func (it *Item) launchKhan(ev, key, modelKey string) (string, error) {
	ref, srcEnv, _, err := it.d.checkout(it.ctx, it.d.Who.PM, it.Repo)
	if err != nil {
		return "", err
	}
	in := it.d.launchInput(it.Repo, ref, ev, srcEnv)
	in.Role, in.Item, in.Stage, in.Event = it.d.Who.Role("pm"), it.Ref, "pm", key
	model, err := EventModel(it.d.Who.PM, modelKey)
	if err != nil {
		return "", err
	}
	in.Model = model
	if err := it.Add(false, Claim); err != nil {
		return "", err
	}
	box, err := it.d.runLaunch(it.ctx, it.d.Who.PM, in)
	if err != nil {
		if rerr := it.releaseAfterFailedLaunch(); rerr != nil {
			return "", rerr
		}
		var ge *GateError
		if errors.As(err, &ge) {
			return "gate", nil
		}
		return "", fmt.Errorf("%s's launch failed, claim released: %w", it.d.Who.PMName(), err)
	}
	if _, err := boxlog.NoteBox(box, stamp(time.Now()), map[string]string{"persona": it.d.Who.PM, "stage": "pm",
		"event": key, "item": it.Ref}); err != nil {
		return "launched", err
	}
	return "launched", nil
}

// EventModel is the model persona WHO's persona.yaml, as the installed build
// checked it, gives event KEY under event_models, or "" for its default.
func EventModel(who, key string) (string, error) {
	var p struct {
		EventModels map[string]string `yaml:"event_models"`
	}
	b, err := os.ReadFile(filepath.Join(config.SnapshotDir(), "personas", who, "persona.yaml"))
	if err != nil {
		return "", err
	}
	if err := yaml.Unmarshal(b, &p); err != nil {
		return "", fmt.Errorf("personas/%s/persona.yaml: %w", who, err)
	}
	return p.EventModels[key], nil
}

func humanReviewer() (string, error) {
	pol, err := policy.Load()
	if err != nil {
		return "", err
	}
	return pol.HumanReviewer, nil
}

// operator is how text posted on the forge refers to the person who decides:
// see portfolio.OperatorHandle.
func (d *Dispatcher) operator() string {
	hr := ""
	if d.P == nil || d.P.Operator.Handle == "" { // the policy is read only when it is needed
		if h, err := humanReviewer(); err == nil {
			hr = h
		}
	}
	return d.P.OperatorHandle(hr)
}
