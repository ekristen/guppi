package setupgh

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Client is GitHub as the flow needs it: API calls without auth (owner lookup,
// the manifest conversion, bot users) or with an App's JWT (its installations).
type Client struct {
	API  string // https://api.github.com
	Web  string // https://github.com
	HTTP *http.Client
}

// NewClient is github.com's.
func NewClient() *Client {
	return &Client{API: "https://api.github.com", Web: "https://github.com", HTTP: &http.Client{Timeout: 30 * time.Second}}
}

// call does METHOD PATH on the API with an optional bearer token, decoding a
// 2xx body into OUT. Any other status is an error carrying GitHub's message.
func (c *Client) call(ctx context.Context, method, path, bearer string, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.API+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "guppi-setup")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		var e struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(body, &e)
		return fmt.Errorf("%s %s: HTTP %d %s", method, path, resp.StatusCode, e.Message)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(body, out)
}

// IsOrg is whether OWNER is an organization (else a user).
func (c *Client) IsOrg(ctx context.Context, owner string) (bool, error) {
	var u struct {
		Type string `json:"type"`
	}
	if err := c.call(ctx, http.MethodGet, "/users/"+url.PathEscape(owner), "", &u); err != nil {
		return false, err
	}
	return u.Type == "Organization", nil
}

// Created is an App a manifest made: what the conversion returns that guppi
// keeps. PEM is its private key, written to .keys/ and never logged.
type Created struct {
	ID       int64  `json:"id"`
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	ClientID string `json:"client_id"`
	PEM      string `json:"pem"`
	Owner    struct {
		Login string `json:"login"`
	} `json:"owner"`
}

// Convert trades a manifest flow's code (single use, an hour) for the App.
func (c *Client) Convert(ctx context.Context, code string) (*Created, error) {
	var app Created
	if err := c.call(ctx, http.MethodPost, "/app-manifests/"+url.PathEscape(code)+"/conversions", "", &app); err != nil {
		return nil, err
	}
	if app.Slug == "" || app.ClientID == "" || app.PEM == "" {
		return nil, errors.New("the conversion returned no slug, client ID or key")
	}
	return &app, nil
}

// BotID is the user ID of the App SLUG's bot, for its noreply git email.
func (c *Client) BotID(ctx context.Context, slug string) (int64, error) {
	var u struct {
		ID int64 `json:"id"`
	}
	err := c.call(ctx, http.MethodGet, "/users/"+url.PathEscape(slug+"[bot]"), "", &u)
	return u.ID, err
}

// Installed is whether the App whose JWT is JWT is installed on OWNER.
func (c *Client) Installed(ctx context.Context, jwt, owner string) (bool, error) {
	var ins []struct {
		Account struct {
			Login string `json:"login"`
		} `json:"account"`
	}
	if err := c.call(ctx, http.MethodGet, "/app/installations?per_page=100", jwt, &ins); err != nil {
		return false, err
	}
	for _, i := range ins {
		if strings.EqualFold(i.Account.Login, owner) {
			return true, nil
		}
	}
	return false, nil
}

// Manifest is a GitHub App manifest.
type Manifest struct {
	Name               string   `json:"name"`
	URL                string   `json:"url"`
	Description        string   `json:"description,omitempty"`
	Public             bool     `json:"public"`
	RedirectURL        string   `json:"redirect_url"`
	HookAttributes     hook     `json:"hook_attributes"`
	DefaultPermissions Perms    `json:"default_permissions"`
	DefaultEvents      []string `json:"default_events"`
}

type hook struct {
	URL    string `json:"url"`
	Active bool   `json:"active"`
}

// NewManifest is a private App named NAME with webhooks off and PERMS.
func NewManifest(name, homepage, description string, perms Perms) Manifest {
	return Manifest{Name: name, URL: homepage, Description: description,
		HookAttributes: hook{URL: "https://example.invalid/guppi-no-webhooks"}, DefaultPermissions: perms,
		DefaultEvents: []string{}}
}

// Server serves the manifest flow on 127.0.0.1: its page posts a manifest to
// GitHub, and GitHub's redirect brings the code back. One App at a time.
type Server struct {
	ln   net.Listener
	srv  *http.Server
	mu   sync.Mutex
	page string      // the current App's auto-posting form
	st   string      // the current App's state
	code chan string // the code of a redirect whose state matched
	errs chan error
}

// Listen starts the server on 127.0.0.1:PORT (0 picks one).
func Listen(port int) (*Server, error) {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return nil, err
	}
	s := &Server{ln: ln, code: make(chan string, 1), errs: make(chan error, 1)}
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.index)
	mux.HandleFunc("/callback", s.callback)
	s.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = s.srv.Serve(ln) }()
	return s, nil
}

// Base is the server's URL.
func (s *Server) Base() string { return "http://" + s.ln.Addr().String() }

// Close stops it.
func (s *Server) Close() error { return s.srv.Close() }

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	s.mu.Lock()
	page := s.page
	s.mu.Unlock()
	_, _ = io.WriteString(w, page)
}

func (s *Server) callback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	s.mu.Lock()
	ok := s.st != "" && q.Get("state") == s.st
	if ok {
		s.st = "" // one redirect per App
	}
	s.mu.Unlock()
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, "<p>This redirect isn't the one guppi is waiting for (its state doesn't match). Nothing was done.</p>")
		return
	}
	code := q.Get("code")
	if code == "" {
		s.errs <- errors.New("GitHub redirected back without a code")
		_, _ = io.WriteString(w, "<p>No code came back; see the terminal.</p>")
		return
	}
	s.code <- code
	_, _ = io.WriteString(w, "<p>Created. guppi has it from here: back to the terminal. You can close this tab.</p>")
}

// Create serves M for GitHub at TARGET (the new-App page of a user or an
// organization), tells OPEN the page to open, and waits for the redirect's code.
func (s *Server) Create(ctx context.Context, m Manifest, target string, open func(string)) (string, error) {
	st, err := state()
	if err != nil {
		return "", err
	}
	m.RedirectURL = s.Base() + "/callback"
	data, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	action := target + "?state=" + url.QueryEscape(st)
	page := fmt.Sprintf(`<!DOCTYPE html><meta charset="utf-8"><title>guppi: create %s</title>
<p>Sending the manifest for <b>%s</b> to GitHub…</p>
<form id="f" method="post" action="%s"><input type="hidden" name="manifest" value="%s">
<button>Create %s on GitHub</button></form>
<script>document.getElementById("f").submit()</script>`,
		html.EscapeString(m.Name), html.EscapeString(m.Name), html.EscapeString(action), html.EscapeString(string(data)),
		html.EscapeString(m.Name))
	s.mu.Lock()
	s.page, s.st = page, st
	s.mu.Unlock()
	open(s.Base() + "/")
	select {
	case code := <-s.code:
		return code, nil
	case err := <-s.errs:
		return "", err
	case <-ctx.Done():
		s.mu.Lock()
		s.st = ""
		s.mu.Unlock()
		return "", ctx.Err()
	}
}

func state() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
