// Package state is the dispatcher's picture of the pipeline: what each active item
// is doing, which persona boxes run, what waits on the operator, and the budget. The watch
// loop writes it once per pass and as events happen; the control API serves it,
// and the TUI and `guppi state` read it. Everything in it is read from the forge,
// discobox and the policy: it is never a source of truth, only a view.
package state

import (
	"encoding/json"
	"sync"
	"time"
)

// KindOperator is the kind of an item, and of an event, that waits on the
// operator.
const KindOperator = "operator"

// kindOperatorOld is what KindOperator was before it was named for no one: a
// daemon not yet upgraded still serves it, so reading accepts both.
const kindOperatorOld = "erik"

// kind is K as it reads now: the old name of KindOperator becomes it.
func kind(k string) string {
	if k == kindOperatorOld {
		return KindOperator
	}
	return k
}

// Item is one active item.
type Item struct {
	Ref       string `json:"ref"` // lab/aws-nuke#1108
	Repo      string `json:"repo"`
	Number    int    `json:"number"`
	Title     string `json:"title"`
	URL       string `json:"url"`
	Status    string `json:"status"` // status/review, without the claim
	Claimed   bool   `json:"claimed"`
	IssueOpen bool   `json:"issue_open"`
	// The last step's outcome: moved, launched, working, ready, gate, operator,
	// stale, closed, idle.
	Kind   string `json:"kind"`
	Detail string `json:"detail"`
	// The box holding it, if any.
	Box      string    `json:"box,omitempty"`
	Persona  string    `json:"persona,omitempty"`
	BoxSince time.Time `json:"box_since,omitzero"`
	// Send-back rounds so far, of the policy's cap.
	Round     int `json:"round"`
	MaxRounds int `json:"max_rounds"`
	// Why it waits on the operator, if it does.
	Waiting string `json:"waiting,omitempty"`
	// When the item's current status was set.
	StatusSince time.Time `json:"status_since,omitzero"`
	UpdatedAt   time.Time `json:"updated_at"`
	// Its way through the pipeline so far, oldest first.
	History []Step `json:"history,omitempty"`
}

// Step outcomes.
const (
	OutcomeNow    = "now"    // the current status
	OutcomePassed = "passed" // moved on
	OutcomeBack   = "back"   // sent back to an earlier stage
)

// Step is one status an item held: who held it, the box, the verdict that ended
// it, and how it ended.
type Step struct {
	Stage     string    `json:"stage"`
	SetBy     string    `json:"set_by"`
	Start     time.Time `json:"start"`
	End       time.Time `json:"end,omitzero"`
	Persona   string    `json:"persona,omitempty"`
	Box       string    `json:"box,omitempty"`
	Verdict   string    `json:"verdict,omitempty"`
	VerdictBy string    `json:"verdict_by,omitempty"`
	VerdictAt time.Time `json:"verdict_at,omitzero"`
	Outcome   string    `json:"outcome"`
}

// Box is one persona box discobox lists.
type Box struct {
	ID         string    `json:"id"`
	Persona    string    `json:"persona"`
	Stage      string    `json:"stage,omitempty"`
	Event      string    `json:"event,omitempty"`
	Item       string    `json:"item,omitempty"`
	Name       string    `json:"name,omitempty"`
	Created    time.Time `json:"created"`
	State      string    `json:"state"` // the box's display state
	Agent      string    `json:"agent"` // what its agent last reported
	AgentSince time.Time `json:"agent_since,omitzero"`
	Working    bool      `json:"working"`
	Paused     bool      `json:"usage_paused"` // interrupted by the usage watch
}

// Budget is the Claude subscription's state and the launch limits.
type Budget struct {
	Known      bool      `json:"known"`
	Stale      bool      `json:"stale"`
	ReadAt     time.Time `json:"read_at,omitzero"`
	Status     string    `json:"status,omitempty"` // Anthropic's: allowed, rejected...
	FiveHour   *float64  `json:"five_hour,omitempty"`
	FiveReset  time.Time `json:"five_hour_resets,omitzero"`
	SevenDay   *float64  `json:"seven_day,omitempty"`
	SevenReset time.Time `json:"seven_day_resets,omitzero"`
	PaceLine   float64   `json:"pace_line_7d"`
	Launch5h   float64   `json:"launch_max_5h,omitempty"` // no launch at or over this 5h share
	Pause5h    float64   `json:"pause_max_5h,omitempty"`  // working boxes are interrupted at or over it
	Gate       []string  `json:"gate"`                    // why a launch would be refused; empty: open
	Pause      []string  `json:"pause"`                   // why working boxes would be interrupted
	Working    int       `json:"working"`
	Cap        int       `json:"cap"`
	Account    string    `json:"account,omitempty"` // the account the limits are for
	Window     string    `json:"window,omitempty"`  // its time window in force
}

// Policy is the policy's switches.
type Policy struct {
	Portfolio string `json:"portfolio"`
	Mode      string `json:"mode"`
	Paused    bool   `json:"paused"`
	MaxRounds int    `json:"max_rounds"`
}

