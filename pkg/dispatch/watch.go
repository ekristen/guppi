package dispatch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ekristen/guppi/pkg/api"
	"github.com/ekristen/guppi/pkg/common"
	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/forgeapi"
	"github.com/ekristen/guppi/pkg/policy"
	"github.com/ekristen/guppi/pkg/state"
	"github.com/ekristen/guppi/pkg/usage"
)

// Priority is the launch order when there is room: finish work before starting it.
var Priority = []string{"status/qa", "status/review", "status/implement", "pm",
	"status/repro", "status/backlog", "status/requested", "status/triage"}

func priorityOf(key string) int {
	for i, k := range Priority {
		if k == key {
			return i
		}
	}
	return len(Priority)
}

// Active are the statuses the loop looks at: let in (status/triage), sent to
// planning by the operator (status/requested), and not yet finished or parked.
var Active = map[string]bool{"status/triage": true, "status/requested": true, "status/drafted": true, "status/repro": true,
	"status/backlog": true, "status/implement": true, "status/review": true, "status/qa": true, "status/merge": true}

// Settled are outcomes after which nothing more happens without the operator.
var Settled = map[string]bool{KindClosed: true, KindOperator: true, KindIdle: true, KindStale: true, "gone": true}

// ItemRef names an item.
type ItemRef struct {
	Repo string
	N    int
}

// ActiveItems is open issues in the portfolio's repositories that carry an active
// status, and any issue, open or closed, that still carries `claimed`: Khan can
// place an item somewhere inactive while his claim is on, and a merge closes an
// issue before it reaches status/done. A merged item whose found bugs Khan files
// before it moves to status/done stays closed in status/merge between his turns.
func (d *Dispatcher) ActiveItems(ctx context.Context) ([]ItemRef, error) {
	repos, err := d.Repos(ctx)
	if err != nil {
		return nil, err
	}
	var out []ItemRef
	seen := map[ItemRef]bool{}
	for _, repo := range repos {
		open, err := d.F.Issues(ctx, d.P.Owner, repo, forgeapi.IssueQuery{})
		if err != nil {
			return nil, err
		}
		for _, it := range open {
			names := it.LabelNames()
			active := names[Claim]
			for n := range names {
				active = active || Active[n]
			}
			if active {
				r := ItemRef{repo, it.Number}
				seen[r] = true
				out = append(out, r)
			}
		}
		for _, lab := range []string{Claim, "status/merge"} {
			closed, err := d.F.Issues(ctx, d.P.Owner, repo, forgeapi.IssueQuery{State: "closed", Labels: []string{lab}})
			if err != nil {
				return nil, err
			}
			for _, it := range closed {
				r := ItemRef{repo, it.Number}
				if !seen[r] {
					seen[r] = true
					out = append(out, r)
				}
			}
		}
	}
	return out, nil
}

// WatchOptions configure the portfolio loop.
type WatchOptions struct {
	Every        time.Duration
	Once         bool
	Items        []int // only these issues of aws-nuke
	UntilSettled bool
	Serve        bool // serve the control API for the TUI
	UsageWatch   bool // also pause and resume boxes against the usage limits
}

// lock takes the loop's lock, so two watches never run at once.
func lock() (*os.File, error) {
	dir := config.WatchLockDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "watch-"+config.Portfolio()+".lock"), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	fd := int(f.Fd()) //nolint:gosec // a file descriptor fits an int
	if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, common.Exit(1, "another watch already runs for "+config.Portfolio())
	}
	return f, nil
}

type controller struct {
	d    *Dispatcher
	wake chan struct{}
}

func (c *controller) SetPaused(paused bool) error {
	if err := policy.SetPaused(paused); err != nil {
		return err
	}
	c.d.Store.Update(func(s *state.Snapshot) { s.Policy.Paused = paused })
	word := "resumed"
	if paused {
		word = "paused"
	}
	c.d.sayf("watch: policy %s from the TUI", word)
	select {
	case c.wake <- struct{}{}:
	default:
	}
	return nil
}

