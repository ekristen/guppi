package setupweb

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/setupgh"
)

func TestSetupPage(t *testing.T) {
	root := t.TempDir()
	opened := make(chan string, 1)
	release := make(chan struct{})
	var gotDry bool
	cfg := Config{Root: root, Gitignore: ".keys/\n", Out: io.Discard, Open: func(u string) { opened <- u },
		Build: func(w io.Writer) (bool, error) { _, _ = io.WriteString(w, "0 errors, 0 warnings\n"); return true, nil },
		SetupGitHub: func(_ context.Context, r Run) error {
			gotDry = r.Dry
			r.Event(setupgh.Event{Who: "naomi", App: "naomi-acme", State: "todo", Perms: "contents=write"})
			_, _ = io.WriteString(r.Out, "naomi    create   App naomi-acme\n")
			r.Event(setupgh.Event{Who: "naomi", App: "naomi-acme", State: "installing"})
			r.Open("https://github.example/apps/naomi-acme/installations/new")
			<-release
			r.Event(setupgh.Event{Who: "naomi", App: "naomi-acme", State: "installed"})
			return nil
		}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	served := make(chan error, 1)
	go func() { served <- Serve(ctx, cfg) }()
	link := <-opened
	u, err := url.Parse(link)
	require.NoError(t, err)
	tok := u.Query().Get("t")
	base := u.Scheme + "://" + u.Host

	get := func(path string) (int, string) {
		r, err := http.Get(base + path)
		require.NoError(t, err)
		defer func() { _ = r.Body.Close() }()
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(b)
	}
	post := func(path string, v url.Values) map[string]any {
		v.Set("t", tok)
		r, err := http.PostForm(base+path, v)
		require.NoError(t, err)
		defer func() { _ = r.Body.Close() }()
		var out map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&out))
		return out
	}
	status := func() map[string]any {
		_, b := get("/status?t=" + tok)
		var st map[string]any
		require.NoError(t, json.Unmarshal([]byte(b), &st))
		return st
	}

	code, _ := get("/")
	assert.Equal(t, 403, code, "no token, no page")
	code, body := get("/?t=" + tok)
	require.Equal(t, 200, code)
	assert.Contains(t, body, `"ID":"expanse"`, "the casts are in the page's data")

	// A bad answer comes back with the reason, and nothing is written.
	r := post("/write", url.Values{"forge": {"github"}, "operator": {"alice"}})
	assert.Contains(t, r["errors"], "owner: the organization or user whose repositories guppi works (required)")
	assert.NoFileExists(t, filepath.Join(root, "portfolios", "oss.yaml"))
	r = post("/write", url.Values{"forge": {"forgejo"}, "owner": {"acme"}, "operator": {"alice"}})
	assert.Contains(t, r["errors"], "forge: the Forgejo's host name (forge.example.com)")

	r = post("/write", url.Values{"forge": {"github"}, "owner": {"acme"}, "operator": {"@acme/leads"},
		"approvers": {"alice, carol"}, "name": {"the leads"}, "voice": {"No preamble."}, "cast": {"expanse"},
		"commit": {"off"}})
	assert.Equal(t, true, r["ok"])
	pf, err := os.ReadFile(filepath.Join(root, "portfolios", "oss.yaml"))
	require.NoError(t, err)
	assert.Contains(t, string(pf), "approvers: [alice, carol]")
	assert.Contains(t, string(pf), "implement: {persona: naomi}")
	op, _ := os.ReadFile(filepath.Join(root, "personas", "_shared", "operator.local.md"))
	assert.Contains(t, string(op), "The operator is the leads (@acme/leads)")
	assert.NoDirExists(t, filepath.Join(root, ".git"), "commit off")
	_, body = get("/?t=" + tok)
	assert.Contains(t, body, `"written":{"Portfolio":"oss"`)

	assert.Equal(t, true, post("/apps", url.Values{"dry": {"1"}})["ok"])
	require.Eventually(t, func() bool { return status()["link"] != nil }, 5*time.Second, 20*time.Millisecond)
	st := status()
	assert.Equal(t, "Install naomi-acme on GitHub", st["label"])
	apps := st["apps"].([]any)
	require.Len(t, apps, 1)
	assert.Equal(t, "installing", apps[0].(map[string]any)["State"])
	assert.Equal(t, "contents=write", apps[0].(map[string]any)["Perms"], "kept from the first event")
	assert.True(t, gotDry)
	close(release)
	require.Eventually(t, func() bool { return status()["running"] == false }, 5*time.Second, 20*time.Millisecond)
	assert.Nil(t, status()["link"], "installed: nothing to open")

	// A forward's localhost on another port is fine; another name is refused (DNS rebinding).
	for h, want := range map[string]int{"localhost:9999": 200, "127.0.0.1:1": 200, "[::1]:8765": 200, "evil.example": 403} {
		req, _ := http.NewRequest("GET", base+"/?t="+tok, nil)
		req.Host = h
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		_ = resp.Body.Close()
		assert.Equal(t, want, resp.StatusCode, h)
	}

	assert.Equal(t, true, post("/done", url.Values{})["ok"])
	select {
	case err := <-served:
		assert.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("Serve didn't stop after done")
	}
}

