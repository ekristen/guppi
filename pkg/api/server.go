// Package api is the daemon's control API: a unix socket that serves the state
// snapshot and a stream of its changes, and takes one write, pause or resume of the
// policy. The TUI and `guppi state` read through it; nothing else writes.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/ekristen/guppi/pkg/state"
)

// Controller does the API's one write.
type Controller interface {
	SetPaused(paused bool) error
}

// Heartbeat is how often the event stream sends a comment to keep it open.
var Heartbeat = 15 * time.Second

// Handler is the API's HTTP handler.
func Handler(store *state.Store, ctl Controller) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/state", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, store.Snapshot())
	})
	mux.HandleFunc("GET /v1/events", func(w http.ResponseWriter, r *http.Request) {
		events(w, r, store)
	})
	pause := func(paused bool) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			if ctl == nil {
				writeJSON(w, http.StatusNotImplemented, map[string]string{"error": "no controller"})
				return
			}
			if err := ctl.SetPaused(paused); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, store.Snapshot())
		}
	}
	mux.HandleFunc("POST /v1/pause", pause(true))
	mux.HandleFunc("POST /v1/resume", pause(false))
	return mux
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func events(w http.ResponseWriter, r *http.Request, store *state.Store) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	ch, cancel := store.Subscribe()
	defer cancel()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	send := func(c state.Change) bool {
		b, err := json.Marshal(c)
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
			return false
		}
		fl.Flush()
		return true
	}
	snap := store.Snapshot()
	if !send(state.Change{Snapshot: &snap}) {
		return
	}
	tick := time.NewTicker(Heartbeat)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			fl.Flush()
		case c := <-ch:
			if !send(c) {
				return
			}
		}
	}
}

// ErrRunning is returned by Serve when another daemon answers on the socket.
var ErrRunning = errors.New("another guppi daemon answers on the socket")

// Listen opens the socket at path, 0600: it removes a stale socket and refuses one
// another daemon answers on.
func Listen(path string) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if _, err := os.Stat(path); err == nil {
		d := net.Dialer{Timeout: time.Second}
		c, err := d.DialContext(context.Background(), "unix", path)
		if err == nil {
			_ = c.Close()
			return nil, fmt.Errorf("%w: %s", ErrRunning, path)
		}
		if err := os.Remove(path); err != nil {
			return nil, fmt.Errorf("removing stale socket: %w", err)
		}
	}
	old := umask()
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "unix", path)
	restoreUmask(old)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		return nil, err
	}
	return ln, nil
}

// Serve serves the API on a unix socket at path until ctx is done.
func Serve(ctx context.Context, path string, store *state.Store, ctl Controller) error {
	ln, err := Listen(path)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: Handler(store, ctl), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case <-ctx.Done():
		sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
		_ = os.Remove(path)
		return nil
	case err := <-errc:
		_ = os.Remove(path)
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