// Watch is the portfolio loop: every pass, step every active item without
// launching (which transcribes verdicts, reaps Khan's boxes and finds what's
// ready), then launch the ready ones in priority order while there is room. All
// state is on the forge, so the loop can stop and start at any time.
//
//nolint:gocyclo,funlen // the loop, in one place
func (d *Dispatcher) Watch(ctx context.Context, o WatchOptions) (err error) {
	lk, err := lock()
	if err != nil {
		return err
	}
	defer lk.Close()
	cfg, err := policy.LoadUsage()
	if err != nil {
		return err
	}
	limit := cfg.Launch.MaxRunning
	if d.Store == nil {
		d.Store = state.NewStore(config.Portfolio(), common.AppVersion.Summary)
	}
	d.Store.Update(func(s *state.Snapshot) {
		s.Portfolio, s.Owner, s.Every = config.Portfolio(), d.P.Owner, int(o.Every.Seconds())
	})
	ctl := &controller{d: d, wake: make(chan struct{}, 1)}
	var wg sync.WaitGroup
	srvCtx, stopSrv := context.WithCancel(ctx)
	defer func() { stopSrv(); wg.Wait() }()
	if o.Serve {
		ln, err := api.Listen(config.SocketPath())
		if err != nil {
			return err
		}
		_ = ln.Close() // Serve listens itself; this only checks nothing else answers
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := api.Serve(srvCtx, config.SocketPath(), d.Store, ctl); err != nil && !errors.Is(err, context.Canceled) {
				d.sayf("watch: control API stopped: %v", err)
			}
		}()
	}
	d.sayf("watch: portfolio %s (%s), every %ds, at most %d working boxes", d.P.Name, d.P.Owner, int(o.Every.Seconds()), limit)
	if o.UsageWatch && !o.Once {
		// On its own clock, as `claude-usage watch` runs: a pass can wait minutes
		// on a box, and the usage watch must not wait with it.
		wg.Add(1)
		go func() {
			defer wg.Done()
			d.usageWatch(srvCtx)
		}()
	} else if o.UsageWatch {
		d.usageTick(ctx)
	}
	d.ensureSecrets(ctx)
	// Notify follows the store from here; a watch that exits on an error says so.
	if h, nerr := d.NotifyHub(); nerr != nil {
		d.sayf("watch: notify is off: %v", nerr)
	} else if h != nil && !o.Once {
		nctx, stop := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() { defer close(done); d.notifyFollow(nctx, h) }()
		defer func() {
			stop()
			<-done
			d.notifyStopped(h, err)
		}()
		d.sayf("watch: notify to %d channel(s)", len(h.Channels))
	}
	seen := map[string]string{}
	for {
		// The configuration may have changed (an edit, a pull): compile it when it has.
		// The roster follows only a build that passed the check, as dist/ does.
		if did, err := d.Recompile(); err != nil {
			d.sayf("watch: %v", err)
		} else if did {
			if err := d.LoadPortfolio(); err != nil {
				d.sayf("watch: compiled the configuration, but kept the last portfolio: %v", err)
			} else {
				d.sayf("watch: compiled the configuration")
				d.ensureSecrets(ctx)
			}
		}
		// max_running can change with the time window: read it each pass.
		limit := limit
		if cfg, err := policy.LoadUsage(); err == nil {
			if lab, err := policy.Load(); err == nil {
				if rc, err := cfg.Resolve("", lab.Portfolio, time.Now(), time.Time{}); err == nil {
					limit = rc.Launch.MaxRunning
				}
			}
		}
		passErr := d.pass(ctx, o, limit, seen)
		d.publishPass(ctx, passErr)
		if passErr != nil {
			if ctx.Err() != nil {
				return nil
			}
			d.sayf("watch: stopping: %v", passErr)
			return passErr
		}
		if o.Once {
			return nil
		}
		if o.UntilSettled && len(o.Items) > 0 {
			all := true
			for _, n := range o.Items {
				k := seen[fmt.Sprintf("%s/aws-nuke#%d", d.P.Owner, n)]
				kind, _, _ := cutKind(k)
				all = all && Settled[kind]
			}
			if all {
				d.sayf("watch: every listed item is closed or waits on the operator; stopping")
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ctl.wake:
		case <-time.After(o.Every):
		}
	}
}

func cutKind(s string) (string, string, bool) {
	for i := 0; i < len(s); i++ {
		if s[i] == 0 {
			return s[:i], s[i+1:], true
		}
	}
	return s, "", false
}

