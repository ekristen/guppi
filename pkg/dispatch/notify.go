package dispatch

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/notify"
)

// NotifyHub is the portfolio's notify channels, with what each last sent loaded;
// nil when the portfolio has no notify block.
func (d *Dispatcher) NotifyHub() (*notify.Hub, error) {
	if d.P == nil || d.P.Notify == nil {
		return nil, nil
	}
	h, err := notify.Build(d.P.Notify, d.P.Name, config.StateDir(), func(name string) (string, error) {
		return notify.ReadKeyFile(config.KeyPath(name))
	})
	if err != nil {
		return nil, err
	}
	h.Log = d.sayf
	if err := h.Load(); err != nil {
		return nil, err
	}
	return h, nil
}

// notifyFollow sends the store's changes to HUB until ctx ends: on each change,
// after a short settle so a pass's many updates go as one diff.
func (d *Dispatcher) notifyFollow(ctx context.Context, h *notify.Hub) {
	ch, stop := d.Store.Subscribe()
	defer stop()
	const settle = 2 * time.Second
	var t *time.Timer
	var fire <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-ch:
			if t == nil {
				t = time.NewTimer(settle)
				fire = t.C
			}
		case <-fire:
			t, fire = nil, nil
			h.Update(ctx, d.Store.Snapshot())
		}
	}
}

// notifyStopped tells the channels the watch is exiting on ERR, with its own
// short deadline: the watch's context may be the one that ended.
func (d *Dispatcher) notifyStopped(h *notify.Hub, err error) {
	if h == nil || err == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if serr := h.Send(ctx, notify.Event{Kind: notify.KindStopped, Level: notify.Alert,
		Text: "the watch exited: " + err.Error()}); serr != nil {
		d.sayf("notify: the watch's exit: %v", serr)
	}
}

// HeartbeatPath is where the watch records each finished pass, for `guppi notify
// heartbeat` to read.
func HeartbeatPath(portfolio string) string {
	return filepath.Join(config.StateDir(), "heartbeat-"+portfolio)
}

// beat records a finished pass.
func (d *Dispatcher) beat() {
	if d.P == nil {
		return
	}
	p := HeartbeatPath(d.P.Name)
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	_ = os.WriteFile(p, []byte(strconv.FormatInt(time.Now().Unix(), 10)+"\n"), 0o600)
}

// Heartbeat checks the watch finished a pass within MAXAGE, and alerts once per
// silence if not: what OnFailure can't see, a watch that hangs. It returns what it
// found.
func (d *Dispatcher) Heartbeat(ctx context.Context, maxAge time.Duration) (string, error) {
	p := HeartbeatPath(d.P.Name)
	b, err := os.ReadFile(p)
	if err != nil {
		return "", fmt.Errorf("no heartbeat yet (%s): has the watch run since notify was built?", p)
	}
	sec, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if err != nil {
		return "", fmt.Errorf("%s: %w", p, err)
	}
	last := time.Unix(sec, 0)
	age := time.Since(last).Round(time.Second)
	if age <= maxAge {
		return fmt.Sprintf("ok: the last pass finished %s ago", age), nil
	}
	// Once per silence: remember which heartbeat was alerted on.
	mark := p + ".alerted"
	if prev, err := os.ReadFile(mark); err == nil && strings.TrimSpace(string(prev)) == strconv.FormatInt(sec, 10) {
		return fmt.Sprintf("silent for %s; already alerted", age), nil
	}
	h, err := d.NotifyHub()
	if err != nil {
		return "", err
	}
	if h == nil {
		return "", fmt.Errorf("portfolio %s has no notify block", d.P.Name)
	}
	text := fmt.Sprintf("no pass has finished for %s (last at %s): the watch may be hung or stopped", age,
		last.Format("15:04 MST"))
	if err := h.Send(ctx, notify.Event{Kind: notify.KindStopped, Level: notify.Alert, Text: text}); err != nil {
		return "", err
	}
	_ = os.WriteFile(mark, []byte(strconv.FormatInt(sec, 10)+"\n"), 0o600)
	return "alerted: " + text, nil
}
