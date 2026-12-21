package github

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/forgeapi"
)

// fakeGitHub answers the GitHub API paths the client calls, and records each
// request as "METHOD path?query as WHO" (WHO from the token).
type fakeGitHub struct {
	mu     sync.Mutex
	calls  []string
	bodies map[string]string // "METHOD path" -> the request body
	routes map[string]any    // "METHOD path" -> the JSON answer
	status map[string]int    // "METHOD path" -> a non-200 status
	links  map[string]string // "METHOD path?query" -> a Link header (pagination)
}

func newFake() *fakeGitHub {
	return &fakeGitHub{bodies: map[string]string{}, routes: map[string]any{}, status: map[string]int{},
		links: map[string]string{}}
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	who := strings.TrimPrefix(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "token-")
	key := r.Method + " " + r.URL.Path
	call := key
	if r.URL.RawQuery != "" {
		call += "?" + r.URL.RawQuery
	}
	f.calls = append(f.calls, call+" as "+who)
	b, _ := io.ReadAll(r.Body)
	f.bodies[key] = strings.TrimSpace(string(b))
	if l, ok := f.links[call]; ok {
		w.Header().Set("Link", l)
	}
	w.Header().Set("Content-Type", "application/json")
	if code, ok := f.status[key]; ok {
		w.WriteHeader(code)
		_, _ = fmt.Fprintf(w, `{"message":"refused %d"}`, code)
		return
	}
	v, ok := f.routes[key]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"Not Found"}`))
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}

func setup(t *testing.T) (*Client, *fakeGitHub) {
	t.Helper()
	f := newFake()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c := New(srv.URL, "guppi")
	c.Token = func(_ context.Context, who, _ string) (string, error) { return "token-" + who, nil }
	return c, f
}

var ctx = context.Background()

func TestIssuesAreNotPulls(t *testing.T) {
	c, f := setup(t)
	f.routes["GET /repos/o/r/issues"] = []map[string]any{
		{"number": 1, "title": "a bug", "user": map[string]any{"login": "alice"}, "labels": []map[string]any{{"id": 7, "name": "status/triage"}}},
		{"number": 2, "title": "a PR", "pull_request": map[string]any{"url": "x"}},
	}
	is, err := c.Issues(ctx, "o", "r", forgeapi.IssueQuery{Labels: []string{"status/triage", "x y"},
		Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)})
	require.NoError(t, err)
	require.Len(t, is, 1)
	assert.Equal(t, 1, is[0].Number)
	assert.Equal(t, "alice", is[0].User.Login)
	assert.Equal(t, []forgeapi.Label{{ID: 7, Name: "status/triage"}}, is[0].Labels)
	assert.Equal(t, []string{"GET /repos/o/r/issues?labels=status%2Ftriage%2Cx+y&per_page=100&since=2026-12-01T00%3A00%3A00Z&state=open as guppi"}, f.calls)

	prs, err := c.Issues(ctx, "o", "r", forgeapi.IssueQuery{State: "all", Pulls: true})
	require.NoError(t, err)
	require.Len(t, prs, 1)
	assert.Equal(t, 2, prs[0].Number)
	assert.NotNil(t, prs[0].PullRequest)
}

func TestPagination(t *testing.T) {
	c, f := setup(t)
	f.routes["GET /repos/o/r/issues/3/comments"] = []map[string]any{{"id": 1, "body": "one"}}
	f.links["GET /repos/o/r/issues/3/comments?per_page=100"] = `<http://x/repos/o/r/issues/3/comments?per_page=100&page=2>; rel="next"`
	cs, err := c.Comments(ctx, "o", "r", 3)
	require.NoError(t, err)
	assert.Len(t, cs, 2, "both pages")
	assert.Equal(t, []string{"GET /repos/o/r/issues/3/comments?per_page=100 as guppi",
		"GET /repos/o/r/issues/3/comments?page=2&per_page=100 as guppi"}, f.calls)
}

