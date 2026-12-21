package dispatch

import (
	"context"
	"encoding/json"
	"fmt"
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

	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/discobox"
	"github.com/ekristen/guppi/pkg/forgeapi"
	"github.com/ekristen/guppi/pkg/forgejo"
	"github.com/ekristen/guppi/pkg/policy"
	"github.com/ekristen/guppi/pkg/usage"
)

func TestFoundParent(t *testing.T) {
	o, r, n, ok := foundParent("\nFound by Mulder while working lab/aws-nuke#1107 (PR lab/aws-nuke#1108): http://x.\n\n## Today")
	assert.True(t, ok)
	assert.Equal(t, []any{"lab", "aws-nuke", 1107}, []any{o, r, n})

	_, _, _, ok = foundParent("Something else.\nFound by Mulder while working lab/aws-nuke#1")
	assert.False(t, ok, "only the body's first line counts")
}

// foundForge is a forge of many issues in lab/aws-nuke, for the found-bug chain.
type foundForge struct {
	mu        sync.Mutex
	issues    map[int]forgeapi.Issue
	authAt    map[int]time.Time // when auto/authorized was added
	prs       []forgeapi.PullRequest
	writes    []string
	searchArg string
	inbox     []forgeapi.Issue // lab/ops, the portfolio's inbox
}

func found(parent int) string {
	return fmt.Sprintf("Found by Mulder while working lab/aws-nuke#%d (PR lab/aws-nuke#%d): link.\n\n## Today\nx",
		parent, parent+1)
}

func (f *foundForge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	send := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	p := r.URL.Path
	var n int
	switch {
	case r.Method == "GET" && p == "/repos/issues/search":
		f.searchArg = r.URL.RawQuery
		var out []map[string]any
		if r.URL.Query().Get("page") == "1" {
			for num, at := range f.authAt {
				if !at.IsZero() {
					iss := f.issues[num]
					out = append(out, map[string]any{"number": num, "body": iss.Body,
						"repository": map[string]string{"name": "aws-nuke"}})
				}
			}
		}
		send(out)
	case r.Method == "GET" && strings.HasSuffix(p, "/timeline"):
		_, _ = fmt.Sscanf(p, "/repos/lab/aws-nuke/issues/%d/timeline", &n)
		var tl []forgeapi.TimelineEvent
		if at, ok := f.authAt[n]; ok {
			tl = append(tl, forgeapi.TimelineEvent{Type: "label", Body: "1",
				Label: &forgeapi.Label{Name: "auto/authorized"}, User: forgeapi.User{Login: PM}, CreatedAt: at})
		}
		send(tl)
	case r.Method == "GET" && p == "/repos/lab/ops/issues":
		send(f.inbox)
	case r.Method == "POST" && p == "/repos/lab/ops/issues":
		var in struct{ Title, Body string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		iss := forgeapi.Issue{Number: 900 + len(f.inbox), Title: in.Title, Body: in.Body, State: "open",
			User: forgeapi.User{Login: "guppi"}}
		f.inbox = append(f.inbox, iss)
		f.writes = append(f.writes, "create "+in.Title)
		w.WriteHeader(http.StatusCreated)
		send(iss)
	case r.Method == "GET" && p == "/repos/lab/aws-nuke/pulls":
		send(f.prs)
	case r.Method == "GET" && strings.HasPrefix(p, "/repos/lab/aws-nuke/issues/"):
		if _, err := fmt.Sscanf(p, "/repos/lab/aws-nuke/issues/%d", &n); err == nil {
			if iss, ok := f.issues[n]; ok {
				send(iss)
				return
			}
		}
		http.Error(w, "not found", http.StatusNotFound)
	default:
		f.writes = append(f.writes, r.Method+" "+p)
		http.Error(w, "unexpected "+r.Method+" "+r.URL.String(), http.StatusTeapot)
	}
}

func setupFound(t *testing.T, f *foundForge) *Dispatcher {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "portfolios"), 0o700))
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".keys"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "portfolios", "lab.yaml"), policy.Wrap("mode: on\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".keys", "forgejo-guppi-token"), []byte("t\n"), 0o600))
	require.NoError(t, config.SetRoot(root))
	config.SetCache(t.TempDir())
	t.Setenv("GUPPI_STATE", t.TempDir())
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	dc := &discobox.Client{R: noBoxes{}}
	d := &Dispatcher{F: forgejo.New(srv.URL, ""), D: dc, U: usage.New(dc), Out: &strings.Builder{},
		pollEvery: time.Millisecond}
	d.UsePortfolio(labPortfolio())
	return d
}

func issueWith(n int, body string, labels ...string) forgeapi.Issue {
	iss := forgeapi.Issue{Number: n, Body: body, State: "open"}
	for i, l := range labels {
		iss.Labels = append(iss.Labels, forgeapi.Label{ID: int64(i + 1), Name: l})
	}
	return iss
}

// chain: #10 is the operator's; #20 was found on it; #30 on #20; #40 on #30.
func chainForge() *foundForge {
	return &foundForge{issues: map[int]forgeapi.Issue{
		10: issueWith(10, "A bug the operator filed."),
		20: issueWith(20, found(10), "status/implement", "auto/authorized", "class/bug"),
		30: issueWith(30, found(20), "status/implement", "auto/authorized", "class/bug"),
		40: issueWith(40, found(30)),
	}, authAt: map[int]time.Time{}}
}

