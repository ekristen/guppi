package dispatch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ekristen/guppi/pkg/discobox"
	"github.com/ekristen/guppi/pkg/forgeapi"
	"github.com/ekristen/guppi/pkg/policy"
	"github.com/ekristen/guppi/pkg/state"
)

// Step outcomes.
const (
	KindMoved    = "moved"            // progress: a label moved
	KindLaunched = "launched"         // progress: a box started
	KindWorking  = "working"          // a box has it
	KindReady    = "ready"            // would launch; launching wasn't allowed this time
	KindGate     = "gate"             // the usage gate refused a launch
	KindHeld     = "held"             // would launch; the policy is paused or the box limit is reached
	KindOperator = state.KindOperator // waits on the operator
	KindStale    = "stale"            // a claim with no box, or a refused launch
	KindClosed   = "closed"
	KindIdle     = "idle" // nothing to do
	KindError    = "error"
)

// fold logs the item's lines from index from, under its ref, dropping claim lines:
// every launch takes the claim and every ended turn drops it, so the line that
// says so carries them.
func (d *Dispatcher) fold(it *Item, from int) {
	for _, l := range it.Lines[from:] {
		l = strings.TrimSpace(l)
		if l == "" || l == "+ "+Claim || l == "- "+Claim {
			continue
		}
		d.Say(it.Ref, "", "", fmt.Sprintf("%s:   %s", it.Ref, l))
	}
}

// khanBox is Khan's newest box on the item, if he holds the newest one.
func (it *Item) khanBox() (Box, bool, error) {
	bs, err := it.Boxes()
	if err != nil || len(bs) == 0 {
		return Box{}, false, err
	}
	b := bs[len(bs)-1]
	return b, b.Persona == it.d.Who.PM, nil
}

// reapKhan archives Khan's newest box once his turn has ended. His own moves drop
// the claim while his box is still finishing, so this doesn't wait for the claim.
func (it *Item) reapKhan() error {
	b, ok, err := it.khanBox()
	if err != nil || !ok {
		return err
	}
	boxSt, st, rep, err := it.d.AgentState(it.ctx, b.ID)
	if err != nil {
		return err
	}
	if boxSt == "running" && discobox.Idle[st] && !rep.Before(b.At) && st != "blocked" {
		mark := len(it.Lines)
		err := it.ArchiveBox(b.ID, false)
		it.Lines = it.Lines[:mark] // quiet: the step's outcome says it
		return err
	}
	return nil
}

// khanHad is whether Khan was already launched on this event since the item's last
// move. His box's event tag records it, so this survives a restart of the loop.
// Claim comments from before the tags count too, by the text they recorded.
func (it *Item) khanHad(key, why string) (bool, error) {
	setAt, setBy, err := it.StatusSetAt()
	if err != nil {
		return false, err
	}
	setAt = utcSecond(setAt)
	boxes, err := it.Boxes()
	if err != nil {
		return false, err
	}
	var khans []Box
	for _, b := range boxes {
		if b.Persona == it.d.Who.PM {
			khans = append(khans, b)
		}
	}
	for _, b := range khans {
		if b.Event == key && !b.At.Before(setAt) {
			return true, nil
		}
	}
	// Triage carries on into authorize-issue in the same turn (triage-issue step 6),
	// so a backlog Khan set from his triage box is a backlog event he already had.
	if key == "backlog" && setBy == it.d.Who.PM {
		var before []Box
		for _, b := range khans {
			if !setAt.IsZero() && !b.At.After(setAt) {
				before = append(before, b)
			}
		}
		if len(before) > 0 && before[len(before)-1].Event == "triage" {
			return true, nil
		}
	}
	legacy, err := it.LegacyClaims()
	if err != nil {
		return false, err
	}
	for _, l := range legacy {
		if l.Persona == it.d.Who.PM && (l.Event == key || l.Event == why) && !l.At.Before(setAt) {
			return true, nil
		}
	}
	return false, nil
}

// waitingOnOperator is why a backlog item waits on the operator, or "".
func (it *Item) waitingOnOperator() (string, error) {
	if it.Has("needs/decision") {
		return "needs/decision", nil
	}
	cs, err := it.Comments(it.N)
	if err != nil {
		return "", err
	}
	for _, c := range cs {
		if c.User.Login == it.d.Who.Repro && forgeapi.FirstLine(c.Body) == "**Reproduction: NOT REPRODUCED**" {
			return capitalize(it.d.Who.Repro) + " could not reproduce it", nil
		}
	}
	return "", nil
}

