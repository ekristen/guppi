package notify

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/state"
)

// passAt is when the snapshots' last full pass ended.
var passAt = time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC)

func snap(items ...state.Item) state.Snapshot {
	return state.Snapshot{Portfolio: "oss", Items: items, PassAt: passAt}
}

func kinds(es []Event) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.Kind+" "+e.Ref)
	}
	return out
}

func TestDiff(t *testing.T) {
	waiting := state.Item{Ref: "alice/libnuke#167", Title: "CI fails", Status: "status/merge",
		URL: "https://github.com/alice/libnuke/issues/167", Waiting: "approve PR #169"}

	// Nothing sent yet: what waits is told once, as an alert.
	es := Diff(Sent{}, snap(waiting))
	require.Len(t, es, 1)
	assert.Equal(t, KindWaiting, es[0].Kind)
	assert.Equal(t, Alert, es[0].Level)
	assert.Equal(t, "approve PR #169", es[0].Text)

	// Once applied, the same snapshot is nothing new.
	var sent Sent
	Apply(&sent, es[0], snap(waiting), "")
	assert.Empty(t, Diff(sent, snap(waiting)))

	// A new reason is a new event; clearing it is a notice.
	changed := waiting
	changed.Waiting = "merge refused: the operator merges it"
	assert.Equal(t, []string{"waiting alice/libnuke#167"}, kinds(Diff(sent, snap(changed))))
	cleared := waiting
	cleared.Waiting, cleared.Status = "", "status/done"
	es = Diff(sent, snap(cleared))
	require.Len(t, es, 1)
	assert.Equal(t, KindNotWaiting, es[0].Kind)
	assert.Equal(t, Notice, es[0].Level)

	// An item that left while it waited is told it no longer does.
	assert.Equal(t, []string{"not-waiting alice/libnuke#167"}, kinds(Diff(sent, snap())))
}

func TestDiffPortfolioWide(t *testing.T) {
	s := snap(state.Item{Ref: "o/r#1", Kind: "stale", Detail: "claimed by sbx_1, which is stopped"})
	s.Budget.Pause = []string{"5h at 86%"}
	s.Policy.Paused = true
	s.Error = "forge: 502"
	es := Diff(Sent{}, s)
	assert.Equal(t, []string{"stale o/r#1", "usage-pause ", "policy-paused ", "pass-failing "}, kinds(es))

	var sent Sent
	for _, e := range es {
		Apply(&sent, e, s, "")
	}
	assert.Empty(t, Diff(sent, s))

	s.Budget.Pause, s.Policy.Paused, s.Error = nil, false, ""
	s.Items[0].Kind = "working"
	assert.Equal(t, []string{"usage-ok ", "policy-resumed ", "pass-ok "}, kinds(Diff(sent, s)))
	Settle(&sent, s)
	assert.False(t, sent.Items["o/r#1"].Stale, "stale again later is a new event")
}

// fake is a channel that records what it was sent, and fails while fail is set.
type fake struct {
	name string
	got  []Message
	fail bool
}

func (f *fake) Name() string { return f.name }
func (f *fake) Send(_ context.Context, m Message) (string, error) {
	if f.fail {
		return "", errors.New("down")
	}
	f.got = append(f.got, m)
	return "thread-" + m.Ref, nil
}

