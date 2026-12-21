// Package notify tells the operator what the pipeline can't say on the forge: an
// item waits on them, a box went stale, the usage gate paused work, passes are
// failing, the loop stopped. Events are derived from the daemon's snapshot, never
// from log text, and each channel keeps what it last sent, so a restart repeats
// nothing and a dropped snapshot is harmless: the next one carries the same
// difference.
//
// A channel is a Notifier: Matrix is built; Slack and Discord are recognized and
// refused until they are.
package notify

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ekristen/guppi/pkg/state"
)

// Level is how loudly an event is sent: an alert makes a phone buzz, a notice
// doesn't.
type Level int

const (
	Notice Level = iota
	Alert
)

// Event kinds.
const (
	KindWaiting    = "waiting"     // an item waits on the operator, or its reason changed
	KindNotWaiting = "not-waiting" // it no longer does
	KindStale      = "stale"       // an item's box is gone with no verdict
	KindPause      = "usage-pause" // the usage watch is interrupting boxes, or its reason changed
	KindResume     = "usage-ok"    // it stopped
	KindPaused     = "policy-paused"
	KindUnpaused   = "policy-resumed"
	KindFailing    = "pass-failing" // a pass failed, with a new error
	KindRecovered  = "pass-ok"      // passes succeed again
	KindStopped    = "stopped"      // the watch loop is exiting
	KindMessage    = "message"      // a line sent by hand (guppi notify send, test)
)

// Event is one thing to tell the operator. It never carries an issue's or PR's
// body: the item, its title, the status, the reason and the link.
type Event struct {
	Kind      string
	Level     Level
	Portfolio string
	Ref       string // the item, when it is about one
	Title     string // the item's title (left out at detail: minimal)
	Status    string
	Text      string // the reason, one line
	URL       string
}

// Sent is what one channel last sent: the state an event's difference is taken
// against. It is saved after every send.
type Sent struct {
	Items  map[string]SentItem `json:"items"`
	Pause  string              `json:"pause,omitempty"` // the usage pause's reasons, joined
	Paused bool                `json:"paused,omitempty"`
	Error  string              `json:"error,omitempty"`
}

// SentItem is what was last sent about one item.
type SentItem struct {
	Waiting string    `json:"waiting,omitempty"`
	Stale   bool      `json:"stale,omitempty"`
	Thread  string    `json:"thread,omitempty"` // the channel's thread for the item, where it has threads
	At      time.Time `json:"at,omitzero"`      // the last message about it
}

// ThreadTTL is how long an item's thread is kept after its last message: an item
// that comes back within it continues its thread; after it, a new one starts.
const ThreadTTL = 7 * 24 * time.Hour

// now is the clock Apply and Settle read; tests set it.
var now = time.Now

// Diff is every event SNAP holds that SENT hasn't been told: pure, and the same
// for every channel given the same sent state.
//
// Until the watch's first full pass, the snapshot holds only the items the pass has
// reached so far: everything else would look gone. Diff says nothing about such a
// snapshot.
func Diff(sent Sent, snap state.Snapshot) []Event {
	if snap.PassAt.IsZero() {
		return nil
	}
	var out []Event
	ev := func(kind string, level Level, it *state.Item, text string) {
		e := Event{Kind: kind, Level: level, Portfolio: snap.Portfolio, Text: text}
		if it != nil {
			e.Ref, e.Title, e.Status, e.URL = it.Ref, it.Title, it.Status, it.URL
		}
		out = append(out, e)
	}
	active := map[string]bool{}
	for i := range snap.Items {
		it := &snap.Items[i]
		active[it.Ref] = true
		was := sent.Items[it.Ref]
		switch {
		case it.Waiting != "" && it.Waiting != was.Waiting:
			ev(KindWaiting, Alert, it, it.Waiting)
		case it.Waiting == "" && was.Waiting != "":
			ev(KindNotWaiting, Notice, it, "no longer waits on the operator; now "+orNone(it.Status))
		}
		if stale := it.Kind == "stale"; stale && !was.Stale {
			ev(KindStale, Alert, it, it.Detail)
		}
	}
	// An item that left the active set while it waited: it closed, or moved out of view.
	var gone []string
	for ref, was := range sent.Items {
		if !active[ref] && was.Waiting != "" {
			gone = append(gone, ref)
		}
	}
	sort.Strings(gone)
	for _, ref := range gone {
		out = append(out, Event{Kind: KindNotWaiting, Level: Notice, Portfolio: snap.Portfolio, Ref: ref,
			Text: "no longer waits on the operator; it left the pipeline"})
	}
	if p := strings.Join(snap.Budget.Pause, "; "); p != sent.Pause {
		if p != "" {
			ev(KindPause, Alert, nil, "usage pause: "+p)
		} else {
			ev(KindResume, Notice, nil, "the usage pause has lifted")
		}
	}
	if snap.Policy.Paused != sent.Paused {
		if snap.Policy.Paused {
			ev(KindPaused, Notice, nil, "the policy is paused: nothing new launches")
		} else {
			ev(KindUnpaused, Notice, nil, "the policy is resumed")
		}
	}
	if snap.Error != sent.Error {
		if snap.Error != "" {
			ev(KindFailing, Alert, nil, "a pass failed: "+snap.Error)
		} else {
			ev(KindRecovered, Notice, nil, "passes succeed again")
		}
	}
	return out
}

