package rex

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ekristen/guppi/pkg/state"
)

// App is the app key guppi's records carry.
const App = "guppi"

// Reporter turns snapshots into the record set a terminal should hold, and
// reports only what changed since the last call.
type Reporter struct {
	Now  func() time.Time
	prev map[string]Record
	open map[string]bool   // items seen not closed since the reporter started
	done map[string]Record // items that closed since then: kept until the reporter ends
}

// NewReporter returns an empty reporter.
func NewReporter() *Reporter {
	return &Reporter{Now: time.Now, prev: map[string]Record{}, open: map[string]bool{}, done: map[string]Record{}}
}

// ItemID is an item's record id.
func ItemID(it state.Item) string {
	return "item/" + Segment(fmt.Sprintf("%s-%d", it.Repo, it.Number))
}

func elapsed(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "<1m"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	default:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	}
}

func short(status string) string { return strings.TrimPrefix(status, "status/") }

func itemRecord(it state.Item, now time.Time) (Record, bool) {
	r := Record{ID: ItemID(it), App: App, Title: fmt.Sprintf("#%d %s", it.Number, short(it.Status))}
	switch {
	case it.Waiting != "":
		r.State, r.Kind, r.Msg = Blocked, Permission, it.Waiting
	case it.Kind == "stale":
		r.State, r.Msg = Error, it.Detail
	case it.Box != "" || it.Kind == "working" || it.Kind == "launched":
		r.State = Working
		who := it.Persona
		if who == "" {
			who = "a box"
		}
		r.Msg = who
		if it.Box != "" {
			r.Msg += " in " + it.Box
		}
		if !it.BoxSince.IsZero() {
			r.Msg += " " + elapsed(now.Sub(it.BoxSince))
		}
	default:
		return Record{}, false
	}
	return r, true
}

// Desired is the record set for a snapshot, at most MaxRecords.
func (r *Reporter) Desired(s *state.Snapshot) map[string]Record {
	now := r.Now()
	out := map[string]Record{}
	var items []Record
	waiting, working := 0, 0
	for _, it := range s.Items {
		id := ItemID(it)
		if it.Kind == "closed" || (!it.IssueOpen && it.Status == "status/done") {
			if r.open[id] {
				r.done[id] = Record{ID: id, State: Done, App: App, Title: fmt.Sprintf("#%d %s", it.Number, short(it.Status)),
					Msg: firstNonEmpty(it.Detail, "closed")}
				delete(r.open, id)
			}
			continue
		}
		r.open[id] = true
		delete(r.done, id)
		rec, ok := itemRecord(it, now)
		if !ok {
			continue
		}
		switch rec.State {
		case Blocked:
			waiting++
		case Working:
			working++
		}
		items = append(items, rec)
	}
	for _, d := range r.done {
		items = append(items, d)
	}
	rank := map[string]int{Blocked: 0, Error: 1, Working: 2, Done: 3}
	sort.SliceStable(items, func(i, j int) bool {
		if rank[items[i].State] != rank[items[j].State] {
			return rank[items[i].State] < rank[items[j].State]
		}
		return items[i].ID < items[j].ID
	})
	if len(items) > MaxRecords-1 {
		items = items[:MaxRecords-1]
	}
	for _, it := range items {
		out[it.ID] = it
	}
	boxes := 0
	for _, b := range s.Boxes {
		if b.Working {
			boxes++
		}
	}
	running := max(working, boxes, s.Budget.Working)
	root := Record{App: App, Title: "guppi " + s.Portfolio}
	switch {
	case s.Error != "":
		root.State, root.Msg = Error, s.Error
	case waiting > 0:
		root.State, root.Kind = Blocked, Permission
		root.Msg = plural(waiting, "item waits", "items wait") + " on the operator"
	case running > 0:
		root.State = Working
		root.Msg = plural(running, "box working", "boxes working")
	default:
		root.State, root.Msg = Idle, "nothing running"
	}
	if s.Policy.Paused {
		root.Msg += " (policy paused)"
	}
	out[""] = root
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func firstNonEmpty(a ...string) string {
	for _, s := range a {
		if s != "" {
			return s
		}
	}
	return ""
}

// Report is the sequences that bring the terminal from the last reported set to
// the snapshot's: changed records, and a clear for each record that went away.
func (r *Reporter) Report(s *state.Snapshot) string {
	want := r.Desired(s)
	var b strings.Builder
	var gone []string
	for id := range r.prev {
		if _, ok := want[id]; !ok {
			gone = append(gone, id)
		}
	}
	sort.Strings(gone)
	for _, id := range gone {
		b.WriteString(ClearID(id))
	}
	ids := make([]string, 0, len(want))
	for id := range want {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		rec := want[id]
		if old, ok := r.prev[id]; ok && old == rec {
			continue
		}
		seq, err := rec.Encode()
		if err != nil {
			continue
		}
		b.WriteString(seq)
	}
	r.prev = want
	return b.String()
}

// Reset is the sequence that clears every record, for when the reporter ends.
func (r *Reporter) Reset() string {
	r.prev = map[string]Record{}
	return ClearAll
}