func TestHub(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 15, 23, 0, 0, 0, time.UTC)
	q, err := ParseQuiet("22:00-07:00", time.UTC)
	require.NoError(t, err)
	ok, down := &fake{name: "phone"}, &fake{name: "room", fail: true}
	h := &Hub{Portfolio: "oss", Dir: dir, Quiet: q, Now: func() time.Time { return at },
		Channels: []*Channel{{N: ok, Minimal: true}, {N: down}}}
	require.NoError(t, h.Load())

	s := snap(state.Item{Ref: "o/r#1", Title: "secret-ish title", Status: "status/merge", Waiting: "approve it",
		URL: "https://x/1"})
	h.Update(context.Background(), s)
	require.Len(t, ok.got, 1)
	assert.Equal(t, "[oss] o/r#1: waits on the operator", ok.got[0].Head)
	assert.NotContains(t, ok.got[0].Body, "secret-ish", "detail minimal leaves the title out")
	assert.False(t, ok.got[0].Loud, "an alert in quiet hours is sent quietly")
	assert.Empty(t, down.got)

	// Restarted: the working channel repeats nothing; the failed one tries again.
	ok2, down2 := &fake{name: "phone"}, &fake{name: "room"}
	h2 := &Hub{Portfolio: "oss", Dir: dir, Channels: []*Channel{{N: ok2}, {N: down2}}}
	require.NoError(t, h2.Load())
	h2.Update(context.Background(), s)
	assert.Empty(t, ok2.got)
	require.Len(t, down2.got, 1)
	assert.Contains(t, down2.got[0].Body, "secret-ish")
	assert.True(t, down2.got[0].Loud)

	// The next event about the item goes in its thread.
	s.Items[0].Waiting = ""
	h2.Update(context.Background(), s)
	require.Len(t, down2.got, 2)
	assert.Equal(t, "thread-o/r#1", down2.got[1].Thread)

	// The loop stopping is loud even in quiet hours.
	err = h.Send(context.Background(), Event{Kind: KindStopped, Level: Alert, Text: "boom"})
	require.ErrorContains(t, err, "room: down", "a channel that is down is named; the others still get it")
	assert.True(t, ok.got[len(ok.got)-1].Loud)
}

func TestQuiet(t *testing.T) {
	q, err := ParseQuiet("22:00-07:00", time.UTC)
	require.NoError(t, err)
	at := func(h int) time.Time { return time.Date(2026, 1, 1, h, 30, 0, 0, time.UTC) }
	assert.True(t, q.In(at(23)))
	assert.True(t, q.In(at(3)))
	assert.False(t, q.In(at(7)))
	assert.False(t, q.In(at(12)))
	day, err := ParseQuiet("12:00-13:00", time.UTC)
	require.NoError(t, err)
	assert.True(t, day.In(at(12)))
	_, err = ParseQuiet("late", time.UTC)
	assert.Error(t, err)
}

// The watch restarted: its store is empty until the first pass ends, and fills item
// by item meanwhile. Nothing is said until the pass is whole, and an item that
// leaves and comes back continues its thread.
func TestHubRestart(t *testing.T) {
	dir := t.TempDir()
	clock := time.Date(2026, 12, 15, 16, 7, 0, 0, time.UTC)
	now = func() time.Time { return clock }
	t.Cleanup(func() { now = time.Now })
	waiting := state.Item{Ref: "alice/aws-nuke#1024", Status: "status/drafted", Waiting: "needs/decision"}

	first := &fake{name: "room"}
	h := &Hub{Portfolio: "oss", Dir: dir, Channels: []*Channel{{N: first}}}
	require.NoError(t, h.Load())
	h.Update(context.Background(), snap(waiting))
	require.Len(t, first.got, 1)

	again := &fake{name: "room"}
	h2 := &Hub{Portfolio: "oss", Dir: dir, Channels: []*Channel{{N: again}}}
	require.NoError(t, h2.Load())
	h2.Update(context.Background(), state.Snapshot{Portfolio: "oss"})                               // empty, before any pass
	h2.Update(context.Background(), state.Snapshot{Portfolio: "oss", Items: []state.Item{waiting}}) // filling, no pass yet
	h2.Update(context.Background(), snap(waiting))                                                  // the first full pass
	assert.Empty(t, again.got, "a restart repeats nothing")

	// It leaves (closed, then reopened): told in its thread, and the thread is kept.
	h2.Update(context.Background(), snap())
	require.Len(t, again.got, 1)
	assert.Equal(t, KindNotWaiting, again.got[0].Kind)
	assert.Equal(t, "thread-"+waiting.Ref, again.got[0].Thread)
	clock = clock.Add(48 * time.Hour)
	h2.Update(context.Background(), snap())
	h2.Update(context.Background(), snap(waiting))
	require.Len(t, again.got, 2)
	assert.Equal(t, "thread-"+waiting.Ref, again.got[1].Thread, "back within ThreadTTL: the same thread")

	// Gone and silent for longer than ThreadTTL: forgotten, and a return starts anew.
	h2.Update(context.Background(), snap())
	clock = clock.Add(ThreadTTL + time.Hour)
	h2.Update(context.Background(), snap())
	h2.Update(context.Background(), snap(waiting))
	require.Len(t, again.got, 4)
	assert.Empty(t, again.got[3].Thread, "a new thread")
}