func TestTimelineInForgejoWords(t *testing.T) {
	c, f := setup(t)
	f.routes["GET /repos/o/r/issues/5/timeline"] = []map[string]any{
		{"event": "labeled", "actor": map[string]any{"login": "guppi"}, "label": map[string]any{"name": "status/review"},
			"created_at": "2026-12-01T10:00:00Z"},
		{"event": "unlabeled", "actor": map[string]any{"login": "guppi"}, "label": map[string]any{"name": "status/implement"}},
		{"event": "commented", "actor": map[string]any{"login": "bob"}},
	}
	tl, err := c.Timeline(ctx, "o", "r", 5)
	require.NoError(t, err)
	require.Len(t, tl, 3)
	assert.Equal(t, forgeapi.TimelineEvent{Type: "label", Body: "1", Label: &forgeapi.Label{Name: "status/review"},
		User: forgeapi.User{Login: "guppi"}, CreatedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}, tl[0])
	assert.Equal(t, "label", tl[1].Type)
	assert.Equal(t, "", tl[1].Body, "removed")
	assert.Equal(t, "commented", tl[2].Type)
	assert.Nil(t, tl[2].Label)
}

func TestReviewsInForgejoWords(t *testing.T) {
	c, f := setup(t)
	f.routes["GET /repos/o/r/pulls/6/reviews"] = []map[string]any{
		{"id": 1, "user": map[string]any{"login": "alice"}, "state": "APPROVED", "commit_id": "abc"},
		{"id": 2, "user": map[string]any{"login": "alice"}, "state": "CHANGES_REQUESTED"},
		{"id": 3, "user": map[string]any{"login": "alice"}, "state": "COMMENTED"},
		{"id": 4, "user": map[string]any{"login": "alice"}, "state": "DISMISSED"},
	}
	rs, err := c.Reviews(ctx, "o", "r", 6)
	require.NoError(t, err)
	var states []string
	for _, r := range rs {
		states = append(states, r.State)
	}
	assert.Equal(t, []string{"APPROVED", "REQUEST_CHANGES", "COMMENT", "DISMISSED"}, states)
	assert.Equal(t, "abc", rs[0].CommitID)
	assert.True(t, rs[3].Dismissed)
	assert.False(t, rs[0].Dismissed)
}

func TestStatusesIncludeCheckRuns(t *testing.T) {
	c, f := setup(t)
	f.routes["GET /repos/o/r/commits/abc/status"] = map[string]any{"statuses": []map[string]any{{"state": "success"}}}
	f.routes["GET /repos/o/r/commits/abc/check-runs"] = map[string]any{"check_runs": []map[string]any{
		{"status": "completed", "conclusion": "skipped"},
		{"status": "in_progress"},
	}}
	st, err := c.Statuses(ctx, "o", "r", "abc")
	require.NoError(t, err)
	var got []string
	for _, s := range st.Statuses {
		got = append(got, s.State)
	}
	assert.Equal(t, []string{"success", "skipped", "in_progress"}, got)
}

func TestWritesAsWho(t *testing.T) {
	c, f := setup(t)
	f.routes["POST /repos/o/r/issues"] = map[string]any{"number": 9, "title": "t"}
	f.routes["POST /repos/o/r/issues/9/comments"] = map[string]any{"id": 3, "body": "hi", "html_url": "u"}
	f.routes["POST /repos/o/r/issues/9/labels"] = []map[string]any{}
	f.routes["DELETE /repos/o/r/issues/9/labels/status/review"] = []map[string]any{}
	f.routes["PATCH /repos/o/r/issues/9"] = map[string]any{"number": 9}
	f.routes["POST /repos/o/r/pulls/6/requested_reviewers"] = map[string]any{"number": 6}
	f.routes["DELETE /repos/o/r/pulls/6/requested_reviewers"] = map[string]any{}

	i, err := c.CreateIssue(ctx, "o", "r", "t", "b", "guppi")
	require.NoError(t, err)
	assert.Equal(t, 9, i.Number)
	cm, err := c.Comment(ctx, "o", "r", 9, "hi", "merge-gate")
	require.NoError(t, err)
	assert.Equal(t, "u", cm.HTMLURL)
	require.NoError(t, c.AddLabels(ctx, "o", "r", 9, []string{"status/review"}, "guppi"))
	require.NoError(t, c.RemoveLabel(ctx, "o", "r", 9, forgeapi.Label{ID: 7, Name: "status/review"}))
	closed := "closed"
	require.NoError(t, c.EditIssue(ctx, "o", "r", 9, forgeapi.IssueEdit{State: &closed}))
	require.NoError(t, c.RequestReview(ctx, "o", "r", 6, "alice", false, "guppi"))
	require.NoError(t, c.RequestReview(ctx, "o", "r", 6, "alice", true, "guppi"))
	assert.Equal(t, []string{
		"POST /repos/o/r/issues as guppi",
		"POST /repos/o/r/issues/9/comments as merge-gate",
		"POST /repos/o/r/issues/9/labels as guppi",
		"DELETE /repos/o/r/issues/9/labels/status/review as guppi",
		"PATCH /repos/o/r/issues/9 as guppi",
		"POST /repos/o/r/pulls/6/requested_reviewers as guppi",
		"DELETE /repos/o/r/pulls/6/requested_reviewers as guppi",
	}, f.calls)
	assert.JSONEq(t, `{"state":"closed"}`, f.bodies["PATCH /repos/o/r/issues/9"], "only what changes")
	assert.JSONEq(t, `["status/review"]`, f.bodies["POST /repos/o/r/issues/9/labels"])
}

