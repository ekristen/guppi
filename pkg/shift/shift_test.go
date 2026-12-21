package shift_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	. "github.com/ekristen/guppi/pkg/shift"
	"github.com/ekristen/guppi/pkg/state"
	"github.com/ekristen/guppi/pkg/tui"
)

func TestColumn(t *testing.T) {
	for st, want := range map[string]int{
		"status/triage": Triage, "status/idea": Triage, "status/repro": Triage, "status/drafted": Triage,
		"status/backlog": Backlog, "status/implement": Implement, "status/review": Review,
		"status/qa": QA, "status/merge": Merge, "status/done": Done,
	} {
		assert.Equal(t, want, Column(state.Item{Status: st, IssueOpen: true}), st)
	}
	assert.Equal(t, Done, Column(state.Item{Status: "status/merge", Kind: "closed", IssueOpen: true}))
	assert.Equal(t, Done, Column(state.Item{Status: "status/merge"}))
}

func TestBadge(t *testing.T) {
	assert.Equal(t, BadgeOperator, Badge(state.Item{Kind: state.KindOperator}))
	assert.Equal(t, BadgeOperator, Badge(state.Item{Kind: "working", Waiting: "why"}))
	assert.Equal(t, BadgeWorking, Badge(state.Item{Kind: "launched"}))
	assert.Equal(t, BadgeHeld, Badge(state.Item{Kind: "gate"}))
	assert.Equal(t, BadgeStuck, Badge(state.Item{Kind: "stale"}))
	assert.Equal(t, BadgeNone, Badge(state.Item{Kind: "idle"}))
}

func TestBoardDemo(t *testing.T) {
	s := tui.DemoSnapshot(time.Now())
	s.Done = []state.Item{{Ref: "lab/x#1", Kind: "closed"}}
	b := Board(s)
	n := 0
	for _, col := range b {
		n += len(col)
	}
	assert.Equal(t, len(s.Items)+1, n)
	assert.NotEmpty(t, b[Done])
}

func TestHolder(t *testing.T) {
	s := &state.Snapshot{Boxes: []state.Box{
		{Persona: "bob", Item: "x#1"},
		{Persona: "khan", Item: "x#1", Working: true},
	}}
	assert.Equal(t, "khan", Holder(s, &state.Item{Ref: "x#1"}), "Khan's turn: no claim, the box names him")
	assert.Equal(t, "garfield", Holder(s, &state.Item{Ref: "x#1", Persona: "garfield"}))
	assert.Empty(t, Holder(s, &state.Item{Ref: "x#2"}))
}