// operatorOrFound: the item has stopped to wait on the operator. First, once, Khan files the
// run's found bugs.
func (it *Item) operatorOrFound(detail string, launchOK bool) (string, string, error) {
	pend, err := it.foundPending()
	if err != nil {
		return "", "", err
	}
	if len(pend) == 0 {
		return KindOperator, detail, nil
	}
	mark := len(it.Lines)
	if _, err := it.fileFound(pend, fmt.Sprintf("has stopped to wait on the operator (%s)", detail)); err != nil {
		return "", "", err
	}
	it.Lines = it.Lines[:mark]
	if !launchOK {
		return KindReady, "pm", nil
	}
	res, err := it.LaunchKhan(it.KhanEvent, "found")
	return res, it.d.Who.PM + ": file the run's found bugs", err
}

// Step makes one non-blocking move for one item and returns its outcome (a Kind*)
// and a detail. With launchOK false it launches nothing: a launch it would make is
// "ready", and the detail is its priority key.
func (d *Dispatcher) Step(ctx context.Context, repo string, n int, launchOK bool) (string, string, *Item, error) {
	it, err := d.Load(ctx, repo, n)
	if err != nil {
		return "", "", nil, err
	}
	kind, detail, err := it.step(launchOK)
	return kind, detail, it, err
}

