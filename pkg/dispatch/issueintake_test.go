package dispatch

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/forgeapi"
	"github.com/ekristen/guppi/pkg/forgejo"
	"github.com/ekristen/guppi/pkg/policy"
)

// intakeForge is one repository's open issues, for intake.
type intakeForge struct {
	mu        sync.Mutex
	issues    map[int]forgeapi.Issue
	timelines map[int][]forgeapi.TimelineEvent
	added     []string
}

func (f *intakeForge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	send := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	p := r.URL.Path
	var n int
	switch {
	case r.Method == "GET" && p == "/orgs/lab/repos":
		send([]map[string]string{{"name": "aws-nuke"}, {"name": "ops"}})
	case r.Method == "GET" && p == "/repos/lab/aws-nuke/issues":
		var out []forgeapi.Issue
		if r.URL.Query().Get("page") == "1" {
			for _, k := range sortedInts(f.issues) {
				out = append(out, f.issues[k])
			}
		}
		send(out)
	case r.Method == "GET" && strings.HasSuffix(p, "/timeline"):
		_, _ = fmt.Sscanf(p, "/repos/lab/aws-nuke/issues/%d/timeline", &n)
		send(f.timelines[n])
	case r.Method == "POST" && strings.HasSuffix(p, "/labels"):
		_, _ = fmt.Sscanf(p, "/repos/lab/aws-nuke/issues/%d/labels", &n)
		var body struct{ Labels []string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		for _, l := range body.Labels {
			f.added = append(f.added, fmt.Sprintf("#%d+%s", n, l))
		}
		send(nil)
	case r.Method == "GET" && strings.HasPrefix(p, "/repos/lab/aws-nuke/issues/"):
		_, _ = fmt.Sscanf(p, "/repos/lab/aws-nuke/issues/%d", &n)
		send(f.issues[n])
	default:
		http.Error(w, "unexpected "+r.Method+" "+r.URL.String(), http.StatusTeapot)
	}
}

func sortedInts(m map[int]forgeapi.Issue) []int {
	var out []int
	for k := range m {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}

func newIntakeForge(now time.Time) *intakeForge {
	is := func(n int, by string, age time.Duration, labels ...string) forgeapi.Issue {
		iss := forgeapi.Issue{Number: n, Title: fmt.Sprintf("issue %d", n), State: "open",
			User: forgeapi.User{Login: by}, CreatedAt: now.Add(-age)}
		for i, l := range labels {
			iss.Labels = append(iss.Labels, forgeapi.Label{ID: int64(i + 1), Name: l})
		}
		return iss
	}
	return &intakeForge{issues: map[int]forgeapi.Issue{
		1: is(1, "alice", time.Hour),                        // new, trusted
		2: is(2, "stranger", time.Hour),                     // new, not trusted
		3: is(3, "stranger", 30*24*time.Hour),               // before since
		4: is(4, "alice", time.Hour, "status/backlog"),      // already in the pipeline
		5: is(5, PM, time.Hour),                             // a roster bot's
		6: is(6, "stranger", 2*time.Hour),                   // taken out by the operator
		7: is(7, "stranger", 3*time.Hour, "class/question"), // new, labeled but no status
	}, timelines: map[int][]forgeapi.TimelineEvent{
		6: {{Type: "label", Body: "", Label: &forgeapi.Label{Name: "status/triage"}, User: forgeapi.User{Login: "alice"}}},
	}}
}

func setupIntake(t *testing.T, f *intakeForge, intake string) *Dispatcher {
	t.Helper()
	d := setupFound(t, &foundForge{})
	srv := newServer(t, f)
	d.F.(*forgejo.Client).Base = srv
	require.NoError(t, os.WriteFile(filepath.Join(config.Root(), "portfolios", "lab.yaml"), policy.Wrap(
		"mode: on\nauthorize:\n  trusted_authors: [alice]\n"+intake), 0o600))
	return d
}

func TestIssueIntake(t *testing.T) {
	now := time.Now()
	since := now.Add(-7 * 24 * time.Hour).UTC().Format(time.RFC3339)
	ctx := context.Background()

	t.Run("label does nothing", func(t *testing.T) {
		f := newIntakeForge(now)
		d := setupIntake(t, f, "intake:\n  mode: label\n")
		in, err := d.IssueIntake(ctx, false)
		require.NoError(t, err)
		assert.Empty(t, in)
		assert.Empty(t, f.added)
	})

	t.Run("no intake key is label", func(t *testing.T) {
		f := newIntakeForge(now)
		d := setupIntake(t, f, "")
		in, err := d.IssueIntake(ctx, false)
		require.NoError(t, err)
		assert.Empty(t, in)
	})

	t.Run("trusted lets in trusted authors only", func(t *testing.T) {
		f := newIntakeForge(now)
		d := setupIntake(t, f, "intake:\n  mode: trusted\n  since: "+since+"\n")
		in, err := d.IssueIntake(ctx, false)
		require.NoError(t, err)
		assert.Equal(t, []string{"lab/aws-nuke#1"}, in)
		assert.Equal(t, []string{"#1+status/triage"}, f.added)
	})

	t.Run("all, up to the cap, counted across passes", func(t *testing.T) {
		f := newIntakeForge(now)
		d := setupIntake(t, f, "intake:\n  mode: all\n  max_per_day: 2\n  since: "+since+"\n")
		in, err := d.IssueIntake(ctx, false)
		require.NoError(t, err)
		assert.Equal(t, []string{"lab/aws-nuke#1", "lab/aws-nuke#2"}, in)

		// Next pass: the two are in status/triage now, and the cap is spent.
		iss := f.issues[1]
		iss.Labels = append(iss.Labels, forgeapi.Label{Name: "status/triage"})
		f.issues[1] = iss
		in, err = d.IssueIntake(ctx, false)
		require.NoError(t, err)
		assert.Empty(t, in, "#7 waits for the window")
	})

	t.Run("dry run writes nothing", func(t *testing.T) {
		f := newIntakeForge(now)
		d := setupIntake(t, f, "intake:\n  mode: all\n  max_per_day: 10\n  since: "+since+"\n")
		in, err := d.IssueIntake(ctx, true)
		require.NoError(t, err)
		assert.Equal(t, []string{"lab/aws-nuke#1", "lab/aws-nuke#2", "lab/aws-nuke#7"}, in)
		assert.Empty(t, f.added)
		n, err := intakeSince(now.Add(-time.Hour))
		require.NoError(t, err)
		assert.Zero(t, n)
	})

	t.Run("a bad intake is an error, not a flood", func(t *testing.T) {
		for _, bad := range []string{"intake:\n  mode: all\n  since: " + since + "\n", "intake:\n  mode: trusted\n",
			"intake:\n  mode: everything\n"} {
			f := newIntakeForge(now)
			d := setupIntake(t, f, bad)
			_, err := d.IssueIntake(ctx, false)
			assert.Error(t, err, bad)
			assert.Empty(t, f.added)
		}
	})
}

func TestIntakeResolveDate(t *testing.T) {
	mode, since, err := (&policy.Intake{Mode: "trusted", Since: "2026-12-14"}).Resolve()
	require.NoError(t, err)
	assert.Equal(t, "trusted", mode)
	assert.Equal(t, "2026-12-14T00:00:00Z", since.Format(time.RFC3339))
}

func newServer(t *testing.T, h http.Handler) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}
