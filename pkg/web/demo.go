package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/ekristen/guppi/pkg/api"
	"github.com/ekristen/guppi/pkg/state"
)

// The demo: a made-up shift of guppi watch on portfolio oss, 09:00 to 14:00, played
// on a real store through the real API handler, so the page reads it exactly as it
// reads the daemon. The issues and timings are invented; the line formats, labels,
// verdicts and limits are the dispatcher's.

// demoStep is one moment of the demo, at minutes past 09:00.
type demoStep struct {
	at int
	do func(*demo)
}

type demo struct {
	store *state.Store
	start time.Time // the demo's 09:00
	now   time.Time // the demo's clock
	boxN  int
	h5    float64
}

const demoOwner = "oss"

func ref(repo string, n int) string { return fmt.Sprintf("%s/%s#%d", demoOwner, repo, n) }

func (d *demo) say(r, kind, detail, text string) {
	d.store.AddEvent(state.Event{At: d.now, Ref: r, Kind: kind, Detail: detail, Text: text})
}

func (d *demo) item(r string, fn func(*state.Item)) {
	d.store.Update(func(s *state.Snapshot) {
		for i := range s.Items {
			if s.Items[i].Ref == r {
				fn(&s.Items[i])
				s.Items[i].UpdatedAt = d.now
				return
			}
		}
	})
}

// add puts a new item in triage.
func (d *demo) add(repo string, n int, title string) {
	r := ref(repo, n)
	d.store.SetItem(state.Item{Ref: r, Repo: repo, Number: n, Title: title, Status: "status/triage",
		IssueOpen: true, Kind: "ready", MaxRounds: 3, StatusSince: d.now, UpdatedAt: d.now,
		URL: "https://forge.example/" + demoOwner + "/" + repo + "/issues/" + fmt.Sprint(n)})
	d.say(r, "", "", fmt.Sprintf("intake (oss): %s by a-contributor: %s", r, title))
}

// launch starts a persona box on an item.
func (d *demo) launch(r, who, stage string) {
	d.boxN++
	id := fmt.Sprintf("%s-%d", who, d.boxN)
	d.h5 += 0.03
	d.store.Update(func(s *state.Snapshot) {
		s.Boxes = append(s.Boxes, state.Box{ID: id, Persona: who, Stage: stage, Item: r, Created: d.now,
			State: "running", Agent: "working", Working: true})
		s.Budget.Working = working(s.Boxes)
		s.Budget.FiveHour = ptr(d.h5)
	})
	d.item(r, func(it *state.Item) {
		it.Kind, it.Detail, it.Claimed, it.Box, it.Persona, it.BoxSince = "working", who+" in "+id, true, id, who, d.now
	})
	d.say(r, "launched", who+" in "+id, fmt.Sprintf("%s: launched: %s in %s (stage=%s config=4f2a91c)", r, who, id, stage))
}

// move takes an item from one status to another and archives its box.
func (d *demo) move(r, from, to, verdict string) {
	box := ""
	d.item(r, func(it *state.Item) {
		box = it.Box
		it.Status, it.StatusSince, it.Kind, it.Detail = "status/"+to, d.now, "ready", ""
		it.Claimed, it.Box, it.Persona = false, "", ""
	})
	d.store.Update(func(s *state.Snapshot) {
		kept := s.Boxes[:0]
		for i := range s.Boxes {
			if s.Boxes[i].ID != box {
				kept = append(kept, s.Boxes[i])
			}
		}
		s.Boxes = kept
		s.Budget.Working = working(s.Boxes)
	})
	if verdict != "" {
		d.say(r, "", "", fmt.Sprintf("%s:   %s", r, verdict))
	}
	detail := fmt.Sprintf("-status/%s +status/%s", from, to)
	line := fmt.Sprintf("%s: move %s", r, detail)
	if box != "" {
		line += "; archive " + box
	}
	d.say(r, "moved", detail, line)
}