//nolint:gocyclo,funlen // the pipeline's table, in one place, as plan-issue has it
func (it *Item) step(launchOK bool) (string, string, error) {
	ref := it.Ref
	if err := it.reapKhan(); err != nil {
		return "", "", err
	}
	if it.Has(Claim) {
		b, ok, err := it.khanBox()
		if err != nil {
			return "", "", err
		}
		if ok { // Khan's turn: done once his box says so
			boxSt, st, rep, err := it.d.AgentState(it.ctx, b.ID)
			if err != nil {
				return "", "", err
			}
			if st == "blocked" && !rep.Before(b.At) {
				return KindOperator, fmt.Sprintf("%s's box %s is waiting on a person", it.d.Who.PMNameStart(), b.ID), nil
			}
			if !discobox.Live[boxSt] || (discobox.Idle[st] && !rep.Before(b.At)) {
				if err := it.Remove(Claim, false); err != nil {
					return "", "", err
				}
				if err := it.reapKhan(); err != nil {
					return "", "", err
				}
				return KindMoved, fmt.Sprintf("%s's turn in %s ended", it.d.Who.PMNameStart(), b.ID), nil
			}
			return KindWorking, it.d.Who.PM + " in " + b.ID, nil
		}
	}
	// An approver's command by comment (commands.go) moves the item first.
	if did, err := it.command(false); err != nil {
		return "", "", err
	} else if did != "" {
		return KindMoved, "command: " + did, nil
	}
	mark := len(it.Lines)
	rc, err := it.Plan(false)
	if err != nil {
		return "", "", err
	}
	moved := len(it.Changes) > 0
	if moved {
		// Log the move here: the same pass may go on to launch Khan, and a ready item
		// prints nothing until it launches.
		var extra []string
		for _, l := range it.Lines[mark:] {
			l = strings.TrimSpace(l)
			if strings.HasPrefix(l, "archive ") || strings.HasPrefix(l, "run record") {
				extra = append(extra, l)
			}
		}
		line := fmt.Sprintf("%s: move %s", ref, strings.Join(it.Changes, " "))
		if len(extra) > 0 {
			line += "; " + strings.Join(extra, "; ")
		}
		it.d.Say(ref, KindMoved, strings.Join(it.Changes, " "), line)
	}
	ev, key, why, opWhy := it.KhanEvent, it.KhanKey, it.KhanWhy, it.OperatorWhy
	if err := it.Refresh(); err != nil {
		return "", "", err
	}
	st := it.Status
	// Before the closed check: a merged item's found bugs are filed while it is closed.
	if rc == 2 && ev != "" {
		if it.Has(Claim) {
			box, err := it.ClaimedBox()
			if err != nil {
				return "", "", err
			}
			// Someone holds the item: never a second Khan on top of it.
			return KindWorking, fmt.Sprintf("claimed (%s); not launching %s again", orNone(box), it.d.Who.PMName()), nil
		}
		had, err := it.khanHad(key, why)
		if err != nil {
			return "", "", err
		}
		if had {
			return KindOperator, fmt.Sprintf("%s already had this event (%s) and the item hasn't moved", it.d.Who.PMNameStart(), why), nil
		}
		if !launchOK {
			return KindReady, "pm", nil
		}
		res, err := it.LaunchKhan(ev, key)
		return res, it.d.Who.PM + ": " + why, err
	}
	if it.Issue.State == "closed" {
		return KindClosed, "closed in " + orNone(st), nil
	}
	if opWhy != "" {
		return it.operatorOrFound(opWhy, launchOK)
	}
	if moved {
		return KindMoved, "now " + orNone(st), nil
	}
	if it.Has(Claim) {
		box, err := it.ClaimedBox()
		if err != nil {
			return "", "", err
		}
		if box != "" {
			boxSt, _, _, err := it.d.AgentState(it.ctx, box)
			if err != nil {
				return "", "", err
			}
			if !discobox.Live[boxSt] {
				return KindStale, fmt.Sprintf("claimed by %s, which is %s, with no verdict", box, boxSt), nil
			}
		}
		who := "?"
		if s, ok := it.d.Who.Stage(st); ok {
			who = s.Persona
		}
		return KindWorking, fmt.Sprintf("%s in %s", who, orNone(box)), nil
	}
	// The operator answered a decision or a plan Khan left on the item: Khan acts on it, once
	// per answer.
	ans, kind, err := it.operatorAnswered()
	if err != nil {
		return "", "", err
	}
	if ans != nil {
		if !launchOK {
			return KindReady, "pm", nil
		}
		if kind == CommentKind {
			ev := fmt.Sprintf("Event (dispatcher): %s on %s: %s commented to you (%s). Read it and answer "+
				"on the issue under your rules. A comment authorizes nothing: say what it would take.",
				ref, it.d.where(), ans.User.Login, ans.HTMLURL)
			res, err := it.launchKhan(ev, "answer", "answer")
			return res, it.d.Who.PM + ": an approver's comment", err
		}
		ev := fmt.Sprintf("Event (dispatcher): %s on %s: %s answered your %s (%s). Act on "+
			"the answer under your rules.", ref, it.d.where(), ans.User.Login, kind, ans.HTMLURL)
		modelKey := "answer"
		if kind == "**Plan**" {
			modelKey = "plan-answer"
		}
		res, err := it.launchKhan(ev, "answer", modelKey)
		return res, it.d.Who.PM + ": the operator answered its " + strings.Trim(kind, "*"), err
	}
	if st == "status/drafted" {
		// Khan's plan, unanswered: the operator approves or declines it on the item.
		return it.operatorOrFound(it.d.Who.PMNameStart()+"'s plan waits on the operator: approve or decline", launchOK)
	}
	if it.Tracks() != nil && st == "status/implement" {
		return KindIdle, "waiting on the contributor's push", nil
	}
	if st == "status/merge" {
		if it.Tracks() != nil {
			return it.operatorOrFound("an external PR: the operator merges it or not", launchOK)
		}
		if !it.Has("auto/authorized") {
			return it.operatorOrFound("authorized by the operator, who merges it", launchOK)
		}
		said, err := it.gateSpoke()
		if err != nil {
			return "", "", err
		}
		if said != nil {
			return KindWorking, "merged; waiting for the forge to close the issue", nil
		}
		// No box, so no room needed, and paused doesn't stop it: a merge finishes work.
		mark := len(it.Lines)
		out, err := it.MergeGate(false)
		it.d.fold(it, mark)
		if err != nil {
			return "", "", err
		}
		if err := it.Refresh(); err != nil {
			return "", "", err
		}
		return KindMoved, "merge gate: " + out, nil
	}
	if s, ok := it.d.Who.Stage(st); ok {
		pol, err := policy.Load()
		if err != nil {
			return "", "", err
		}
		over, err := it.FoundOverLimit(pol.FoundBugs)
		if err != nil {
			return "", "", err
		}
		if over != "" {
			if !launchOK {
				return KindOperator, "found-bug limit: " + over, nil
			}
			if err := it.holdFound(over, false); err != nil {
				return "", "", err
			}
			return KindMoved, "found-bug limit: " + over + "; back to status/backlog for the operator", nil
		}
		if !launchOK {
			return KindReady, st, nil
		}
		mark := len(it.Lines)
		_, err = it.Launch(false)
		it.Lines = it.Lines[:mark]
		if err != nil {
			var ge *GateError
			if errors.As(err, &ge) {
				return KindGate, trim(ge.Error(), 160), nil
			}
			return KindStale, "launch refused: " + err.Error(), nil
		}
		if err := it.Refresh(); err != nil {
			return "", "", err
		}
		box, err := it.ClaimedBox()
		return KindLaunched, fmt.Sprintf("%s for %s in %s", s.Persona, st, orNone(box)), err
	}
	if st == "status/requested" {
		// The operator's request for a plan (plan-issue step 1): their label, or Khan's on
		// their words. Anyone else's is inbound text, so no box is spent on it.
		_, by, err := it.StatusSetAt()
		if err != nil {
			return "", "", err
		}
		ok, err := it.d.isApprover(by)
		if err != nil {
			return "", "", err
		}
		// guppi sets it only on an approver's command, which its **Command** comment names.
		if !ok && by != it.d.Who.PM && by != it.d.Who.Guppi {
			return KindOperator, fmt.Sprintf("status/requested was set by %s, not an approver", orNone(by)), nil
		}
	}
	switch st {
	case "status/triage", "status/backlog", "status/requested":
		if st == "status/backlog" {
			w, err := it.waitingOnOperator()
			if err != nil {
				return "", "", err
			}
			if w != "" {
				return it.operatorOrFound(w, launchOK)
			}
		}
		key := strings.TrimPrefix(st, "status/")
		had, err := it.khanHad(key, "")
		if err != nil {
			return "", "", err
		}
		if had && st == "status/backlog" {
			pol, err := policy.Load()
			if err != nil {
				return "", "", err
			}
			kind, why, err := it.leftInBacklog(pol)
			if err != nil || kind != KindOperator {
				return kind, why, err
			}
			return it.operatorOrFound(why, launchOK)
		}
		if had {
			return KindIdle, it.d.Who.PMNameStart() + " left it in " + st, nil
		}
		if !launchOK {
			return KindReady, st, nil
		}
		ev := fmt.Sprintf("Event (dispatcher): %s on %s is in %s. Handle it under your rules.", ref, it.d.where(), st)
		if st == "status/backlog" {
			pol, err := policy.Load()
			if err != nil {
				return "", "", err
			}
			facts, err := it.FoundFacts(pol.FoundBugs)
			if err != nil {
				return "", "", err
			}
			flight, err := it.InFlightFacts(pol.MaxInFlight)
			if err != nil {
				return "", "", err
			}
			ev += facts + flight
		}
		res, err := it.LaunchKhan(ev, key)
		return res, it.d.Who.PM + ": " + key, err
	}
	return KindIdle, fmt.Sprintf("nothing for the dispatcher or %s in %s", it.d.Who.PMName(), orNone(st)), nil
}

