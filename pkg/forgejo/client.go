// Package forgejo is a small Forgejo API client that writes as one of a
// portfolio's accounts, each with its own token in .keys/forgejo-<who>-token.
package forgejo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/forgeapi"
)

// HTTPError is a refused API call.
type HTTPError = forgeapi.HTTPError

// Client calls the forge's API at Base. Reads, edits and deletes are as Self,
// the dispatcher's own account.
type Client struct {
	Base string
	Self string
	HTTP *http.Client
}

// New returns a client for the forge API at BASE that reads as SELF.
func New(base, self string) *Client {
	return &Client{Base: base, Self: self, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

func (c *Client) token(who string) (string, error) {
	// Read on every call, so a rotated token takes effect
	// without a restart.
	b, err := os.ReadFile(config.KeyPath("forgejo-" + who + "-token"))
	if err != nil {
		return "", fmt.Errorf("token for %s: %w", who, err)
	}
	return strings.TrimSpace(string(b)), nil
}

// Try makes a call whose refusal is an answer: the HTTP status and the raw body.
func (c *Client) Try(ctx context.Context, method, path string, body any, who string) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, rd)
	if err != nil {
		return 0, nil, err
	}
	tok, err := c.token(who)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "token "+tok)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	return res.StatusCode, data, err
}

// Do makes a call as who, decoding a JSON answer into out (which may be nil).
// A status outside 2xx is an *HTTPError.
func (c *Client) Do(ctx context.Context, method, path string, body, out any, who string) error {
	code, data, err := c.Try(ctx, method, path, body, who)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	if code < 200 || code > 299 {
		return &HTTPError{Method: method, Path: path, Code: code, Body: string(data)}
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s %s: decoding: %w", method, path, err)
	}
	return nil
}

// Get is a GET as the dispatcher.
func (c *Client) Get(ctx context.Context, path string, out any) error {
	return c.Do(ctx, http.MethodGet, path, nil, out, c.Self)
}

// Post is a POST as who.
func (c *Client) Post(ctx context.Context, path string, body, out any, who string) error {
	return c.Do(ctx, http.MethodPost, path, body, out, who)
}

// Patch is a PATCH as the dispatcher.
func (c *Client) Patch(ctx context.Context, path string, body, out any) error {
	return c.Do(ctx, http.MethodPatch, path, body, out, c.Self)
}

// Delete is a DELETE as the dispatcher.
func (c *Client) Delete(ctx context.Context, path string, body any) error {
	return c.Do(ctx, http.MethodDelete, path, body, nil, c.Self)
}

// PageSize is the page size Pages asks for.
const PageSize = 50

// Pages reads every page of a list endpoint as the dispatcher.
func Pages[T any](ctx context.Context, c *Client, path string) ([]T, error) {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	var out []T
	for page := 1; ; page++ {
		var got []T
		if err := c.Get(ctx, fmt.Sprintf("%s%slimit=%d&page=%d", path, sep, PageSize, page), &got); err != nil {
			return nil, err
		}
		out = append(out, got...)
		if len(got) < PageSize {
			return out, nil
		}
	}
}