func (d *demo) wait(r, why string) {
	d.item(r, func(it *state.Item) { it.Kind, it.Waiting, it.Detail = state.KindOperator, why, why })
	d.say(r, state.KindOperator, why, fmt.Sprintf("%s: operator: %s", r, why))
}

func (d *demo) hold(r, why string) {
	d.item(r, func(it *state.Item) { it.Kind, it.Detail = "gate", why })
	d.say(r, "gate", why, fmt.Sprintf("%s: gate: not launching: %s", r, why))
}

func (d *demo) merge(r string, pr int) {
	d.say(r, "", "", r+":   merge gate: 14 of 14 checks hold")
	repo := strings.Split(strings.TrimPrefix(r, demoOwner+"/"), "#")[0]
	d.say(r, "", "", fmt.Sprintf("%s:   token minted for %s: contents write, one merge", r, repo))
	detail := fmt.Sprintf("merge gate: merged PR #%d at 5e7f310a91c2 by squash", pr)
	d.say(r, "moved", detail, fmt.Sprintf("%s: moved: %s; token revoked", r, detail))
	d.say(r, "", "", fmt.Sprintf("%s:   run record %s/ops-oss#%d", r, demoOwner, 200+pr))
	d.close(r)
}

func (d *demo) close(r string) {
	d.item(r, func(it *state.Item) {
		it.Status, it.Kind, it.IssueOpen, it.Detail, it.Waiting = "status/done", "closed", false, "merged", ""
	})
	d.store.Retire(func(it state.Item) bool { return it.IssueOpen })
}

func working(bs []state.Box) int {
	n := 0
	for i := range bs {
		if bs[i].Working {
			n++
		}
	}
	return n
}

func (d *demo) budget(h5 float64) {
	d.h5 = h5
	d.store.Update(func(s *state.Snapshot) {
		s.Budget.FiveHour = ptr(d.h5)
		s.Budget.Gate = nil
		if h5 >= s.Budget.Launch5h {
			s.Budget.Gate = []string{fmt.Sprintf("5h window at %.0f%% (launch limit %.0f%%)", h5*100, s.Budget.Launch5h*100)}
		}
	})
}

var (
	nuke412 = ref("aws-nuke", 412)
	az88    = ref("azure-nuke", 88)
	nuke415 = ref("aws-nuke", 415)
	dist61  = ref("distillery", 61)
	gcp20   = ref("gcp-nuke", 20)
)

