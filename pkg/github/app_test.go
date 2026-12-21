package github

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeApps answers GitHub's App endpoints: the App is installed on the user
// ekristen (id 7) and the org initech (id 9). Each JWT is checked against the
// key, and each call is recorded as "METHOD path".
type fakeApps struct {
	t     *testing.T
	pub   *rsa.PublicKey
	iss   string
	exp   time.Time
	mu    sync.Mutex
	calls []string
	// perms is what the installation grants (its GET says so); bodies are the
	// token requests' bodies; revoked are the tokens DELETEd.
	perms   string
	bodies  []string
	revoked []string
}

func (f *fakeApps) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	if r.Body != nil {
		if b, _ := io.ReadAll(r.Body); len(b) > 0 {
			f.bodies = append(f.bodies, string(b))
		}
	}
	f.mu.Unlock()
	if r.Method+" "+r.URL.Path == "DELETE /installation/token" { // as the token, not the App
		f.mu.Lock()
		f.revoked = append(f.revoked, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	jwt := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		http.Error(w, `{"message":"no JWT"}`, http.StatusUnauthorized)
		return
	}
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	claims, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var c struct {
		Iss      string `json:"iss"`
		Iat, Exp int64
	}
	_ = json.Unmarshal(claims, &c)
	if rsa.VerifyPKCS1v15(f.pub, crypto.SHA256, sum[:], sig) != nil || c.Iss != f.iss || c.Exp-c.Iat > 600 {
		http.Error(w, `{"message":"bad JWT"}`, http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch r.Method + " " + r.URL.Path {
	case "GET /users/ekristen/installation":
		perms := f.perms
		if perms == "" {
			perms = "{}"
		}
		_, _ = fmt.Fprintf(w, `{"id":7,"permissions":%s}`, perms)
	case "GET /orgs/initech/installation", "GET /repos/ekristen/libnuke/installation":
		_, _ = w.Write([]byte(`{"id":9}`))
	case "POST /app/installations/7/access_tokens", "POST /app/installations/9/access_tokens":
		id := strings.Split(r.URL.Path, "/")[3]
		f.mu.Lock()
		n := len(f.calls)
		f.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"token":"ghs_%s_%d","expires_at":%q}`, id, n, f.exp.Format(time.RFC3339))
	default:
		http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
	}
}

func (f *fakeApps) took() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.calls
	f.calls = nil
	return out
}

func writeKey(t *testing.T, dir string, mode os.FileMode) (string, *rsa.PrivateKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	path := filepath.Join(dir, "guppi-ekristen-dev.app.pem")
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	require.NoError(t, os.WriteFile(path, pemBytes, mode))
	require.NoError(t, os.Chmod(path, mode))
	return path, key
}

func TestMinter(t *testing.T) {
	path, key := writeKey(t, t.TempDir(), 0o600)
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	f := &fakeApps{t: t, pub: &key.PublicKey, iss: "Iv23guppi", exp: now.Add(time.Hour)}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	m := &Minter{API: srv.URL, Now: func() time.Time { return now },
		Apps: map[string]App{"guppi": {Issuer: "Iv23guppi", Key: path}}}

	tok, err := m.Token(ctx, "guppi", "ekristen")
	require.NoError(t, err)
	assert.Equal(t, "ghs_7_2", tok)
	assert.Equal(t, []string{"GET /users/ekristen/installation", "POST /app/installations/7/access_tokens"}, f.took())

	// Kept while it is good for more than five minutes.
	now = now.Add(50 * time.Minute)
	tok, err = m.Token(ctx, "guppi", "ekristen")
	require.NoError(t, err)
	assert.Equal(t, "ghs_7_2", tok)
	assert.Empty(t, f.took())

	// Renewed inside the last five; the installation is known.
	now = now.Add(6 * time.Minute)
	f.exp = now.Add(time.Hour)
	tok, err = m.Token(ctx, "guppi", "ekristen")
	require.NoError(t, err)
	assert.Equal(t, "ghs_7_1", tok)
	assert.Equal(t, []string{"POST /app/installations/7/access_tokens"}, f.took())

	// An organization: the user lookup misses, the org's answers; its own token.
	tok, err = m.Token(ctx, "guppi", "initech")
	require.NoError(t, err)
	assert.Equal(t, "ghs_9_3", tok)
	assert.Equal(t, []string{"GET /users/initech/installation", "GET /orgs/initech/installation",
		"POST /app/installations/9/access_tokens"}, f.took())

	// Not installed there: an error that says so, and no token.
	_, err = m.Token(ctx, "guppi", "stranger")
	require.ErrorContains(t, err, "guppi's App token for stranger: the App is not installed on stranger")

	// A reload that changes guppi's App forgets its tokens; one that doesn't, keeps them.
	f.took()
	m.Use(srv.URL, map[string]App{"guppi": {Issuer: "Iv23guppi", Key: path}})
	_, err = m.Token(ctx, "guppi", "ekristen")
	require.NoError(t, err)
	assert.Empty(t, f.took())
	m.Use(srv.URL, map[string]App{"guppi": {Issuer: "Iv23other", Key: path}})
	_, err = m.Token(ctx, "guppi", "ekristen")
	require.ErrorContains(t, err, "401")
}

func TestMinterRefusesAnOpenKey(t *testing.T) {
	path, _ := writeKey(t, t.TempDir(), 0o644)
	m := &Minter{API: "http://127.0.0.1:1", Apps: map[string]App{"guppi": {Issuer: "x", Key: path}}}
	_, err := m.Token(ctx, "guppi", "ekristen")
	require.ErrorContains(t, err, "readable by group or others")
}

func TestMinterWithoutAnAppReadsTheTokenFile(t *testing.T) {
	m := &Minter{Apps: map[string]App{}}
	_, err := m.Token(ctx, "nobody-here", "ekristen")
	require.ErrorContains(t, err, "github-nobody-here-token")
}

func TestAppKey(t *testing.T) {
	k := AppKey("guppi-ekristen-dev[bot]")
	assert.Equal(t, "guppi-ekristen-dev.app.pem", filepath.Base(k))
	assert.Equal(t, ".keys", filepath.Base(filepath.Dir(k)))
}

// An installation on the owner may leave a repository out; Reaches asks GitHub.
func TestMinterReaches(t *testing.T) {
	path, key := writeKey(t, t.TempDir(), 0o600)
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	f := &fakeApps{t: t, pub: &key.PublicKey, iss: "Iv23mulder", exp: now.Add(time.Hour)}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	m := &Minter{API: srv.URL, Now: func() time.Time { return now },
		Apps: map[string]App{"mulder": {Issuer: "Iv23mulder", Key: path}}}

	require.NoError(t, m.Reaches(ctx, "mulder", "ekristen", "libnuke"))
	err := m.Reaches(ctx, "mulder", "ekristen", "aws-nuke")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "mulder's App is not installed on ekristen/aws-nuke")
	assert.Equal(t, []string{"GET /repos/ekristen/libnuke/installation", "GET /repos/ekristen/aws-nuke/installation"}, f.took())
	require.Error(t, m.Reaches(ctx, "bob", "ekristen", "libnuke"))
}

// guppi's everyday token asks for what its installation grants with contents at
// read; a merge's token is for one repository's contents, and is revoked after.
func TestMinterReadContentsAndScoped(t *testing.T) {
	path, key := writeKey(t, t.TempDir(), 0o600)
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	f := &fakeApps{t: t, pub: &key.PublicKey, iss: "Iv23guppi", exp: now.Add(time.Hour),
		perms: `{"contents":"write","issues":"write","pull_requests":"write","metadata":"read"}`}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	m := &Minter{API: srv.URL, Now: func() time.Time { return now },
		Apps: map[string]App{"guppi": {Issuer: "Iv23guppi", Key: path, ReadContents: true}}}

	_, err := m.Token(ctx, "guppi", "ekristen")
	require.NoError(t, err)
	require.Len(t, f.bodies, 1)
	assert.JSONEq(t, `{"permissions":{"contents":"read","issues":"write","pull_requests":"write","metadata":"read"}}`, f.bodies[0])

	tok, err := m.Scoped(ctx, "guppi", "ekristen", "libnuke", map[string]string{"contents": "write"})
	require.NoError(t, err)
	require.Len(t, f.bodies, 2)
	assert.JSONEq(t, `{"repositories":["libnuke"],"permissions":{"contents":"write"}}`, f.bodies[1])
	require.NoError(t, m.Revoke(ctx, tok))
	assert.Equal(t, []string{tok}, f.revoked)
	_ = f.took()

	// Without ReadContents (a persona's App), the token is the installation's whole grant.
	f.bodies = nil
	m.Use(srv.URL, map[string]App{"bob": {Issuer: "Iv23guppi", Key: path}})
	_, err = m.Token(ctx, "bob", "ekristen")
	require.NoError(t, err)
	require.Len(t, f.bodies, 1)
	assert.Equal(t, "null", strings.TrimSpace(f.bodies[0]), "no options: no narrowing")
}
