package state

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// The lines as pkg/dispatch writes them: Say's "ref: kind: detail", the move line
// with its archive and run record extras, the merge gate's and human merge's results.
func TestShiftCount(t *testing.T) {
	ref := "lab/aws-nuke#412"
	ev := func(kind, detail, text string) Event { return Event{Ref: ref, Kind: kind, Detail: detail, Text: text} }
	events := []Event{
		ev("launched", "bob in sbx_1", ref+": launched: bob in sbx_1"),
		ev("moved", "-status/implement +status/review", ref+": move -status/implement +status/review; archive sbx_1"),
		ev("moved", "-status/review +status/implement", ref+": move -status/review +status/implement; archive sbx_2"),
		ev("moved", "-status/qa +status/merge", ref+": move -status/qa +status/merge; archive sbx_3; run record lab/ops#9"),
		ev("moved", "merge gate: merged PR #7 at 5e7f310abcde by squash", ref+": moved: merge gate: merged PR #7 at 5e7f310abcde by squash"),
		ev("moved", "merge gate: not merged: check 14 failed", ref+": moved: merge gate: not merged: check 14 failed"),
		ev("", "", ref+":   archive sbx_4"),
		ev("operator", "needs/decision", ref+": operator: needs/decision"),
		ev("operator", "needs/decision again", ref+": operator: needs/decision again"),
		ev("launched", "khan: the operator answered his Plan", ref+": launched: khan: the operator answered his Plan"),
		ev("", "", ref+":   merged PR #9 at 0123456789ab on alice's approval"),
		ev("", "", ref+":   would merge PR #9 at 0123456789ab on alice's approval"),
		{Text: "watch: policy paused from the TUI"},
	}
	var s Shift
	for _, e := range events {
		s.count(e)
	}
	assert.Equal(t, Shift{Merged: 2, Launched: 2, Archived: 4, Moves: 3, Caught: 2, Operator: 3,
		Handed: []string{ref}}, s)
}

func TestRetire(t *testing.T) {
	sn := Snapshot{
		Items: []Item{
			{Ref: "a#1", IssueOpen: true},
			{Ref: "a#2", Kind: "closed"},
			{Ref: "a#3", IssueOpen: true}, // left the listing open: dropped, not done
		},
		Done: []Item{{Ref: "a#0"}, {Ref: "a#2", Title: "old"}},
	}
	sn.retire(func(it Item) bool { return it.Ref == "a#1" })
	assert.Equal(t, []Item{{Ref: "a#1", IssueOpen: true}}, sn.Items)
	assert.Equal(t, []Item{{Ref: "a#2", Kind: "closed"}, {Ref: "a#0"}}, sn.Done)
}

func TestStoreCountsEvents(t *testing.T) {
	st := NewStore("lab", "dev")
	assert.WithinDuration(t, time.Now(), st.Snapshot().Shift.Start, time.Minute)
	st.AddEvent(Event{Kind: "launched", Text: "x: launched: bob"})
	assert.Equal(t, 1, st.Snapshot().Shift.Launched)
}
