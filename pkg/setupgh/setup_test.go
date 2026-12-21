package setupgh

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/persona"
	"github.com/ekristen/guppi/pkg/starter"
)

// fakeGitHub is the API and the web pages the flow touches, and a browser that
// clicks Create and Install.
type fakeGitHub struct {
	t         *testing.T
	mu        sync.Mutex
	pending   map[string]Manifest // code -> the manifest it was made from
	installed map[string]bool     // client ID -> installed on acme
	made      []Manifest
	n         int
}

func (f *fakeGitHub) api(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.URL.Path == "/users/acme":
		_, _ = io.WriteString(w, `{"type":"User"}`)
	case strings.HasPrefix(r.URL.Path, "/app-manifests/"):
		code := strings.Split(r.URL.Path, "/")[2]
		m, ok := f.pending[code]
		if !ok {
			http.Error(w, `{"message":"Not Found"}`, 404)
			return
		}
		delete(f.pending, code)
		f.made = append(f.made, m)
		k, _ := rsa.GenerateKey(rand.Reader, 2048)
		p := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)})
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 100 + len(f.made), "slug": m.Name, "name": m.Name,
			"client_id": "Iv23" + m.Name, "pem": string(p), "owner": map[string]string{"login": "acme"}})
	case strings.HasPrefix(r.URL.Path, "/users/") && strings.HasSuffix(r.URL.Path, "[bot]"):
		_, _ = io.WriteString(w, `{"id": 777}`)
	case r.URL.Path == "/app/installations":
		require.True(f.t, strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ey"), "a JWT")
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		// The JWT's iss is the client ID: its payload is the second part.
		var cl struct{ Iss string }
		payload, _ := base64.RawURLEncoding.DecodeString(strings.Split(tok, ".")[1])
		_ = json.Unmarshal(payload, &cl)
		if f.installed[cl.Iss] {
			_, _ = io.WriteString(w, `[{"account":{"login":"acme"}}]`)
		} else {
			_, _ = io.WriteString(w, `[]`)
		}
	default:
		http.Error(w, "unexpected "+r.URL.Path, 500)
	}
}

var reForm = regexp.MustCompile(`action="([^"]+)"><input type="hidden" name="manifest" value="([^"]+)"`)

// open is the browser: the local page's form goes to GitHub, which redirects
// back with a code; an install page installs the App.
func (f *fakeGitHub) open(u string) {
	if strings.Contains(u, "/installations/new") {
		slug := strings.Split(u, "/")[4]
		f.mu.Lock()
		f.installed["Iv23"+slug] = true
		f.mu.Unlock()
		return
	}
	resp, err := http.Get(u)
	require.NoError(f.t, err)
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	m := reForm.FindStringSubmatch(string(body))
	require.NotNil(f.t, m, string(body))
	action, _ := url.Parse(html.UnescapeString(m[1]))
	var man Manifest
	require.NoError(f.t, json.Unmarshal([]byte(html.UnescapeString(m[2])), &man))
	f.mu.Lock()
	f.n++
	code := fmt.Sprintf("code%d", f.n)
	f.pending[code] = man
	f.mu.Unlock()
	go func() {
		r, err := http.Get(man.RedirectURL + "?code=" + code + "&state=" + url.QueryEscape(action.Query().Get("state")))
		if err == nil {
			_ = r.Body.Close()
		}
	}()
}

func starterBuild(t *testing.T) (root, dist string) {
	t.Helper()
	root = t.TempDir()
	_, err := starter.Write(root, starter.Starter{Owner: "acme", Operator: "alice"}, "")
	require.NoError(t, err)
	cache := t.TempDir()
	rep, err := persona.Build(root, cache, true, io.Discard)
	require.NoError(t, err)
	require.Empty(t, rep.Errors)
	return root, filepath.Join(cache, "dist")
}

