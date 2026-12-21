package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/ekristen/guppi/pkg/state"
)

// Client reads the daemon's API over its unix socket.
type Client struct {
	Path string
	http *http.Client
	// stream has no timeout: the event stream stays open.
	stream *http.Client
}

// NewClient returns a client for the socket at path.
func NewClient(path string) *Client {
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", path)
	}}
	return &Client{Path: path, http: &http.Client{Transport: tr, Timeout: 10 * time.Second},
		stream: &http.Client{Transport: tr}}
}

const base = "http://guppi"

func (c *Client) do(ctx context.Context, method, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, base+path, http.NoBody)
	if err != nil {
		return err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return fmt.Errorf("%s %s: %s", method, path, e.Error)
		}
		return fmt.Errorf("%s %s: HTTP %d", method, path, res.StatusCode)
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

// Snapshot is the daemon's current snapshot.
func (c *Client) Snapshot(ctx context.Context) (*state.Snapshot, error) {
	var s state.Snapshot
	if err := c.do(ctx, http.MethodGet, "/v1/state", &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// Pause pauses the policy and returns the new snapshot.
func (c *Client) Pause(ctx context.Context) (*state.Snapshot, error) {
	var s state.Snapshot
	return &s, c.do(ctx, http.MethodPost, "/v1/pause", &s)
}

// Resume resumes the policy and returns the new snapshot.
func (c *Client) Resume(ctx context.Context) (*state.Snapshot, error) {
	var s state.Snapshot
	return &s, c.do(ctx, http.MethodPost, "/v1/resume", &s)
}

// Watch streams changes until ctx is done, reconnecting with backoff. Each
// (re)connection starts with a full snapshot. While the daemon is unreachable the
// channel gets an empty Change (no snapshot, no event) per failed attempt.
func (c *Client) Watch(ctx context.Context) (<-chan state.Change, error) {
	out := make(chan state.Change, 64)
	go func() {
		defer close(out)
		backoff := 250 * time.Millisecond
		for ctx.Err() == nil {
			got := c.stream1(ctx, out)
			if ctx.Err() != nil {
				return
			}
			if got {
				backoff = 250 * time.Millisecond
			}
			select {
			case out <- state.Change{}:
			case <-ctx.Done():
				return
			}
			select {
			case <-time.After(backoff):
			case <-ctx.Done():
				return
			}
			if backoff < 5*time.Second {
				backoff *= 2
			}
		}
	}()
	return out, nil
}

// stream1 reads one connection's events; it reports whether any arrived.
func (c *Client) stream1(ctx context.Context, out chan<- state.Change) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/events", http.NoBody)
	if err != nil {
		return false
	}
	res, err := c.stream.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return false
	}
	got := false
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 64*1024), 64*1024*1024)
	var data bytes.Buffer
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if data.Len() == 0 {
				continue
			}
			var ch state.Change
			if json.Unmarshal(data.Bytes(), &ch) == nil {
				got = true
				select {
				case out <- ch:
				case <-ctx.Done():
					return got
				}
			}
			data.Reset()
		case strings.HasPrefix(line, "data:"):
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	return got
}
