package state

import (
	"strings"
	"time"
)

// Shift is what the daemon has done since it started: the totals the shift view
// shows. The store counts them as events arrive, so they outlive the event cap.
type Shift struct {
	Start    time.Time `json:"start"`
	Merged   int       `json:"merged"`   // PRs merged, by the gate or on the operator's approval
	Launched int       `json:"launched"` // persona boxes launched
	Archived int       `json:"archived"` // boxes archived when their turn ended
	Moves    int       `json:"moves"`    // status moves the dispatcher made, no person needed
	Caught   int       `json:"caught"`   // problems stopped before merge: send-backs, a refused merge gate
	Operator int       `json:"operator"` // times the operator stepped in: an approval merge, an answer, a pause
	Handed   []string  `json:"handed"`   // items that came to wait on the operator, each once
}

// MaxDone is how many closed items a snapshot keeps for the Done column.
const MaxDone = 50

// count adds one event to the totals. It reads the kinds and the line formats the
// dispatcher writes (pkg/dispatch: Say, step.go's move line, the merge gate's and
// human merge's results); the tests there and here hold them to each other.
func (s *Shift) count(e Event) {
	switch e.Kind {
	case "launched":
		s.Launched++
		if strings.Contains(e.Detail, "the operator answered") {
			s.Operator++
		}
	case "moved":
		if labelMove(e.Detail) {
			s.Moves++
			if sendBack(e.Detail) {
				s.Caught++
			}
		}
		if strings.HasPrefix(e.Detail, "merge gate: not merged") {
			s.Caught++
		}
	case KindOperator:
		if e.Ref != "" && !contains(s.Handed, e.Ref) {
			s.Handed = append(s.Handed, e.Ref)
		}
	}
	s.countText(e)
}

// countText counts what the line itself says, whatever its kind: archives, merges,
// the operator's pause or resume.
func (s *Shift) countText(e Event) {
	s.Archived += strings.Count(e.Text, "; archive ")
	if strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(e.Text, e.Ref+":")), "archive ") {
		s.Archived++
	}
	if i := strings.Index(e.Text, "merged PR #"); i >= 0 && !strings.Contains(e.Text[:i], "would ") {
		s.Merged++
		if strings.Contains(e.Text, "'s approval") {
			s.Operator++
		}
	}
	if strings.HasPrefix(e.Text, "watch: policy ") && strings.HasSuffix(e.Text, " from the TUI") {
		s.Operator++
	}
}

// labelMove is whether a move's detail is label changes: "-status/review +status/qa".
func labelMove(detail string) bool {
	f := strings.Fields(detail)
	if len(f) == 0 {
		return false
	}
	for _, c := range f {
		if !strings.HasPrefix(c, "+") && !strings.HasPrefix(c, "-") {
			return false
		}
	}
	return true
}

// sendBack is whether a move takes an item from review or QA back to implement.
func sendBack(detail string) bool {
	f := strings.Fields(detail)
	return contains(f, "+status/implement") && (contains(f, "-status/review") || contains(f, "-status/qa"))
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// retire moves the items keep refuses out of the snapshot. Closed ones go to the
// front of Done, newest first, at most MaxDone of them.
func (sn *Snapshot) retire(keep func(Item) bool) {
	kept := sn.Items[:0]
	var done []Item
	for i := range sn.Items {
		it := &sn.Items[i]
		switch {
		case keep(*it):
			kept = append(kept, *it)
		case it.Kind == "closed" || !it.IssueOpen:
			done = append(done, *it)
		}
	}
	sn.Items = kept
	if len(done) == 0 {
		return
	}
	for i := range sn.Done {
		if !containsRef(done, sn.Done[i].Ref) {
			done = append(done, sn.Done[i])
		}
	}
	if len(done) > MaxDone {
		done = done[:MaxDone]
	}
	sn.Done = done
}

func containsRef(items []Item, ref string) bool {
	for i := range items {
		if items[i].Ref == ref {
			return true
		}
	}
	return false
}

// Retire drops the items keep refuses from the snapshot; closed ones move to Done.
func (s *Store) Retire(keep func(Item) bool) {
	s.Update(func(sn *Snapshot) { sn.retire(keep) })
}