// Change answers: what the write wrote is taken back, the answers come back to
// the page, and once an App is made it refuses.
func TestChangeAnswers(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "notes.txt"), []byte("mine"), 0o644))
	opened := make(chan string, 1)
	cfg := Config{Root: root, Gitignore: ".keys/\n", Out: io.Discard, Open: func(u string) { opened <- u },
		Build: func(io.Writer) (bool, error) { return true, nil },
		SetupGitHub: func(_ context.Context, r Run) error {
			r.Event(setupgh.Event{Who: "pm", App: "pm-acme", State: "made"})
			return nil
		}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = Serve(ctx, cfg) }()
	u, _ := url.Parse(<-opened)
	tok, base := u.Query().Get("t"), u.Scheme+"://"+u.Host
	post := func(path string, v url.Values) map[string]any {
		v.Set("t", tok)
		r, err := http.PostForm(base+path, v)
		require.NoError(t, err)
		defer func() { _ = r.Body.Close() }()
		var out map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&out))
		return out
	}
	page := func() string {
		r, err := http.Get(base + "/?t=" + tok)
		require.NoError(t, err)
		defer func() { _ = r.Body.Close() }()
		b, _ := io.ReadAll(r.Body)
		return string(b)
	}

	r := post("/write", url.Values{"owner": {"acme"}, "operator": {"@alice"}, "approvers": {"alice"}, "max_in_flight": {"lots"}})
	assert.Contains(t, r["errors"], `max in flight "lots": a number`)
	r = post("/write", url.Values{"owner": {"acme"}, "operator": {"@alice"}, "approvers": {"alice"}, "policy": {"yolo"}})
	assert.Contains(t, r["errors"].([]any)[0], `policy "yolo"`)
	r = post("/write", url.Values{"owner": {"acme"}, "operator": {"@alice"}, "approvers": {"alice"}, "kind": {"secret"}})
	assert.Contains(t, r["errors"].([]any)[0], `kind "secret"`)
	require.Equal(t, true, post("/write", url.Values{"owner": {"acme"}, "operator": {"@alice"}, "approvers": {"alice"},
		"cast": {"firefly"}, "policy": {"hands-off"}, "intake": {"all"}, "intake_per_day": {"4"}, "intake_since": {"2026-12-01"},
		"max_in_flight": {"3"}, "merge_method": {"rebase"}, "protected": {".github/**\n\n go.mod \n"},
		"kind": {"public"}, "community": {"auto"}, "community_since": {"2026-12-21"},
		"community_ignore": {"renovate[bot], bot-y[bot]"}})["ok"])
	pf, err := os.ReadFile(filepath.Join(root, "portfolios", "oss.yaml"))
	require.NoError(t, err)
	for _, want := range []string{"mode: on", "max_in_flight: 3", `intake: {mode: all, since: "2026-12-01", max_per_day: 4}`,
		"merge: {enabled: true, method: rebase, require_checks: true, authors: [kaylee]}",
		`community: {mode: auto, since: "2026-12-21", ignore: ["renovate[bot]", "bot-y[bot]"]}`,
		"protected_paths:\n    - \".github/**\"\n    - \"go.mod\"\n"} {
		assert.Contains(t, string(pf), want)
	}
	assert.DirExists(t, filepath.Join(root, ".git"))
	assert.FileExists(t, filepath.Join(root, "personas", "kaylee", "identity.md"))

	require.Equal(t, true, post("/unwrite", url.Values{})["ok"])
	entries, _ := os.ReadDir(root)
	var left []string
	for _, e := range entries {
		left = append(left, e.Name())
	}
	assert.Equal(t, []string{"notes.txt"}, left, "only what was there before")
	body := page()
	assert.Contains(t, body, `"answers":{`)
	assert.Contains(t, body, `"cast":"firefly"`)
	assert.NotContains(t, body, `"written":`)

	// Written again, an App made: no taking it back.
	require.Equal(t, true, post("/write", url.Values{"owner": {"acme"}, "operator": {"@alice"}, "approvers": {"alice"}})["ok"])
	require.Equal(t, true, post("/apps", url.Values{})["ok"])
	require.Eventually(t, func() bool {
		r := post("/unwrite", url.Values{})
		return r["errors"] != nil && strings.Contains(r["errors"].([]any)[0].(string), "an App was made")
	}, 5*time.Second, 20*time.Millisecond)
	assert.FileExists(t, filepath.Join(root, "portfolios", "oss.yaml"))
}

func TestDiscoboxCheck(t *testing.T) {
	for _, tc := range []struct {
		check func(context.Context) error
		want  string
	}{
		{nil, `"unchecked":true`},
		{func(context.Context) error { return nil }, `{"ok":true}`},
		{func(context.Context) error { return errors.New("discobox: not running") }, `"error":"discobox: not running"`},
	} {
		opened := make(chan string, 1)
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			_ = Serve(ctx, Config{Root: t.TempDir(), Out: io.Discard, Open: func(u string) { opened <- u }, Discobox: tc.check,
				Build: func(io.Writer) (bool, error) { return true, nil }})
		}()
		u, _ := url.Parse(<-opened)
		r, err := http.Get(u.Scheme + "://" + u.Host + "/discobox?t=" + u.Query().Get("t"))
		require.NoError(t, err)
		b, _ := io.ReadAll(r.Body)
		_ = r.Body.Close()
		assert.Contains(t, string(b), tc.want)
		cancel()
	}
}
