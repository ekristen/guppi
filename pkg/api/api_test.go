package api

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/state"
)

type fakeCtl struct {
	store  *state.Store
	calls  []bool
	failed bool
}

func (f *fakeCtl) SetPaused(p bool) error {
	if f.failed {
		return errors.New("nope")
	}
	f.calls = append(f.calls, p)
	f.store.Update(func(s *state.Snapshot) { s.Policy.Paused = p })
	return nil
}

func sockPath(t *testing.T) string {
	t.Helper()
	// unix socket paths are short: keep it out of a long TempDir.
	dir, err := os.MkdirTemp("", "guppi")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "g.sock")
}

func start(t *testing.T, ctl *fakeCtl) (string, *state.Store) {
	t.Helper()
	path := sockPath(t)
	store := state.NewStore("lab", "test")
	if ctl != nil {
		ctl.store = store
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	var c Controller
	if ctl != nil {
		c = ctl
	}
	go func() { done <- Serve(ctx, path, store, c) }()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	require.Eventually(t, func() bool { _, err := os.Stat(path); return err == nil }, 2*time.Second, 10*time.Millisecond)
	return path, store
}

func TestSnapshotAndPause(t *testing.T) {
	ctl := &fakeCtl{}
	path, store := start(t, ctl)
	store.SetItem(state.Item{Ref: "lab/aws-nuke#1", Status: "status/review"})
	st, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), st.Mode().Perm())

	c := NewClient(path)
	ctx := context.Background()
	s, err := c.Snapshot(ctx)
	require.NoError(t, err)
	require.Len(t, s.Items, 1)
	assert.Equal(t, "lab/aws-nuke#1", s.Items[0].Ref)

	s, err = c.Pause(ctx)
	require.NoError(t, err)
	assert.True(t, s.Policy.Paused)
	s, err = c.Resume(ctx)
	require.NoError(t, err)
	assert.False(t, s.Policy.Paused)
	assert.Equal(t, []bool{true, false}, ctl.calls)

	ctl.failed = true
	_, err = c.Pause(ctx)
	assert.ErrorContains(t, err, "nope")
}

func TestNoController(t *testing.T) {
	path, _ := start(t, nil)
	_, err := NewClient(path).Pause(context.Background())
	assert.Error(t, err)
}

func TestRefusesSecondDaemon(t *testing.T) {
	path, _ := start(t, &fakeCtl{})
	_, err := Listen(path)
	assert.ErrorIs(t, err, ErrRunning)
}

func TestRemovesStaleSocket(t *testing.T) {
	path := sockPath(t)
	require.NoError(t, os.WriteFile(path, nil, 0o600))
	ln, err := Listen(path)
	require.NoError(t, err)
	_ = ln.Close()
}

func TestWatch(t *testing.T) {
	path, store := start(t, &fakeCtl{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, err := NewClient(path).Watch(ctx)
	require.NoError(t, err)

	first := <-ch
	require.NotNil(t, first.Snapshot)
	assert.Equal(t, "lab", first.Snapshot.Portfolio)

	store.AddEvent(state.Event{Text: "hello", Ref: "lab/aws-nuke#2"})
	for {
		select {
		case c := <-ch:
			if c.Event != nil {
				assert.Equal(t, "hello", c.Event.Text)
				return
			}
		case <-time.After(3 * time.Second):
			t.Fatal("no event")
		}
	}
}

func TestWatchReconnects(t *testing.T) {
	path := sockPath(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, err := NewClient(path).Watch(ctx)
	require.NoError(t, err)
	// No daemon yet: an empty change says so.
	c := <-ch
	assert.Nil(t, c.Snapshot)

	store := state.NewStore("lab", "late")
	sctx, scancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Serve(sctx, path, store, nil) }()
	defer func() { scancel(); <-done }()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case c := <-ch:
			if c.Snapshot != nil {
				assert.Equal(t, "late", c.Snapshot.Version)
				return
			}
		case <-deadline:
			t.Fatal("never reconnected")
		}
	}
}
