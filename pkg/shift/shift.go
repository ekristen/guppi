// Package shift is the shift view's board: the seven columns an item can stand in
// and the badge on its card, from the daemon's snapshot. The TUI's Shift panel uses
// it; the web UI (pkg/web) keeps the same mapping in its script.
package shift

import (
	"strings"

	"github.com/ekristen/guppi/pkg/state"
)

// The board's columns, left to right.
const (
	Triage = iota
	Backlog
	Implement
	Review
	QA
	Merge
	Done
	NColumns
)

// Names are the columns' headings.
var Names = [NColumns]string{"Triage", "Backlog", "Implement", "Review", "QA", "Merge", "Done"}

// Column is the column an item's status puts it in. The stages before the backlog
// (idea, requested, research, drafted, repro) are triage's.
func Column(it state.Item) int {
	if it.Kind == "closed" || !it.IssueOpen && it.Status != "" {
		return Done
	}
	switch strings.TrimPrefix(it.Status, "status/") {
	case "backlog":
		return Backlog
	case "implement":
		return Implement
	case "review":
		return Review
	case "qa":
		return QA
	case "merge":
		return Merge
	case "done":
		return Done
	}
	return Triage
}

// Badges.
const (
	BadgeNone     = ""
	BadgeWorking  = "working"  // a box holds it
	BadgeHeld     = "held"     // ready, but the budget or the box cap holds it
	BadgeOperator = "operator" // waits on the operator
	BadgeStuck    = "stuck"    // stale or failed
)

// Badge is the badge on an item's card.
func Badge(it state.Item) string {
	switch {
	case it.Waiting != "" || it.Kind == state.KindOperator:
		return BadgeOperator
	case it.Kind == "stale" || it.Kind == "error":
		return BadgeStuck
	case it.Kind == "working" || it.Kind == "launched" || (it.Box != "" && it.Claimed):
		return BadgeWorking
	case it.Kind == "ready" || it.Kind == "gate" || it.Kind == "held":
		return BadgeHeld
	}
	return BadgeNone
}

// Holder is who works on the item: its persona, else the persona of a working box
// tagged with it (Khan's turns hold no claim, so the item names no box).
func Holder(s *state.Snapshot, it *state.Item) string {
	if it.Persona != "" {
		return it.Persona
	}
	for i := range s.Boxes {
		if b := &s.Boxes[i]; b.Item == it.Ref && b.Working {
			return b.Persona
		}
	}
	return ""
}

// Board is the snapshot's items by column: the active ones, then Done from the
// snapshot's closed items, newest first.
func Board(s *state.Snapshot) [NColumns][]state.Item {
	var b [NColumns][]state.Item
	for _, it := range s.Items {
		c := Column(it)
		b[c] = append(b[c], it)
	}
	for _, it := range s.Done {
		if !hasRef(b[Done], it.Ref) {
			b[Done] = append(b[Done], it)
		}
	}
	return b
}

func hasRef(items []state.Item, ref string) bool {
	for _, it := range items {
		if it.Ref == ref {
			return true
		}
	}
	return false
}
