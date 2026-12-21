package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/notify"
	"github.com/ekristen/guppi/pkg/portfolio"
	"github.com/ekristen/guppi/pkg/state"
)

// matrixServer records the bodies sent to it.
func matrixServer(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var titles []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		mu.Lock()
		titles = append(titles, m["body"].(string))
		mu.Unlock()
		_, _ = w.Write([]byte(`{"event_id":"$e"}`))
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), titles...)
	}
}

func notifyDispatcher(t *testing.T, server string) *Dispatcher {
	t.Helper()
	t.Setenv("GUPPI_STATE", t.TempDir())
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".keys"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".keys", "matrix-test"), []byte("syt_test\n"), 0o600))
	prev := config.Root()
	require.NoError(t, config.SetRoot(root))
	t.Cleanup(func() { _ = config.SetRoot(prev) })
	p := portfolio.New(portfolio.Portfolio{Name: "oss", Forge: "github", Owner: "alice",
		Notify: &notify.Config{Channels: []notify.ChannelConfig{
			{Name: "room", Kind: notify.KindMatrix, Homeserver: server, Room: "!r:test", Token: "matrix-test"}}}},
		"github", "h", "")
	return &Dispatcher{P: p, Store: state.NewStore("alice", "test")}
}

func TestHeartbeat(t *testing.T) {
	srv, got := matrixServer(t)
	d := notifyDispatcher(t, srv.URL)

	_, err := d.Heartbeat(context.Background(), time.Minute)
	require.ErrorContains(t, err, "no heartbeat yet")

	d.beat()
	out, err := d.Heartbeat(context.Background(), time.Minute)
	require.NoError(t, err)
	assert.Contains(t, out, "ok:")

	old := time.Now().Add(-time.Hour).Unix()
	require.NoError(t, os.WriteFile(HeartbeatPath("oss"), []byte(strconv.FormatInt(old, 10)), 0o600))
	out, err = d.Heartbeat(context.Background(), time.Minute)
	require.NoError(t, err)
	assert.Contains(t, out, "alerted:")
	out, err = d.Heartbeat(context.Background(), time.Minute)
	require.NoError(t, err)
	assert.Contains(t, out, "already alerted", "once per silence")
	require.Len(t, got(), 1)
	assert.Contains(t, got()[0], "[oss] watch stopped")
}

func TestNotifyFollow(t *testing.T) {
	srv, got := matrixServer(t)
	d := notifyDispatcher(t, srv.URL)
	h, err := d.NotifyHub()
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); d.notifyFollow(ctx, h) }()
	time.Sleep(50 * time.Millisecond) // subscribed
	d.Store.SetItem(state.Item{Ref: "alice/libnuke#1", Status: "status/merge", Waiting: "approve PR #2",
		URL: "https://github.com/alice/libnuke/issues/1"})
	time.Sleep(2500 * time.Millisecond)
	assert.Empty(t, got(), "nothing before the first full pass")
	d.Store.Update(func(s *state.Snapshot) { s.PassAt = time.Now() })
	require.Eventually(t, func() bool { return len(got()) == 1 }, 5*time.Second, 50*time.Millisecond)
	assert.Contains(t, got()[0], "[oss] alice/libnuke#1: waits on the operator")
	assert.Contains(t, got()[0], "approve PR #2")
	cancel()
	<-done

	d.notifyStopped(h, errors.New("forge: 502"))
	d.notifyStopped(h, nil) // a clean exit says nothing
	require.Len(t, got(), 2)
	assert.Contains(t, got()[1], "the watch exited: forge: 502")
}
