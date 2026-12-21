package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ekristen/guppi/pkg/state"
)

// Channel is one Notifier and what it last sent.
type Channel struct {
	N       Notifier
	Minimal bool // detail: minimal, no item titles (a channel outside the operator's own servers)
	sent    Sent
	path    string
}

// Hub sends a portfolio's events to its channels.
type Hub struct {
	Portfolio string
	Channels  []*Channel
	Quiet     *Quiet // nil: never quiet
	Dir       string // where each channel's sent state is kept
	Now       func() time.Time
	Log       func(format string, a ...any)
}

func (h *Hub) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

func (h *Hub) logf(format string, a ...any) {
	if h.Log != nil {
		h.Log(format, a...)
	}
}

// Load reads each channel's sent state, so a restart repeats nothing.
func (h *Hub) Load() error {
	for _, c := range h.Channels {
		c.path = filepath.Join(h.Dir, fmt.Sprintf("notify-%s-%s.json", h.Portfolio, c.N.Name()))
		b, err := os.ReadFile(c.path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err := json.Unmarshal(b, &c.sent); err != nil {
			return fmt.Errorf("%s: %w", c.path, err)
		}
	}
	return nil
}

func (c *Channel) save() error {
	if c.path == "" {
		return nil
	}
	b, err := json.MarshalIndent(c.sent, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

// message is E for channel C, at the hub's time.
func (h *Hub) message(c *Channel, e Event) Message {
	head, body := Format(e, c.Minimal)
	loud := e.Level == Alert && (e.Kind == KindStopped || !h.Quiet.In(h.now()))
	return Message{Event: e, Head: head, Body: body, Thread: c.sent.Items[e.Ref].Thread, Loud: loud}
}

// Update sends each channel what SNAP holds that it hasn't been told. A failed
// send is logged and left unrecorded, so the next snapshot tries it again; it
// never stops the caller.
func (h *Hub) Update(ctx context.Context, snap state.Snapshot) {
	snap.Portfolio = h.Portfolio // messages name the portfolio notify was set up for
	for _, c := range h.Channels {
		changed := false
		for _, e := range Diff(c.sent, snap) {
			thread, err := c.N.Send(ctx, h.message(c, e))
			if err != nil {
				h.logf("notify %s: %s %s: %v", c.N.Name(), e.Kind, e.Ref, err)
				break // in order: a later event waits for this one
			}
			Apply(&c.sent, e, snap, thread)
			changed = true
		}
		before := len(c.sent.Items)
		Settle(&c.sent, snap)
		if changed || len(c.sent.Items) != before {
			if err := c.save(); err != nil {
				h.logf("notify %s: saving what was sent: %v", c.N.Name(), err)
			}
		}
	}
}

// Send sends E to every channel now, recording nothing: the loop stopping, or a
// line sent by hand. It returns the channels' errors, joined.
func (h *Hub) Send(ctx context.Context, e Event) error {
	e.Portfolio = h.Portfolio
	var errs []error
	for _, c := range h.Channels {
		if _, err := c.N.Send(ctx, h.message(c, e)); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", c.N.Name(), err))
		}
	}
	return errors.Join(errs...)
}

// Quiet is a daily window in which alerts are sent as notices (the loop stopping
// stays an alert).
type Quiet struct {
	From, To time.Duration // since midnight; To before From spans midnight
	Loc      *time.Location
}

// ParseQuiet reads "22:00-07:00" in LOC.
func ParseQuiet(s string, loc *time.Location) (*Quiet, error) {
	if s == "" {
		return nil, nil
	}
	from, to, ok := strings.Cut(s, "-")
	if !ok {
		return nil, fmt.Errorf("quiet_hours %q: want HH:MM-HH:MM", s)
	}
	f, err := clock(from)
	if err != nil {
		return nil, fmt.Errorf("quiet_hours %q: %w", s, err)
	}
	t, err := clock(to)
	if err != nil {
		return nil, fmt.Errorf("quiet_hours %q: %w", s, err)
	}
	if loc == nil {
		loc = time.Local
	}
	return &Quiet{From: f, To: t, Loc: loc}, nil
}

func clock(s string) (time.Duration, error) {
	t, err := time.Parse("15:04", strings.TrimSpace(s))
	if err != nil {
		return 0, fmt.Errorf("%q is not HH:MM", s)
	}
	return time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute, nil
}

// In: T falls in the window.
func (q *Quiet) In(t time.Time) bool {
	if q == nil {
		return false
	}
	t = t.In(q.Loc)
	d := time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute
	if q.From <= q.To {
		return d >= q.From && d < q.To
	}
	return d >= q.From || d < q.To
}