func TestMerge(t *testing.T) {
	c, f := setup(t)
	f.routes["PUT /repos/o/r/pulls/6/merge"] = map[string]any{"merged": true}
	refused, err := c.Merge(ctx, "o", "r", 6, forgeapi.Merge{Method: "squash", Head: "abc"}, "merge-gate")
	require.NoError(t, err)
	assert.Nil(t, refused)
	assert.Equal(t, []string{"PUT /repos/o/r/pulls/6/merge as merge-gate"}, f.calls)
	assert.JSONEq(t, `{"merge_method":"squash","sha":"abc"}`, f.bodies["PUT /repos/o/r/pulls/6/merge"])

	f.status["PUT /repos/o/r/pulls/6/merge"] = http.StatusConflict
	refused, err = c.Merge(ctx, "o", "r", 6, forgeapi.Merge{Method: "squash", Head: "abc"}, "merge-gate")
	require.NoError(t, err, "a refusal is an answer")
	assert.Equal(t, &forgeapi.Refusal{Code: http.StatusConflict, Body: "refused 409"}, refused)

	_, err = c.Merge(ctx, "o", "r", 6, forgeapi.Merge{Method: "rebase-merge", Head: "abc"}, "merge-gate")
	require.ErrorContains(t, err, "merge, squash or rebase")
	_, err = c.Merge(ctx, "o", "r", 6, forgeapi.Merge{Method: "squash"}, "merge-gate")
	require.ErrorContains(t, err, "pinned")
}

// With MergeToken, a merge calls on a token of its own and ends it, refused or not.
func TestMergeOnItsOwnToken(t *testing.T) {
	c, f := setup(t)
	var asked []string
	ended := 0
	c.MergeToken = func(_ context.Context, who, owner, repo string, workflows bool) (string, func(), error) {
		asked = append(asked, fmt.Sprintf("%s %s/%s workflows=%t", who, owner, repo, workflows))
		if who != "guppi" {
			return "", func() {}, nil
		}
		return "token-merge-once", func() { ended++ }, nil
	}
	f.routes["PUT /repos/o/r/pulls/6/merge"] = map[string]any{"merged": true}
	f.routes["GET /repos/o/r/pulls/6/files"] = []map[string]any{{"filename": "main.go"}}
	_, err := c.Merge(ctx, "o", "r", 6, forgeapi.Merge{Method: "squash", Head: "abc"}, "guppi")
	require.NoError(t, err)
	f.status["PUT /repos/o/r/pulls/6/merge"] = http.StatusConflict
	refused, err := c.Merge(ctx, "o", "r", 6, forgeapi.Merge{Method: "squash", Head: "abc"}, "guppi")
	require.NoError(t, err)
	require.NotNil(t, refused)
	assert.Equal(t, 2, ended, "ended after the merge and after the refusal")
	files := "GET /repos/o/r/pulls/6/files?per_page=100 as guppi" // read on the everyday token, to scope the merge's
	assert.Equal(t, []string{files, "PUT /repos/o/r/pulls/6/merge as merge-once", files,
		"PUT /repos/o/r/pulls/6/merge as merge-once"}, f.calls)
	assert.Equal(t, []string{"guppi o/r workflows=false", "guppi o/r workflows=false"}, asked)

	// A PR that changes a workflow asks for a token that may merge it.
	asked = nil
	delete(f.status, "PUT /repos/o/r/pulls/6/merge")
	f.routes["GET /repos/o/r/pulls/6/files"] = []map[string]any{{"filename": "README.md"},
		{"filename": ".github/workflows/tests.yml"}}
	_, err = c.Merge(ctx, "o", "r", 6, forgeapi.Merge{Method: "squash", Head: "abc"}, "guppi")
	require.NoError(t, err)
	assert.Equal(t, []string{"guppi o/r workflows=true"}, asked)

	// No token of its own (an account with no App): the account's token merges.
	f.calls = nil
	_, err = c.Merge(ctx, "o", "r", 6, forgeapi.Merge{Method: "squash", Head: "abc"}, "merge-gate")
	require.NoError(t, err)
	assert.Equal(t, []string{files, "PUT /repos/o/r/pulls/6/merge as merge-gate"}, f.calls)
}

