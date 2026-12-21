package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/api"
	"github.com/ekristen/guppi/pkg/shift"
	"github.com/ekristen/guppi/pkg/state"
)

type ctl struct{ paused *bool }

func (c ctl) SetPaused(p bool) error { *c.paused = p; return nil }

func do(h http.Handler, method, path, host string, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), method, path, http.NoBody)
	r.Host = host
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestHandler(t *testing.T) {
	store := state.NewStore("lab", "dev")
	paused := false
	apiH := api.Handler(store, ctl{&paused})

	ro := Handler(Options{API: apiH})
	assert.Equal(t, http.StatusOK, do(ro, "GET", "/", "127.0.0.1:7777", nil).Code)
	assert.Contains(t, do(ro, "GET", "/app.js", "localhost:7777", nil).Body.String(), "EventSource")
	assert.Equal(t, http.StatusOK, do(ro, "GET", "/v1/state", "[::1]:7777", nil).Code)
	assert.Equal(t, http.StatusMisdirectedRequest, do(ro, "GET", "/v1/state", "evil.example:7777", nil).Code)
	assert.Equal(t, http.StatusForbidden, do(ro, "POST", "/v1/pause", "127.0.0.1", map[string]string{WriteHeader: "1"}).Code)
	assert.False(t, paused)

	rw := Handler(Options{API: apiH, Writes: true})
	assert.Equal(t, http.StatusForbidden, do(rw, "POST", "/v1/pause", "127.0.0.1", nil).Code, "no header: another site's form")
	assert.False(t, paused)
	assert.Equal(t, http.StatusOK, do(rw, "POST", "/v1/pause", "127.0.0.1", map[string]string{WriteHeader: "1"}).Code)
	assert.True(t, paused)

	var c map[string]bool
	require.NoError(t, json.Unmarshal(do(rw, "GET", "/config.json", "127.0.0.1", nil).Body.Bytes(), &c))
	assert.Equal(t, map[string]bool{"writes": true, "demo": false}, c)
}

func TestProxyDaemonDown(t *testing.T) {
	h := Handler(Options{Socket: t.TempDir() + "/none.sock"})
	w := do(h, "GET", "/v1/state", "127.0.0.1", nil)
	assert.Equal(t, http.StatusBadGateway, w.Code)
	assert.Contains(t, w.Body.String(), "isn't answering")
}

func TestServeLocalOnly(t *testing.T) {
	for _, a := range []string{"0.0.0.0:0", ":0", "192.168.1.5:7777", "example.com:7777", "100.128.0.1:7777"} {
		err := Serve(context.Background(), []string{"127.0.0.1:0", a}, http.NotFoundHandler(), nil)
		assert.True(t, errors.Is(err, ErrNotLocal), a)
	}
	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan string, 2)
	done := make(chan error, 1)
	go func() {
		done <- Serve(ctx, []string{"127.0.0.1:0", "[::1]:0"}, http.NotFoundHandler(), func(a string) { got <- a })
	}()
	assert.True(t, strings.HasPrefix(<-got, "127.0.0.1:"))
	assert.True(t, strings.HasPrefix(<-got, "[::1]:"))
	cancel()
	assert.NoError(t, <-done)
}

// The demo, played at once, ends where the shift does: four merged, both problems
// caught, the feature still waiting on the operator.
func TestDemoShift(t *testing.T) {
	store := state.NewStore("oss", "demo")
	launched := 0
	RunDemo(store, func(at int) {
		s := store.Snapshot()
		assert.LessOrEqual(t, s.Budget.Working, s.Budget.Cap, "minute %d", at)
		if s.Shift.Launched > launched {
			assert.Less(t, *s.Budget.FiveHour, s.Budget.Launch5h, "minute %d: launched over the limit", at)
		}
		launched = s.Shift.Launched
		for _, it := range s.Items {
			if it.Kind == "gate" && strings.Contains(it.Detail, "boxes working") {
				assert.Equal(t, s.Budget.Cap, s.Budget.Working, "minute %d: %s held on a full cap", at, it.Ref)
			}
		}
	})
	s := store.Snapshot()
	assert.Equal(t, 20, s.Shift.Launched)
	assert.Equal(t, 4, s.Shift.Merged)
	assert.Equal(t, 2, s.Shift.Caught)
	assert.Equal(t, 1, s.Shift.Operator)
	assert.Equal(t, s.Shift.Launched, s.Shift.Archived+len(s.Boxes))
	assert.ElementsMatch(t, []string{nuke415, dist61}, s.Shift.Handed)
	assert.Len(t, s.Done, 4)
	require.Len(t, s.Items, 1)
	assert.Equal(t, nuke415, s.Items[0].Ref)
	assert.Equal(t, shift.BadgeOperator, shift.Badge(s.Items[0]))
	assert.Equal(t, shift.Backlog, shift.Column(s.Items[0]))
	assert.Empty(t, s.Boxes)
}