func TestSetupGitHub(t *testing.T) {
	root, dist := starterBuild(t)
	f := &fakeGitHub{t: t, pending: map[string]Manifest{}, installed: map[string]bool{}}
	srv := httptest.NewServer(http.HandlerFunc(f.api))
	defer srv.Close()
	var out bytes.Buffer
	o := Options{Root: root, Portfolio: "oss", Dist: dist, Out: &out, Open: f.open,
		Client: &Client{API: srv.URL, Web: "https://github.example", HTTP: srv.Client()}, Poll: 10 * time.Millisecond,
		InstallWait: 5 * time.Second}

	var dry bytes.Buffer
	od := o
	od.DryRun, od.Out = true, &dry
	_, err := Run(context.Background(), od)
	require.NoError(t, err)
	assert.Contains(t, dry.String(), "developer    create   App developer-acme for github-deliver: checks=read contents=write")
	assert.Contains(t, dry.String(), "guppi        create   App guppi-acme for dispatcher")
	assert.Empty(t, f.made, "a dry run makes nothing")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var events []string
	o.Event = func(e Event) { events = append(events, e.Who+" "+e.State) }
	changed, err := Run(ctx, o)
	assert.Equal(t, []string{"developer todo", "pm todo", "qa todo", "researcher todo", "reviewer todo", "guppi todo",
		"developer creating", "developer made", "developer installing", "developer installed"}, events[:10])
	o.Event = nil
	require.NoError(t, err, out.String())
	assert.True(t, changed)
	require.Len(t, f.made, 6, "five personas and the dispatcher")
	assert.Equal(t, "pm-acme", f.made[1].Name)
	assert.Equal(t, Perms{"metadata": "read", "issues": "write", "pull_requests": "read", "contents": "read",
		"checks": "read", "statuses": "read"}, f.made[1].DefaultPermissions, "the PM's: github-pm and github-reply")
	assert.False(t, f.made[0].Public)
	assert.False(t, f.made[0].HookAttributes.Active)
	for _, s := range []string{"developer-acme", "guppi-acme"} {
		fi, err := os.Stat(filepath.Join(root, ".keys", s+".app.pem"))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), fi.Mode().Perm())
	}
	pf, _ := os.ReadFile(filepath.Join(root, "portfolios/oss.yaml"))
	assert.Contains(t, string(pf), `dispatcher_app: "Iv23guppi-acme"`)
	dev, _ := os.ReadFile(filepath.Join(root, "personas/developer/persona.yaml"))
	assert.Contains(t, string(dev), `email: "777+developer-acme[bot]@users.noreply.github.com"`)

	// The configuration it wrote still builds, and a second run creates nothing.
	rep, err := persona.Build(root, t.TempDir(), true, io.Discard)
	require.NoError(t, err)
	assert.Empty(t, rep.Errors)
	out.Reset()
	o.Dist = dist
	changed, err = Run(ctx, o)
	require.NoError(t, err)
	assert.False(t, changed)
	assert.Len(t, f.made, 6)
	assert.Contains(t, out.String(), "developer    install")
}

func TestSetupRefusesWrongState(t *testing.T) {
	s, err := Listen(0)
	require.NoError(t, err)
	defer func() { _ = s.Close() }()
	r, err := http.Get(s.Base() + "/callback?code=x&state=forged")
	require.NoError(t, err)
	_ = r.Body.Close()
	assert.Equal(t, 400, r.StatusCode)
}

func TestAppName(t *testing.T) {
	assert.Equal(t, "acme-naomi-bigcorp-bot", AppName("acme-", "naomi", "bigcorp", "-bot"))
	assert.NoError(t, checkAppName("naomi-acme"))
	assert.ErrorContains(t, checkAppName("avasarala-some-long-organization-name"), "GitHub takes at most 34")
	assert.ErrorContains(t, checkAppName("-naomi-acme"), "letters, digits and dashes")
	assert.ErrorContains(t, checkAppName("naomi_acme"), "letters, digits and dashes")
}