type ready struct {
	prio int
	ref  ItemRef
	it   *Item
}

// event records an item's line in the snapshot's log without printing it: the
// watch's own output gets the one hold line from sayHold instead of one per item.
func (d *Dispatcher) event(ref, kind, detail string) {
	if d.Store != nil {
		d.Store.AddEvent(state.Event{At: time.Now(), Ref: ref, Kind: kind, Detail: detail,
			Text: fmt.Sprintf("%s: %s: %s", ref, kind, detail)})
	}
}

// ideasKey is the seen entry for when IdeaCommands last listed parked ideas.
const ideasKey = "\x00ideas"

// holdKey is the seen entry for the pass's hold line, which no item ref can be.
const holdKey = "\x00hold"

// sayHold logs why ready items wait, once each time the reason changes, and once
// when the hold lifts: a closed gate or a pause is otherwise silent between passes.
func (d *Dispatcher) sayHold(seen map[string]string, why string, refs []string) {
	prev := seen[holdKey]
	switch {
	case why == "" && prev != "":
		d.sayf("watch: launching again (was held: %s)", prev)
	case why != "" && why != prev:
		d.sayf("watch: holding %d ready (%s): %s", len(refs), strings.Join(refs, ", "), why)
	}
	seen[holdKey] = why
}

func (d *Dispatcher) pass(ctx context.Context, o WatchOptions, limit int, seen map[string]string) error {
	var listed []ItemRef
	if len(o.Items) > 0 {
		for _, n := range o.Items {
			listed = append(listed, ItemRef{"aws-nuke", n})
		}
	} else {
		if _, err := d.Intake(ctx, false); err != nil {
			return fmt.Errorf("intake: %w", err)
		}
		// A bad intake setting or a failed listing lets nothing in, and stops nothing
		// else: the items already in the pipeline still move.
		if _, err := d.IssueIntake(ctx, false); err != nil {
			d.sayf("issue intake: %v", err)
		}
		// Commands on parked ideas: they move an idea into the loop before it lists.
		since := time.Now().Add(-24 * time.Hour)
		if t, err := time.Parse(time.RFC3339, seen[ideasKey]); err == nil {
			since = t.Add(-time.Minute) // the forge's updated_at and this clock may differ a little
		}
		started := time.Now()
		if done, err := d.IdeaCommands(ctx, since, false); err != nil {
			d.sayf("idea commands: %v", err)
		} else {
			seen[ideasKey] = started.Format(time.RFC3339)
			for _, l := range done {
				d.sayf("command: %s", l)
			}
		}
		var err error
		if listed, err = d.ActiveItems(ctx); err != nil {
			return err
		}
	}
	var readies []ready
	live := map[string]bool{}
	for _, r := range listed {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		kind, detail, it, err := d.Step(ctx, r.Repo, r.N, false)
		// A move hands the item to its next stage: look again now, so the handoff
		// doesn't wait a pass.
		for i := 0; i < 5 && err == nil && kind == KindMoved; i++ {
			d.Say(it.Ref, kind, detail, fmt.Sprintf("%s: %s: %s", it.Ref, kind, detail))
			kind, detail, it, err = d.Step(ctx, r.Repo, r.N, false)
		}
		ref := fmt.Sprintf("%s/%s#%d", d.P.Owner, r.Repo, r.N)
		live[ref] = true
		if err != nil {
			// A failure stops the watch, so a half-done write is
			// never retried every pass. Restart it once the cause is fixed.
			d.publishItem(ctx, ref, it, KindError, err.Error())
			return fmt.Errorf("%s: %w", ref, err)
		}
		if cur := kind + "\x00" + detail; seen[ref] != cur {
			if kind != KindReady {
				d.Say(ref, kind, detail, fmt.Sprintf("%s: %s: %s", ref, kind, detail))
			}
			seen[ref] = cur
		}
		d.publishItem(ctx, ref, it, kind, detail)
		if kind == KindReady {
			readies = append(readies, ready{priorityOf(detail), r, it})
		}
	}
	d.Store.Retire(func(it state.Item) bool { return live[it.Ref] })
	pol, err := policy.Load()
	if err != nil {
		return err
	}
	working, err := d.WorkingBoxes(ctx)
	if err != nil {
		return err
	}
	room := limit - working
	sort.SliceStable(readies, func(i, j int) bool {
		if readies[i].prio != readies[j].prio {
			return readies[i].prio < readies[j].prio
		}
		if readies[i].ref.Repo != readies[j].ref.Repo {
			return readies[i].ref.Repo < readies[j].ref.Repo
		}
		return readies[i].ref.N < readies[j].ref.N
	})
	// hold is why the ready items left wait this pass: the pause, the box limit, or
	// the usage gate's answer for the first one tried. Each held item carries it, so
	// guppi state, the TUI and the web view say why nothing starts.
	var hold, holdKind string
	var held []string
	if pol.Paused {
		hold, holdKind = "policy paused", KindHeld
	}
	for _, r := range readies {
		ref := fmt.Sprintf("%s/%s#%d", d.P.Owner, r.ref.Repo, r.ref.N)
		if hold == "" && room <= 0 {
			hold, holdKind = fmt.Sprintf("at the box limit: %d of %d working", limit-room, limit), KindHeld
		}
		if hold != "" {
			held = append(held, ref)
			if seen[ref] != holdKind+"\x00"+hold {
				seen[ref] = holdKind + "\x00" + hold
				d.event(ref, holdKind, hold)
			}
			d.publishItem(ctx, ref, r.it, holdKind, hold)
			continue
		}
		kind, detail, it, err := d.Step(ctx, r.ref.Repo, r.ref.N, true)
		if err != nil {
			d.publishItem(ctx, ref, it, KindError, err.Error())
			return fmt.Errorf("%s: %w", ref, err)
		}
		if kind == KindGate {
			hold, holdKind = "usage gate: "+detail, KindGate
			held = append(held, ref)
			if seen[ref] != kind+"\x00"+hold {
				seen[ref] = kind + "\x00" + hold
				d.event(ref, kind, hold)
			}
			d.publishItem(ctx, ref, it, kind, hold)
			continue
		}
		d.Say(ref, kind, detail, fmt.Sprintf("%s: %s: %s", ref, kind, detail))
		seen[ref] = kind + "\x00" + detail
		d.publishItem(ctx, ref, it, kind, detail)
		if kind == KindLaunched {
			room--
		}
	}
	d.sayHold(seen, hold, held)
	return nil
}

