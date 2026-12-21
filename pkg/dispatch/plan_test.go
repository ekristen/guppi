package dispatch

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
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

// fakeForge is just enough of Forgejo for one item and its one PR.
type fakeForge struct {
	mu       sync.Mutex
	labels   map[string]int64 // the issue's labels
	ids      map[string]int64
	timeline []forgeapi.TimelineEvent
	issueCs  []forgeapi.Comment
	prCs     []forgeapi.Comment
	reviews  []forgeapi.Review
	writes   []string
	nextID   int64
	found    []forgeapi.Found // what /repos/issues/search finds, by label and text
	// ext makes #5 guppi's tracking issue for PR #6, an outside PR by ext.User.
	ext        *forgeapi.PullRequest
	prTimeline []forgeapi.TimelineEvent
}

// pr is the item's one PR, #6: the developer's, or the outside PR ext.
func (f *fakeForge) pr() forgeapi.PullRequest {
	if f.ext != nil {
		return *f.ext
	}
	return forgeapi.PullRequest{Number: 6, State: "open", Body: "Closes lab/aws-nuke#5", User: forgeapi.User{Login: Dev},
		Head: forgeapi.Ref{SHA: "abcdef1234567890"}, Base: forgeapi.Ref{Ref: "main"}}
}

const t0 = "2026-12-11T10:00:00-07:00"

func newFake() *fakeForge {
	f := &fakeForge{labels: map[string]int64{}, ids: map[string]int64{}, nextID: 100}
	return f
}

func (f *fakeForge) setStatus(name, at string) {
	by := Guppi
	f.addLabel(name)
	ts, _ := time.Parse(time.RFC3339, at)
	f.timeline = append(f.timeline, forgeapi.TimelineEvent{Type: "label", Body: "1", Label: &forgeapi.Label{Name: name},
		User: forgeapi.User{Login: by}, CreatedAt: ts})
}

func (f *fakeForge) addLabel(name string) {
	if _, ok := f.ids[name]; !ok {
		f.nextID++
		f.ids[name] = f.nextID
	}
	f.labels[name] = f.ids[name]
}

func at(s string) time.Time { t, _ := time.Parse(time.RFC3339, s); return t }

func (f *fakeForge) issue() forgeapi.Issue {
	iss := forgeapi.Issue{Number: 5, Title: "a bug", State: "open", User: forgeapi.User{Login: "alice"}}
	if f.ext != nil {
		iss.Title, iss.User = ExtTitle+"lab/aws-nuke#6 by "+f.ext.User.Login, forgeapi.User{Login: Guppi}
		iss.Body = "Tracks lab/aws-nuke#6, opened by " + f.ext.User.Login + "."
	}
	for n, id := range f.labels {
		iss.Labels = append(iss.Labels, forgeapi.Label{ID: id, Name: n})
	}
	return iss
}

func (f *fakeForge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := strings.TrimPrefix(r.URL.Path, "/repos/lab/aws-nuke")
	send := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	switch {
	case r.Method == "GET" && p == "/issues/5":
		send(f.issue())
	case r.Method == "GET" && r.URL.Path == "/repos/issues/search":
		send(f.search(r.URL.Query()))
	case r.Method == "GET" && p == "/issues/5/timeline":
		send(f.timeline)
	case r.Method == "GET" && p == "/issues/5/comments":
		send(f.issueCs)
	case r.Method == "GET" && p == "/issues/6/comments":
		send(f.prCs)
	case r.Method == "GET" && p == "/pulls" && r.URL.Query().Get("state") == "open":
		send([]forgeapi.PullRequest{f.pr()})
	case r.Method == "GET" && p == "/branches/main":
		send(map[string]any{"commit": map[string]string{"id": "0123456789abcdef0123456789abcdef01234567"}})
	case r.Method == "GET" && p == "/issues/6/timeline":
		send(f.prTimeline)
	case r.Method == "GET" && p == "/pulls":
		send([]forgeapi.PullRequest{})
	case r.Method == "GET" && p == "/pulls/6/reviews":
		send(append([]forgeapi.Review{}, f.reviews...))
	case r.Method == "GET" && p == "/pulls/6":
		send(f.pr())
	case r.Method == "POST" && p == "/issues/5/labels":
		var body struct{ Labels []string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		for _, l := range body.Labels {
			f.addLabel(l)
			f.writes = append(f.writes, "+"+l)
		}
		send(nil)
	case r.Method == "DELETE" && strings.HasPrefix(p, "/issues/5/labels/"):
		for n, id := range f.labels {
			if p == fmt.Sprintf("/issues/5/labels/%d", id) {
				delete(f.labels, n)
				f.writes = append(f.writes, "-"+n)
			}
		}
		w.WriteHeader(http.StatusNoContent)
	case r.Method == "POST" && p == "/issues/5/comments":
		b, _ := io.ReadAll(r.Body)
		var body struct{ Body string }
		_ = json.Unmarshal(b, &body)
		f.writes = append(f.writes, "comment:"+forgeapi.FirstLine(body.Body))
		send(forgeapi.Comment{Body: body.Body})
	default:
		http.Error(w, "unexpected "+r.Method+" "+r.URL.String(), http.StatusTeapot)
	}
}

// search is the fake's /repos/issues/search: page 1 holds every match.
func (f *fakeForge) search(q url.Values) []map[string]any {
	out := []map[string]any{}
	if q.Get("page") != "" && q.Get("page") != "1" {
		return out
	}
	for i := range f.found {
		x := &f.found[i]
		if l := q.Get("labels"); l != "" && !x.LabelNames()[l] {
			continue
		}
		if t := q.Get("q"); t != "" && !strings.Contains(x.Body, t) {
			continue
		}
		state := x.State
		if state == "" {
			state = "open"
		}
		if (q.Get("state") == "" || q.Get("state") == "open") && state != "open" {
			continue
		}
		out = append(out, map[string]any{"number": x.Number, "body": x.Body, "state": state, "labels": x.Labels,
			"repository": map[string]string{"name": x.Repo}})
	}
	return out
}

type noBoxes struct{}

func (noBoxes) Run(_ context.Context, args ...string) ([]byte, error) {
	if len(args) > 0 && args[0] == "ls" {
		return []byte(`{"sandboxes":[]}`), nil
	}
	return nil, fmt.Errorf("unexpected discobox %v", args)
}

func setupLab(t *testing.T, f *fakeForge) *Dispatcher {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "portfolios"), 0o700))
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".keys"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "portfolios", "lab.yaml"),
		policy.Wrap("mode: on\npaused: false\nhuman_reviewer: alice\nsend_backs:\n  max_rounds: 3\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".keys", "forgejo-guppi-token"), []byte("t\n"), 0o600))
	require.NoError(t, config.SetRoot(root))
	config.SetCache(t.TempDir())
	t.Setenv("GUPPI_STATE", t.TempDir())
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	dc := &discobox.Client{R: noBoxes{}}
	d := &Dispatcher{F: forgejo.New(srv.URL, ""), D: dc, U: usage.New(dc), Out: io.Discard,
		pollEvery: time.Millisecond}
	d.UsePortfolio(labPortfolio())
	return d
}