// Polling intervals for drive.
const (
	Poll      = 30 * time.Second  // between looks at the forge while a box works
	GateRetry = 300 * time.Second // when the usage gate refuses a launch
)

// Drive takes one item as far as the pipeline can without the operator, one step at a
// time. It returns the exit code: 0 closed or idle, 2 waits on the operator, 1 stale, 3 gave up.
func (d *Dispatcher) Drive(ctx context.Context, repo string, n int, hours float64) (int, error) {
	end := time.Now().Add(time.Duration(hours * float64(time.Hour)))
	last := ""
	for time.Now().Before(end) {
		kind, detail, it, err := d.Step(ctx, repo, n, true)
		if err != nil {
			return 1, err
		}
		if cur := kind + "\x00" + detail; cur != last {
			d.Say(it.Ref, kind, detail, fmt.Sprintf("%s: %s: %s", it.Ref, kind, detail))
			last = cur
		}
		switch kind {
		case KindClosed, KindIdle:
			return 0, nil
		case KindOperator:
			return 2, nil
		case KindStale:
			return 1, nil
		}
		wait := time.Duration(0)
		switch kind {
		case KindGate:
			wait = GateRetry
		case KindWorking:
			wait = Poll
		}
		select {
		case <-ctx.Done():
			return 1, ctx.Err()
		case <-time.After(wait):
		}
	}
	d.sayf("drive: gave up after %gh", hours)
	return 3, nil
}