// publishItem puts one item's outcome in the snapshot.
func (d *Dispatcher) publishItem(_ context.Context, ref string, it *Item, kind, detail string) {
	if d.Store == nil {
		return
	}
	si := state.Item{Ref: ref, Kind: kind, Detail: detail, UpdatedAt: time.Now()}
	if kind == KindOperator {
		si.Waiting = detail
	}
	if it != nil {
		si.Repo, si.Number, si.Title, si.URL = it.Repo, it.N, it.Issue.Title, it.URL()
		si.Status, si.Claimed, si.IssueOpen = it.Status, it.Has(Claim), it.Issue.State == "open"
		if pol, err := policy.Load(); err == nil {
			si.MaxRounds = pol.MaxRounds()
		}
		if n, err := it.SendBacks(); err == nil {
			si.Round = n
		}
		if at, _, err := it.StatusSetAt(); err == nil {
			si.StatusSince = at
		}
		if h, err := it.History(time.Now()); err == nil {
			si.History = h
		}
	}
	d.Store.SetItem(si)
}

// publishPass puts the boxes, the budget and the policy in the snapshot, and fills
// each item's box from the box list.
func (d *Dispatcher) publishPass(ctx context.Context, passErr error) {
	if d.Store == nil {
		return
	}
	var boxes []state.Box
	newest := map[string]state.Box{}
	if listed, err := d.D.List(ctx, false); err == nil {
		for i := range listed {
			b := listed[i]
			if b.Tags["persona"] == "" {
				continue
			}
			a := b.Agent()
			_, paused := b.Tags[usage.PausedTag]
			sb := state.Box{ID: b.ID, Persona: b.Tags["persona"], Stage: b.Tags["stage"], Event: b.Tags["event"],
				Item: b.Tags["item"], Name: b.DisplayName, Created: b.CreatedAt, State: b.State, Agent: a.State,
				AgentSince: a.ReportedAt.Time, Working: b.Working(), Paused: paused}
			boxes = append(boxes, sb)
			if sb.Item != "" && (newest[sb.Item].ID == "" || sb.Created.After(newest[sb.Item].Created)) {
				newest[sb.Item] = sb
			}
		}
	}
	sort.Slice(boxes, func(i, j int) bool { return boxes[i].Created.Before(boxes[j].Created) })
	var budget state.Budget
	r, rerr := d.U.LatestReading(ctx)
	var reset5h time.Time
	if rerr == nil {
		reset5h = r.R5
	}
	cfg, err := policy.LoadUsage()
	if err == nil {
		portfolio := ""
		if lab, lerr := policy.Load(); lerr == nil {
			portfolio = lab.Portfolio
		}
		cfg, err = cfg.Resolve("", portfolio, time.Now(), reset5h)
	}
	if err == nil {
		budget.Cap = cfg.Launch.MaxRunning
		budget.Launch5h, budget.Pause5h = cfg.Launch.Max5h, cfg.Pause.Max5h
		if cfg.In != nil {
			budget.Account, budget.Window = cfg.In.Account, cfg.In.Window
			if budget.Window == "" && cfg.In.Held != "" {
				budget.Window = cfg.In.Held + " (held)"
			}
		}
		if err := rerr; err == nil {
			pb, _ := d.U.PersonaBoxes(ctx)
			budget.Known, budget.Stale = r.Known(), r.Stale(cfg)
			budget.ReadAt, budget.Status = r.At, r.Status
			budget.FiveHour, budget.SevenDay = r.H5, r.H7
			budget.FiveReset, budget.SevenReset = r.R5, r.R7
			budget.PaceLine = usage.PaceLine(cfg, r)
			budget.Gate = usage.GateReasons(cfg, r, pb, "")
			budget.Pause = usage.PauseReasons(cfg, r)
			for _, b := range pb {
				if b.Working {
					budget.Working++
				}
			}
		} else {
			budget.Gate = []string{"cannot read usage: " + err.Error()}
		}
	}
	pol, polErr := policy.Load()
	d.Store.Update(func(s *state.Snapshot) {
		s.Boxes = boxes
		s.Budget = budget
		if polErr == nil {
			s.Owner = d.P.Owner
			s.Policy = state.Policy{Portfolio: config.Portfolio(), Mode: pol.ModeString(), Paused: pol.Paused, MaxRounds: pol.MaxRounds()}
		}
		for i := range s.Items {
			it := &s.Items[i]
			it.Box, it.Persona, it.BoxSince = "", "", time.Time{}
			if b, ok := newest[it.Ref]; ok && it.Claimed {
				it.Box, it.Persona, it.BoxSince = b.ID, b.Persona, b.Created
			}
		}
		s.PassAt = time.Now()
		s.Error = ""
		if passErr != nil {
			s.Error = passErr.Error()
		}
	})
	if passErr == nil {
		d.beat()
	}
}