func TestPlanTranscribesClear(t *testing.T) {
	f := newFake()
	f.setStatus("status/review", t0)
	f.prCs = []forgeapi.Comment{{ID: 1, User: forgeapi.User{Login: Review}, Body: "**Review: CLEAR**\nReviewed `abcdef1`",
		CreatedAt: at("2026-12-11T10:05:00-07:00")}}
	d := setupLab(t, f)
	it, err := d.Load(context.Background(), "aws-nuke", 5)
	require.NoError(t, err)
	rc, err := it.Plan(false)
	require.NoError(t, err)
	assert.Equal(t, 0, rc)
	assert.Equal(t, []string{"+status/qa", "-status/review"}, f.writes)
	assert.Equal(t, "status/qa", it.Status)
}

func TestPlanIgnoresVerdictFromBeforeTheStatus(t *testing.T) {
	f := newFake()
	f.setStatus("status/review", t0)
	f.prCs = []forgeapi.Comment{{ID: 1, User: forgeapi.User{Login: Review}, Body: "**Review: CLEAR**",
		CreatedAt: at("2026-12-11T09:00:00-07:00")}}
	d := setupLab(t, f)
	it, err := d.Load(context.Background(), "aws-nuke", 5)
	require.NoError(t, err)
	rc, err := it.Plan(false)
	require.NoError(t, err)
	assert.Equal(t, 0, rc)
	assert.Empty(t, f.writes)
	assert.Contains(t, strings.Join(it.Lines, "\n"), "waiting on the stage")
}

func TestPlanSendBackCap(t *testing.T) {
	f := newFake()
	f.setStatus("status/review", t0)
	for i := 0; i < 3; i++ {
		f.prCs = append(f.prCs, forgeapi.Comment{ID: int64(i + 1), User: forgeapi.User{Login: Review},
			Body: "**Review: BLOCKING (1)**", CreatedAt: at("2026-12-11T09:00:00-07:00")})
	}
	f.prCs = append(f.prCs, forgeapi.Comment{ID: 9, User: forgeapi.User{Login: Review}, Body: "**Review: BLOCKING (2)**",
		CreatedAt: at("2026-12-11T10:05:00-07:00")})
	d := setupLab(t, f)
	it, err := d.Load(context.Background(), "aws-nuke", 5)
	require.NoError(t, err)
	_, err = it.Plan(false)
	require.NoError(t, err)
	assert.Equal(t, []string{"+status/backlog", "+needs/decision", "-status/review",
		"comment:Send-back cap reached: 3 of 3. Further rounds are not authorized. Escalating to @alice. — " + Sign}, f.writes)
}

func TestPlanOutOfOrderNeedsKhan(t *testing.T) {
	f := newFake()
	f.setStatus("status/qa", t0)
	f.prCs = []forgeapi.Comment{{ID: 1, User: forgeapi.User{Login: Review}, Body: "**Review: CLEAR**",
		CreatedAt: at("2026-12-11T10:05:00-07:00")}}
	d := setupLab(t, f)
	// Khan's launch line names the commit main is at.
	it, err := d.Load(context.Background(), "aws-nuke", 5)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(config.Root(), "portfolios", "lab.yaml"),
		policy.Wrap("mode: on\nhuman_reviewer: alice\ncheckouts: clone\n"), 0o600))
	rc, err := it.Plan(true)
	require.NoError(t, err)
	assert.Equal(t, 2, rc)
	assert.Equal(t, "out-of-order", it.KhanKey)
	assert.Empty(t, f.writes)
}