// Apply records E as sent, with the channel's THREAD for the item if it gave one.
// SNAP is the snapshot E came from, for what Diff checks beside the event itself.
func Apply(sent *Sent, e Event, snap state.Snapshot, thread string) {
	if sent.Items == nil {
		sent.Items = map[string]SentItem{}
	}
	si := sent.Items[e.Ref]
	if thread != "" {
		si.Thread = thread
	}
	si.At = now()
	switch e.Kind {
	case KindWaiting:
		si.Waiting = e.Text
	case KindNotWaiting:
		si.Waiting = ""
	case KindStale:
		si.Stale = true
	case KindPause, KindResume:
		sent.Pause = strings.Join(snap.Budget.Pause, "; ")
		return
	case KindPaused, KindUnpaused:
		sent.Paused = snap.Policy.Paused
		return
	case KindFailing, KindRecovered:
		sent.Error = snap.Error
		return
	default:
		return
	}
	sent.Items[e.Ref] = si
}

// Settle drops what SENT holds about items no longer worth keeping: gone from SNAP,
// waiting on nothing, and silent for ThreadTTL (so an item that comes back keeps its
// thread); and clears a stale mark that no longer holds.
func Settle(sent *Sent, snap state.Snapshot) {
	if snap.PassAt.IsZero() {
		return
	}
	byRef := map[string]*state.Item{}
	for i := range snap.Items {
		byRef[snap.Items[i].Ref] = &snap.Items[i]
	}
	for ref, si := range sent.Items {
		it, ok := byRef[ref]
		switch {
		case !ok && si.Waiting == "" && si.At.IsZero():
			si.At = now() // saved before messages were timed: its clock starts now
			sent.Items[ref] = si
		case !ok && si.Waiting == "" && now().Sub(si.At) > ThreadTTL:
			delete(sent.Items, ref)
		case ok && si.Stale && it.Kind != "stale":
			si.Stale = false
			sent.Items[ref] = si
		}
	}
}

// Message is an event as a channel sends it.
type Message struct {
	Event
	Head   string // one line: [portfolio] ref: what happened
	Body   string // the reason and the link
	Thread string // the channel's thread for the item, if it has one
	Loud   bool   // an alert, after quiet hours
}

// Notifier is one channel.
type Notifier interface {
	// Name is the channel's name in the portfolio's notify block.
	Name() string
	// Send sends M and returns the thread a later message about the same item
	// should go in, where the channel has threads ("" where it doesn't).
	Send(ctx context.Context, m Message) (thread string, err error)
}

// ErrNotBuilt is a channel kind guppi recognizes but doesn't send to yet.
var ErrNotBuilt = errors.New("not built yet")

// Format is E as a message, with its title left out at detail minimal.
func Format(e Event, minimal bool) (head, body string) {
	what := map[string]string{
		KindWaiting: "waits on the operator", KindNotWaiting: "no longer waits", KindStale: "stale",
		KindPause: "usage pause", KindResume: "usage pause lifted", KindPaused: "policy paused",
		KindUnpaused: "policy resumed", KindFailing: "pass failing", KindRecovered: "passes ok",
		KindStopped: "watch stopped", KindMessage: "message",
	}[e.Kind]
	head = fmt.Sprintf("[%s] %s", e.Portfolio, what)
	if e.Ref != "" {
		head = fmt.Sprintf("[%s] %s: %s", e.Portfolio, e.Ref, what)
	}
	var b []string
	if e.Title != "" && !minimal {
		b = append(b, e.Title)
	}
	if e.Status != "" {
		b = append(b, e.Status)
	}
	if e.Text != "" {
		b = append(b, e.Text)
	}
	if e.URL != "" {
		b = append(b, e.URL)
	}
	return head, strings.Join(b, "\n")
}

func orNone(s string) string {
	if s == "" {
		return "no status"
	}
	return s
}