// UsageEvery is how often `watch --usage-watch` runs the usage watch's tick, as
// `claude-usage watch` does by default.
const UsageEvery = 60 * time.Second

// usageWatch runs the usage watch's tick every UsageEvery until ctx ends.
func (d *Dispatcher) usageWatch(ctx context.Context) {
	t := time.NewTicker(UsageEvery)
	defer t.Stop()
	for {
		d.usageTick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// usageTick is one tick of the usage watch: pause boxes over the limits, resume
// paused ones when the gate opens. A failure is logged, and the next tick tries again.
func (d *Dispatcher) usageTick(ctx context.Context) {
	ucfg, err := policy.LoadUsage()
	if err == nil {
		err = d.U.WatchTick(ctx, ucfg, false, func(s string) { d.sayf("%s", s) })
	}
	if err != nil && ctx.Err() == nil {
		d.sayf("usage watch: tick failed: %v", err)
	}
}

// ensureSecrets creates the portfolio's missing App secrets and corrects drifted
// ones, and logs what it did and what a person still has to make.
func (d *Dispatcher) ensureSecrets(ctx context.Context) {
	if d.D == nil {
		return
	}
	for _, f := range d.Secrets(ctx, true) {
		if f.Level != "ok" {
			d.sayf("watch: secrets: %s %s", f.Level, f.Text)
		}
	}
}