// demoScript is the shift. Minutes past 09:00.
var demoScript = []demoStep{
	{0, func(d *demo) {
		d.say("", "", "", "watch: portfolio oss, every 60s, at most 3 working boxes")
		d.add("aws-nuke", 412, "S3 filter skips versioned objects")
		d.add("azure-nuke", 88, "Panic on an empty resource group")
		d.add("aws-nuke", 415, "Support Bedrock agents")
		d.add("distillery", 61, "Checksum mismatch on arm64")
		d.add("gcp-nuke", 20, "Region list out of date")
	}},
	{1, func(d *demo) {
		d.launch(nuke412, "khan", "pm")
		d.launch(az88, "khan", "pm")
		d.launch(nuke415, "khan", "pm")
	}},
	{2, func(d *demo) { d.hold(dist61, "3 of 3 boxes working"); d.hold(gcp20, "3 of 3 boxes working") }},
	{9, func(d *demo) { d.move(nuke412, "triage", "backlog", "**Triage**: bug; Authorized (policy oss)") }},
	{9, func(d *demo) { d.launch(dist61, "khan", "pm") }},
	{12, func(d *demo) { d.move(az88, "triage", "backlog", "**Triage**: bug; Authorized (policy oss)") }},
	{12, func(d *demo) { d.launch(gcp20, "khan", "pm") }},
	{15, func(d *demo) {
		d.move(nuke415, "triage", "backlog", "**Triage**: feature request; needs/decision")
		d.wait(nuke415, "needs/decision: a feature; the operator decides")
	}},
	{15, func(d *demo) { d.launch(nuke412, "bob", "implement") }},
	{21, func(d *demo) { d.move(dist61, "triage", "repro", "**Triage**: a stranger's bug; reproduce it first") }},
	{21, func(d *demo) { d.launch(dist61, "mulder", "repro") }},
	{24, func(d *demo) { d.move(gcp20, "triage", "backlog", "**Triage**: bug; Authorized (policy oss)") }},
	{24, func(d *demo) { d.launch(az88, "bob", "implement") }},
	{24, func(d *demo) { d.hold(gcp20, "3 of 3 boxes working") }},
	{52, func(d *demo) {
		d.move(dist61, "repro", "backlog", "**Reproduction: CONFIRMED** on arm64; Authorized (policy oss)")
	}},
	{52, func(d *demo) { d.launch(dist61, "bob", "implement"); d.hold(gcp20, "3 of 3 boxes working") }},
	{71, func(d *demo) { d.move(nuke412, "implement", "review", "Completion report: PR #413") }},
	{71, func(d *demo) { d.launch(nuke412, "garfield", "review") }},
	{86, func(d *demo) {
		d.move(nuke412, "review", "implement", "**Review: BLOCKING (1)**: versioned delete markers are skipped")
		d.item(nuke412, func(it *state.Item) { it.Round = 1 })
		d.say(nuke412, "", "", nuke412+":   send-back 1 of 3, on the same branch")
	}},
	{86, func(d *demo) { d.launch(nuke412, "bob", "implement") }},
	{98, func(d *demo) { d.move(az88, "implement", "review", "Completion report: PR #89") }},
	{98, func(d *demo) { d.launch(az88, "garfield", "review") }},
	{112, func(d *demo) { d.move(nuke412, "implement", "review", "Completion report: PR #413, round 2") }},
	{112, func(d *demo) { d.launch(nuke412, "garfield", "review") }},
	{118, func(d *demo) { d.move(az88, "review", "qa", "**Review: CLEAR** at 9c1d0e2") }},
	{118, func(d *demo) { d.launch(az88, "mulder", "qa") }},
	{140, func(d *demo) {
		// One pass: the box that finished frees a slot, and finishing work takes it first.
		d.move(nuke412, "review", "qa", "**Review: CLEAR** at 77ab1c0")
		d.launch(nuke412, "mulder", "qa")
	}},
	{144, func(d *demo) {
		d.move(az88, "qa", "merge", "**Verification: VERIFIED** at 9c1d0e2")
		d.budget(0.61)
		d.hold(gcp20, "5h window at 61% (launch limit 60%)")
	}},
	{145, func(d *demo) { d.merge(az88, 89) }},
	{168, func(d *demo) {
		d.move(dist61, "implement", "review", "Completion report: PR #62")
		d.hold(dist61, "5h window at 61% (launch limit 60%)")
	}},
	{170, func(d *demo) { d.move(nuke412, "qa", "merge", "**Verification: VERIFIED** at 77ab1c0") }},
	{171, func(d *demo) { d.merge(nuke412, 413) }},
	{180, func(d *demo) { d.budget(0.22); d.say("", "", "", "usage: the 5h window reset; launches open") }},
	{180, func(d *demo) { d.launch(dist61, "garfield", "review"); d.launch(gcp20, "bob", "implement") }},
	{195, func(d *demo) { d.move(dist61, "review", "qa", "**Review: CLEAR** at 1e0f2a3") }},
	{195, func(d *demo) { d.launch(dist61, "mulder", "qa") }},
	{205, func(d *demo) { d.move(gcp20, "implement", "review", "Completion report: PR #21") }},
	{205, func(d *demo) { d.launch(gcp20, "garfield", "review") }},
	{215, func(d *demo) {
		d.move(dist61, "qa", "merge", "**Verification: VERIFIED** at 1e0f2a3")
		d.say(dist61, "", "", dist61+":   merge gate: check 14: the PR changes .github/workflows/release.yml")
		d.say(dist61, "moved", "merge gate: not merged: check 14 (protected path)",
			dist61+": moved: merge gate: not merged: check 14 (protected path)")
		d.say(dist61, "", "", dist61+":   requesting a review from the operator on PR #62")
		d.wait(dist61, "the merge gate refused; the operator merges it or sends it back")
	}},
	{220, func(d *demo) { d.move(gcp20, "review", "qa", "**Review: CLEAR** at 5e7f310") }},
	{220, func(d *demo) { d.launch(gcp20, "mulder", "qa") }},
	{232, func(d *demo) {
		d.say(dist61, "", "", dist61+":   merged PR #62 at 3b9e1f0c4d21 on the operator's approval")
		d.close(dist61)
	}},
	{240, func(d *demo) { d.move(gcp20, "qa", "merge", "**Verification: VERIFIED** at 5e7f310") }},
	{241, func(d *demo) { d.merge(gcp20, 21) }},
	{250, func(d *demo) { d.say("", "", "", "watch: every listed item is closed or waits on the operator") }},
	{300, func(d *demo) { d.say("", "", "", "digest 14:00 posted to oss/ops-oss: Digest 2026-W51") }},
}