func TestNotFound(t *testing.T) {
	c, _ := setup(t)
	_, err := c.Issue(ctx, "o", "r", 404)
	require.Error(t, err)
	assert.True(t, forgeapi.NotFound(err))
	var he *forgeapi.HTTPError
	require.ErrorAs(t, err, &he)
	assert.Equal(t, "/repos/o/r/issues/404", he.Path)
}

func TestReposAndSearchByOwnerKind(t *testing.T) {
	c, f := setup(t)
	f.routes["GET /users/initech"] = map[string]any{"login": "initech", "type": "Organization"}
	f.routes["GET /users/alice"] = map[string]any{"login": "alice", "type": "User"}
	f.routes["GET /orgs/initech/repos"] = []map[string]any{{"name": "a", "default_branch": "main"}}
	f.routes["GET /users/alice/repos"] = []map[string]any{{"name": "b"}}
	f.routes["GET /search/issues"] = map[string]any{"items": []map[string]any{
		{"number": 4, "repository_url": "https://api.github.com/repos/initech/a"}}}

	rs, err := c.Repos(ctx, "initech")
	require.NoError(t, err)
	assert.Equal(t, []forgeapi.Repo{{Name: "a", DefaultBranch: "main"}}, rs)
	rs, err = c.Repos(ctx, "alice")
	require.NoError(t, err)
	assert.Equal(t, "b", rs[0].Name)

	found, err := c.Search(ctx, "initech", forgeapi.IssueQuery{State: "all", Labels: []string{"auto/authorized"},
		Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)})
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Equal(t, "a", found[0].Repo)
	assert.Equal(t, 4, found[0].Number)
	_, err = c.Search(ctx, "initech", forgeapi.IssueQuery{})
	require.NoError(t, err)
	n := 0
	for _, call := range f.calls {
		if call == "GET /users/initech as guppi" {
			n++
		}
	}
	assert.Equal(t, 1, n, "the owner's kind is asked once")
}

func TestSearchQuery(t *testing.T) {
	assert.Equal(t, `org:initech is:issue label:"auto/authorized" updated:>=2026-12-01T00:00:00Z`,
		searchQuery("org:initech", forgeapi.IssueQuery{State: "all", Labels: []string{"auto/authorized"},
			Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}))
	assert.Equal(t, `repo:o/ops is:issue state:open "Run record: o/r#5" in:title`,
		searchQuery("repo:o/ops", forgeapi.IssueQuery{Text: "Run record: o/r#5"}))
	assert.Equal(t, `repo:o/r is:pr state:closed`, searchQuery("repo:o/r", forgeapi.IssueQuery{State: "closed", Pulls: true}))
}