// Event is one line of the dispatcher's log.
type Event struct {
	At     time.Time `json:"at"`
	Ref    string    `json:"ref,omitempty"` // the item, if it is about one
	Kind   string    `json:"kind,omitempty"`
	Detail string    `json:"detail,omitempty"`
	Text   string    `json:"text"` // the line as the log prints it
}

// UnmarshalJSON reads an item, its kind as it reads now.
func (it *Item) UnmarshalJSON(b []byte) error {
	type plain Item
	if err := json.Unmarshal(b, (*plain)(it)); err != nil {
		return err
	}
	it.Kind = kind(it.Kind)
	return nil
}

// UnmarshalJSON reads an event, its kind as it reads now.
func (e *Event) UnmarshalJSON(b []byte) error {
	type plain Event
	if err := json.Unmarshal(b, (*plain)(e)); err != nil {
		return err
	}
	e.Kind = kind(e.Kind)
	return nil
}

// Snapshot is the whole picture at one moment.
type Snapshot struct {
	Portfolio string    `json:"portfolio"` // the portfolio's name: oss, as --portfolio has it
	Owner     string    `json:"owner"`     // the forge owner its repositories are in; item refs start with it
	Version   string    `json:"version"`
	At        time.Time `json:"at"`
	PassAt    time.Time `json:"pass_at,omitzero"` // when the last full pass ended
	Every     int       `json:"every_seconds"`
	Policy    Policy    `json:"policy"`
	Budget    Budget    `json:"budget"`
	Items     []Item    `json:"items"`
	Boxes     []Box     `json:"boxes"`
	Events    []Event   `json:"events"`
	Done      []Item    `json:"done"`            // items closed this shift, newest first, at most MaxDone
	Shift     Shift     `json:"shift"`           // the totals since the daemon started
	Error     string    `json:"error,omitempty"` // the last pass's failure, if it failed
}

// Waiting are the items that wait on the operator.
func (s *Snapshot) Waiting() []Item {
	var out []Item
	for _, it := range s.Items {
		if it.Waiting != "" {
			out = append(out, it)
		}
	}
	return out
}

// MaxEvents is how many events a snapshot keeps.
const MaxEvents = 500

// Store holds the current snapshot and tells subscribers of each change.
type Store struct {
	mu   sync.Mutex
	snap Snapshot
	subs map[chan Change]struct{}
}

// Change is what a subscriber receives: a new snapshot, or one new event.
type Change struct {
	Snapshot *Snapshot `json:"snapshot,omitempty"`
	Event    *Event    `json:"event,omitempty"`
}

// NewStore returns an empty store.
func NewStore(portfolio, version string) *Store {
	now := time.Now()
	return &Store{snap: Snapshot{Portfolio: portfolio, Version: version, At: now, Shift: Shift{Start: now}},
		subs: map[chan Change]struct{}{}}
}

// Snapshot is a copy of the current snapshot.
func (s *Store) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.copyLocked()
}

func (s *Store) copyLocked() Snapshot {
	c := s.snap
	c.Items = append([]Item(nil), s.snap.Items...)
	c.Boxes = append([]Box(nil), s.snap.Boxes...)
	c.Events = append([]Event(nil), s.snap.Events...)
	c.Done = append([]Item(nil), s.snap.Done...)
	c.Shift.Handed = append([]string(nil), s.snap.Shift.Handed...)
	c.Budget.Gate = append([]string(nil), s.snap.Budget.Gate...)
	c.Budget.Pause = append([]string(nil), s.snap.Budget.Pause...)
	return c
}

// Update changes the snapshot under the lock, then sends it to subscribers.
func (s *Store) Update(fn func(*Snapshot)) {
	s.mu.Lock()
	fn(&s.snap)
	s.snap.At = time.Now()
	c := s.copyLocked()
	subs := s.subsLocked()
	s.mu.Unlock()
	for _, ch := range subs {
		select {
		case ch <- Change{Snapshot: &c}:
		default: // a slow subscriber misses a snapshot, never blocks the loop
		}
	}
}

// SetItem replaces (or adds) one item by ref.
func (s *Store) SetItem(it Item) {
	s.Update(func(sn *Snapshot) {
		for i := range sn.Items {
			if sn.Items[i].Ref == it.Ref {
				sn.Items[i] = it
				return
			}
		}
		sn.Items = append(sn.Items, it)
	})
}

// AddEvent appends an event and sends it to subscribers.
func (s *Store) AddEvent(e Event) {
	s.mu.Lock()
	s.snap.Events = append(s.snap.Events, e)
	s.snap.Shift.count(e)
	if n := len(s.snap.Events); n > MaxEvents {
		s.snap.Events = append([]Event(nil), s.snap.Events[n-MaxEvents:]...)
	}
	subs := s.subsLocked()
	s.mu.Unlock()
	for _, ch := range subs {
		select {
		case ch <- Change{Event: &e}:
		default:
		}
	}
}

func (s *Store) subsLocked() []chan Change {
	out := make([]chan Change, 0, len(s.subs))
	for ch := range s.subs {
		out = append(out, ch)
	}
	return out
}

// Subscribe returns a channel of changes and a function that ends the subscription.
func (s *Store) Subscribe() (<-chan Change, func()) {
	ch := make(chan Change, 64)
	s.mu.Lock()
	s.subs[ch] = struct{}{}
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.mu.Unlock()
	}
}