// demoCtl refuses pause and resume: the demo has no policy.
type demoCtl struct{}

func (demoCtl) SetPaused(bool) error { return errors.New("this is the demo; nothing to pause") }

// Demo plays the demo shift on a fresh store, a demo minute every tick, and starts
// over after a pause at the end. It returns the API handler serving the store.
func Demo(ctx context.Context, tick time.Duration) http.Handler {
	store := state.NewStore(demoOwner, "demo")
	h := api.Handler(store, demoCtl{})
	go func() {
		for ctx.Err() == nil {
			playDemo(ctx, store, tick)
			select {
			case <-ctx.Done():
			case <-time.After(20 * tick):
			}
		}
	}()
	return h
}

func playDemo(ctx context.Context, store *state.Store, tick time.Duration) {
	d := newDemo(store)
	last := 0
	for _, s := range demoScript {
		if s.at > last {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Duration(s.at-last) * tick):
			}
			last = s.at
		}
		d.now = d.start.Add(time.Duration(s.at) * time.Minute)
		s.do(d)
		store.Update(func(sn *state.Snapshot) { sn.PassAt = time.Now() })
	}
}

// newDemo resets store to the shift's start.
func newDemo(store *state.Store) *demo {
	y, m, dd := time.Now().Date()
	start := time.Date(y, m, dd, 9, 0, 0, 0, time.Local)
	d := &demo{store: store, start: start, now: start, h5: 0.08}
	store.Update(func(s *state.Snapshot) {
		*s = state.Snapshot{Portfolio: demoOwner, Owner: demoOwner, Version: "demo", Every: 60, Shift: state.Shift{Start: start},
			Policy: state.Policy{Portfolio: demoOwner, Mode: "on", MaxRounds: 3},
			Budget: state.Budget{Known: true, FiveHour: ptr(d.h5), SevenDay: ptr(0.18), PaceLine: 0.3,
				Launch5h: 0.6, Pause5h: 0.85, Cap: 3, Window: "weekday"}}
	})
	return d
}

func ptr(v float64) *float64 { return &v }

// RunDemo plays the whole script at once on store, for tests. after, if set, is
// called after each demo minute: steps at the same minute are one pass.
func RunDemo(store *state.Store, after func(at int)) {
	d := newDemo(store)
	for i, s := range demoScript {
		d.now = d.start.Add(time.Duration(s.at) * time.Minute)
		s.do(d)
		if after != nil && (i+1 == len(demoScript) || demoScript[i+1].at != s.at) {
			after(s.at)
		}
	}
}