func TestFoundChain(t *testing.T) {
	f := chainForge()
	d := setupFound(t, f)
	ctx := context.Background()
	for n, want := range map[int]int{10: 0, 20: 1, 30: 2, 40: 3} {
		it, err := d.Load(ctx, "aws-nuke", n)
		require.NoError(t, err)
		depth, chain, err := it.FoundChain()
		require.NoError(t, err)
		assert.Equal(t, want, depth, "#%d", n)
		assert.Len(t, chain, want)
	}

	// A parent that's gone still counts, and ends the chain.
	f.issues[50] = issueWith(50, found(999))
	it, err := d.Load(ctx, "aws-nuke", 50)
	require.NoError(t, err)
	depth, chain, err := it.FoundChain()
	require.NoError(t, err)
	assert.Equal(t, 1, depth)
	assert.Equal(t, []string{"lab/aws-nuke#999"}, chain)

	// A loop ends where it repeats.
	f.issues[60] = issueWith(60, found(61))
	f.issues[61] = issueWith(61, found(60))
	it, err = d.Load(ctx, "aws-nuke", 60)
	require.NoError(t, err)
	depth, _, err = it.FoundChain()
	require.NoError(t, err)
	assert.Equal(t, 2, depth)
}

func TestFoundOverLimit(t *testing.T) {
	fb := &policy.FoundBugs{MaxDepth: 1, MaxPerDay: 2}
	ctx := context.Background()

	t.Run("depth 1 starts", func(t *testing.T) {
		d := setupFound(t, chainForge())
		it, err := d.Load(ctx, "aws-nuke", 20)
		require.NoError(t, err)
		why, err := it.FoundOverLimit(fb)
		require.NoError(t, err)
		assert.Empty(t, why)
	})

	t.Run("depth 2 waits", func(t *testing.T) {
		d := setupFound(t, chainForge())
		it, err := d.Load(ctx, "aws-nuke", 30)
		require.NoError(t, err)
		why, err := it.FoundOverLimit(fb)
		require.NoError(t, err)
		assert.Contains(t, why, "depth 2")
		assert.Contains(t, why, "lab/aws-nuke#20 ← lab/aws-nuke#10")
	})

	t.Run("no limit in the policy", func(t *testing.T) {
		d := setupFound(t, chainForge())
		it, err := d.Load(ctx, "aws-nuke", 30)
		require.NoError(t, err)
		why, err := it.FoundOverLimit(nil)
		require.NoError(t, err)
		assert.Empty(t, why)
	})

	t.Run("a send-back is not a new start", func(t *testing.T) {
		f := chainForge()
		f.prs = []forgeapi.PullRequest{{Number: 31, State: "open", Body: "Closes lab/aws-nuke#30"}}
		d := setupFound(t, f)
		it, err := d.Load(ctx, "aws-nuke", 30)
		require.NoError(t, err)
		why, err := it.FoundOverLimit(fb)
		require.NoError(t, err)
		assert.Empty(t, why)
	})

	t.Run("the daily cap counts others in the last 24h", func(t *testing.T) {
		f := chainForge()
		now := time.Now()
		f.issues[70] = issueWith(70, found(10))
		f.issues[71] = issueWith(71, found(10))
		f.issues[72] = issueWith(72, found(10))
		f.issues[80] = issueWith(80, "Not a found bug.")
		f.authAt[20] = now.Add(-time.Minute) // itself: not counted
		f.authAt[70] = now.Add(-2 * time.Hour)
		f.authAt[72] = now.Add(-25 * time.Hour) // outside the window
		f.authAt[80] = now.Add(-time.Hour)      // not a found bug
		d := setupFound(t, f)
		it, err := d.Load(ctx, "aws-nuke", 20)
		require.NoError(t, err)
		why, err := it.FoundOverLimit(fb)
		require.NoError(t, err)
		assert.Empty(t, why, "one other in the window, cap 2")
		assert.Contains(t, f.searchArg, "labels=auto%2Fauthorized")

		f.authAt[71] = now.Add(-3 * time.Hour)
		why, err = it.FoundOverLimit(fb)
		require.NoError(t, err)
		assert.Contains(t, why, "2 other found bugs")
	})
}

func TestFoundFacts(t *testing.T) {
	d := setupFound(t, chainForge())
	ctx := context.Background()
	fb := &policy.FoundBugs{MaxDepth: 1, MaxPerDay: 6}

	it, err := d.Load(ctx, "aws-nuke", 30)
	require.NoError(t, err)
	facts, err := it.FoundFacts(fb)
	require.NoError(t, err)
	assert.Contains(t, facts, "chain depth 2")
	assert.Contains(t, facts, "max_depth 1")
	assert.Contains(t, facts, "last 24h: 0, max_per_day 6")

	it, err = d.Load(ctx, "aws-nuke", 10)
	require.NoError(t, err)
	facts, err = it.FoundFacts(fb)
	require.NoError(t, err)
	assert.Empty(t, facts, "not a found bug")
}