func TestBranchCompareRepo(t *testing.T) {
	c, f := setup(t)
	f.routes["GET /repos/o/r"] = map[string]any{"name": "r", "default_branch": "main"}
	f.routes["GET /repos/o/r/branches/main"] = map[string]any{"name": "main", "commit": map[string]any{"sha": "def"}}
	f.routes["GET /repos/o/r/compare/abc...def"] = map[string]any{"total_commits": 2}
	f.routes["GET /repos/o/r/pulls"] = []map[string]any{{"number": 6, "head": map[string]any{"sha": "abc", "ref": "fix"},
		"base": map[string]any{"ref": "main"}, "requested_reviewers": []map[string]any{{"login": "alice"}}},
		// The list has no "merged": merged_at is what says it.
		{"number": 7, "state": "closed", "merged_at": "2026-12-15T16:59:08Z"},
		{"number": 8, "state": "closed"}}
	r, err := c.Repo(ctx, "o", "r")
	require.NoError(t, err)
	assert.Equal(t, "main", r.DefaultBranch)
	b, err := c.Branch(ctx, "o", "r", "main")
	require.NoError(t, err)
	assert.Equal(t, "def", b.Commit.ID)
	cmp, err := c.Compare(ctx, "o", "r", "abc", "def")
	require.NoError(t, err)
	assert.Equal(t, 2, cmp.TotalCommits)
	ps, err := c.PullRequests(ctx, "o", "r", forgeapi.PullQuery{State: "closed", Recent: 50})
	require.NoError(t, err)
	assert.Equal(t, "abc", ps[0].Head.SHA)
	assert.Equal(t, []forgeapi.User{{Login: "alice"}}, ps[0].RequestedReviewers)
	assert.True(t, ps[1].Merged, "merged_at marks a listed PR merged")
	assert.False(t, ps[2].Merged)
	assert.Contains(t, f.calls, "GET /repos/o/r/pulls?direction=desc&per_page=50&sort=updated&state=closed as guppi")
}

// With guppi's App, the portfolio is what the installation reaches: the owner's,
// not archived.
func TestReposInstalled(t *testing.T) {
	c, f := setup(t)
	c.Installed = true
	f.routes["GET /installation/repositories"] = map[string]any{"total_count": 4, "repositories": []map[string]any{
		{"name": "libnuke", "default_branch": "main", "owner": map[string]any{"login": "ekristen"}},
		{"name": "old", "archived": true, "owner": map[string]any{"login": "ekristen"}},
		{"name": "theirs", "owner": map[string]any{"login": "someone"}},
		{"name": "aws-nuke", "default_branch": "main", "owner": map[string]any{"login": "ekristen"}},
	}}
	rs, err := c.Repos(ctx, "ekristen")
	require.NoError(t, err)
	assert.Equal(t, []forgeapi.Repo{{Name: "libnuke", DefaultBranch: "main"}, {Name: "aws-nuke", DefaultBranch: "main"}}, rs)
	assert.Equal(t, []string{"GET /installation/repositories?per_page=100 as guppi"}, f.calls)
}

func TestLabels(t *testing.T) {
	c, f := setup(t)
	f.routes["GET /repos/ekristen/libnuke/labels"] = []map[string]any{{"id": 1, "name": "bug", "color": "d73a4a"}}
	f.routes["POST /repos/ekristen/libnuke/labels"] = map[string]any{"name": "claimed"}
	f.routes["PATCH /repos/ekristen/libnuke/labels/Status/Triage"] = map[string]any{"name": "status/triage"}
	ls, err := c.Labels(ctx, "ekristen", "libnuke")
	require.NoError(t, err)
	assert.Equal(t, []forgeapi.Label{{ID: 1, Name: "bug", Color: "d73a4a"}}, ls)
	require.NoError(t, c.CreateLabel(ctx, "ekristen", "libnuke", forgeapi.Label{Name: "claimed", Color: "#000000",
		Description: "A box is on it.", Exclusive: true}))
	assert.JSONEq(t, `{"name":"claimed","color":"000000","description":"A box is on it."}`,
		f.bodies["POST /repos/ekristen/libnuke/labels"])
	require.NoError(t, c.EditLabel(ctx, "ekristen", "libnuke", "Status/Triage", forgeapi.Label{Name: "status/triage", Color: "BFDADC"}))
	assert.Contains(t, f.calls, "POST /repos/ekristen/libnuke/labels as guppi")
	assert.Contains(t, f.calls, "PATCH /repos/ekristen/libnuke/labels/Status/Triage as guppi")
}

func TestChangesWorkflows(t *testing.T) {
	assert.False(t, ChangesWorkflows([]forgeapi.ChangedFile{{Filename: "main.go"}, {Filename: ".github/CODEOWNERS"}}))
	assert.True(t, ChangesWorkflows([]forgeapi.ChangedFile{{Filename: ".github/workflows/tests.yml"}}))
	assert.True(t, ChangesWorkflows([]forgeapi.ChangedFile{{Filename: "ci/tests.yml",
		PreviousFilename: ".github/workflows/tests.yml"}}), "a workflow renamed away")
}
