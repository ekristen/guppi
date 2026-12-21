// Package github is guppi's GitHub client, on go-github: the forgeapi.Forge a
// portfolio on a GitHub forge dispatches with. It answers in forgeapi's types,
// which are GitHub's shape, and in Forgejo's words where the two differ (a label
// event, a review's state), so the protocol reads one forge like the other.
package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	gh "github.com/google/go-github/v93/github"

	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/forgeapi"
)

var _ forgeapi.Forge = (*Client)(nil)

// Client calls the GitHub API at Base. Reads, edits and label removals are as
// Self, the dispatcher's own account; a write names the account it is made as.
type Client struct {
	Base string
	Self string
	HTTP *http.Client
	// Token is WHO's token for calls on OWNER's repositories (a Minter's, for
	// App installation tokens). Left nil, it is .keys/github-<who>-token, read on
	// every call so a rotated token takes effect without a restart.
	Token func(ctx context.Context, who, owner string) (string, error)
	// MergeToken, when set, is the token a merge as WHO into OWNER/REPO is made
	// with, and what ends it after: a token for that merge alone. WORKFLOWS: the
	// PR changes a file under .github/workflows/, which GitHub lets an App merge
	// only with the workflows permission. An empty token is none, and the merge
	// uses Token.
	MergeToken func(ctx context.Context, who, owner, repo string, workflows bool) (token string, done func(), err error)
	// Installed: Self calls as a GitHub App, and the repositories its installation
	// reaches are the portfolio's (Repos), not every one the owner has.
	Installed bool

	mu     sync.Mutex
	owners map[string]bool // owner -> is an organization
}

// New returns a client for the GitHub API at BASE that reads as SELF.
func New(base, self string) *Client {
	return &Client{Base: base, Self: self, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

func fileToken(who string) (string, error) {
	b, err := os.ReadFile(config.KeyPath("github-" + who + "-token"))
	if err != nil {
		return "", fmt.Errorf("token for %s: %w", who, err)
	}
	return strings.TrimSpace(string(b)), nil
}

// as is a go-github client that calls on OWNER's repositories as WHO.
func (c *Client) as(ctx context.Context, owner, who string) (*gh.Client, error) {
	var tok string
	var err error
	if c.Token != nil {
		tok, err = c.Token(ctx, who, owner)
	} else {
		tok, err = fileToken(who)
	}
	if err != nil {
		return nil, err
	}
	base := strings.TrimRight(c.Base, "/") + "/"
	return gh.NewClient(gh.WithHTTPClient(c.HTTP), gh.WithAuthToken(tok), gh.WithURLs(&base, &base),
		gh.WithUserAgent("guppi"))
}

// conv is ERR as a forgeapi error: a refusal is a *forgeapi.HTTPError.
func conv(err error) error {
	var er *gh.ErrorResponse
	if errors.As(err, &er) && er.Response != nil {
		he := &forgeapi.HTTPError{Code: er.Response.StatusCode, Body: er.Message}
		if req := er.Response.Request; req != nil {
			he.Method, he.Path = req.Method, req.URL.Path
		}
		return he
	}
	return err
}

// pages calls LIST for every page, as the dispatcher.
func pages[T any](ctx context.Context, c *Client, owner string, list func(*gh.Client, gh.ListOptions) ([]T, *gh.Response, error)) ([]T, error) {
	cl, err := c.as(ctx, owner, c.Self)
	if err != nil {
		return nil, err
	}
	var out []T
	opts := gh.ListOptions{PerPage: 100}
	for {
		got, res, err := list(cl, opts)
		if err != nil {
			return nil, conv(err)
		}
		out = append(out, got...)
		if res == nil || res.NextPage == 0 {
			return out, nil
		}
		opts.Page = res.NextPage
	}
}

// read calls one read as the dispatcher.
func read[T any](ctx context.Context, c *Client, owner string, call func(*gh.Client) (T, *gh.Response, error)) (T, error) {
	var zero T
	cl, err := c.as(ctx, owner, c.Self)
	if err != nil {
		return zero, err
	}
	v, _, err := call(cl)
	if err != nil {
		return zero, conv(err)
	}
	return v, nil
}

// org is whether OWNER is an organization rather than a user, asked once.
func (c *Client) org(ctx context.Context, owner string) (bool, error) {
	c.mu.Lock()
	known, ok := c.owners[owner]
	c.mu.Unlock()
	if ok {
		return known, nil
	}
	u, err := read(ctx, c, owner, func(cl *gh.Client) (*gh.User, *gh.Response, error) { return cl.Users.Get(ctx, owner) })
	if err != nil {
		return false, err
	}
	isOrg := u.GetType() == "Organization"
	c.mu.Lock()
	if c.owners == nil {
		c.owners = map[string]bool{}
	}
	c.owners[owner] = isOrg
	c.mu.Unlock()
	return isOrg, nil
}

// Repos is OWNER's repositories, an organization's or a user's.
// With Installed, it is the ones Self's App installation reaches instead; either
// way, an archived repository is left out.
func (c *Client) Repos(ctx context.Context, owner string) ([]forgeapi.Repo, error) {
	if c.Installed {
		return c.installed(ctx, owner)
	}
	isOrg, err := c.org(ctx, owner)
	if err != nil {
		return nil, err
	}
	rs, err := pages(ctx, c, owner, func(cl *gh.Client, lo gh.ListOptions) ([]*gh.Repository, *gh.Response, error) {
		if isOrg {
			return cl.Repositories.ListByOrg(ctx, owner, &gh.RepositoryListByOrgOptions{ListOptions: lo})
		}
		return cl.Repositories.ListByUser(ctx, owner, &gh.RepositoryListByUserOptions{ListOptions: lo})
	})
	if err != nil {
		return nil, err
	}
	return repos(rs, owner), nil
}

// installed is the repositories of OWNER that Self's App installation reaches.
func (c *Client) installed(ctx context.Context, owner string) ([]forgeapi.Repo, error) {
	rs, err := pages(ctx, c, owner, func(cl *gh.Client, lo gh.ListOptions) ([]*gh.Repository, *gh.Response, error) {
		l, res, err := cl.Apps.ListRepos(ctx, &lo)
		if l == nil {
			return nil, res, err
		}
		return l.Repositories, res, err
	})
	if err != nil {
		return nil, err
	}
	return repos(rs, owner), nil
}

// repos is RS that are OWNER's and not archived.
func repos(rs []*gh.Repository, owner string) []forgeapi.Repo {
	out := make([]forgeapi.Repo, 0, len(rs))
	for _, r := range rs {
		if r.GetArchived() || (r.GetOwner().GetLogin() != "" && !strings.EqualFold(r.GetOwner().GetLogin(), owner)) {
			continue
		}
		out = append(out, repoOf(r))
	}
	return out
}

func repoOf(r *gh.Repository) forgeapi.Repo {
	return forgeapi.Repo{Name: r.GetName(), DefaultBranch: r.GetDefaultBranch()}
}

// Repo is one repository.
func (c *Client) Repo(ctx context.Context, owner, repo string) (*forgeapi.Repo, error) {
	r, err := read(ctx, c, owner, func(cl *gh.Client) (*gh.Repository, *gh.Response, error) {
		return cl.Repositories.Get(ctx, owner, repo)
	})
	if err != nil {
		return nil, err
	}
	out := repoOf(r)
	return &out, nil
}

// Branch is one branch.
func (c *Client) Branch(ctx context.Context, owner, repo, name string) (*forgeapi.Branch, error) {
	b, err := read(ctx, c, owner, func(cl *gh.Client) (*gh.Branch, *gh.Response, error) {
		return cl.Repositories.GetBranch(ctx, owner, repo, name, 1)
	})
	if err != nil {
		return nil, err
	}
	var out forgeapi.Branch
	out.Commit.ID = b.GetCommit().GetSHA()
	return &out, nil
}

// Compare is BASE...HEAD.
func (c *Client) Compare(ctx context.Context, owner, repo, base, head string) (*forgeapi.Compare, error) {
	cmp, err := read(ctx, c, owner, func(cl *gh.Client) (*gh.CommitsComparison, *gh.Response, error) {
		return cl.Repositories.CompareCommits(ctx, owner, repo, base, head, &gh.ListOptions{PerPage: 1})
	})
	if err != nil {
		return nil, err
	}
	return &forgeapi.Compare{TotalCommits: cmp.GetTotalCommits()}, nil
}

// Statuses is commit SHA's statuses and its check runs, as one list: a check run
// not yet completed is its status (queued, in_progress), a completed one its
// conclusion (success, failure, neutral, skipped, ...).
func (c *Client) Statuses(ctx context.Context, owner, repo, sha string) (*forgeapi.CombinedStatus, error) {
	sts, err := pages(ctx, c, owner, func(cl *gh.Client, lo gh.ListOptions) ([]*gh.RepoStatus, *gh.Response, error) {
		cs, res, err := cl.Repositories.GetCombinedStatus(ctx, owner, repo, sha, &lo)
		if cs == nil {
			return nil, res, err
		}
		return cs.Statuses, res, err
	})
	if err != nil {
		return nil, err
	}
	runs, err := pages(ctx, c, owner, func(cl *gh.Client, lo gh.ListOptions) ([]*gh.CheckRun, *gh.Response, error) {
		rs, res, err := cl.Checks.ListCheckRunsForRef(ctx, owner, repo, sha, &gh.ListCheckRunsOptions{ListOptions: lo})
		if rs == nil {
			return nil, res, err
		}
		return rs.CheckRuns, res, err
	})
	if err != nil {
		return nil, err
	}
	var out forgeapi.CombinedStatus
	add := func(state string) {
		out.Statuses = append(out.Statuses, struct {
			Status string `json:"status"`
			State  string `json:"state"`
		}{State: state})
	}
	for _, s := range sts {
		add(s.GetState())
	}
	for _, r := range runs {
		if r.GetStatus() != "completed" {
			add(r.GetStatus())
			continue
		}
		add(r.GetConclusion())
	}
	return &out, nil
}

func userOf(u *gh.User) forgeapi.User { return forgeapi.User{Login: u.GetLogin()} }

func labelsOf(ls []*gh.Label) []forgeapi.Label {
	var out []forgeapi.Label
	for _, l := range ls {
		out = append(out, forgeapi.Label{ID: l.GetID(), Name: l.GetName()})
	}
	return out
}

func issueOf(i *gh.Issue) forgeapi.Issue {
	out := forgeapi.Issue{Number: i.GetNumber(), Title: i.GetTitle(), Body: i.GetBody(), State: i.GetState(),
		User: userOf(i.User), Labels: labelsOf(i.Labels), CreatedAt: i.GetCreatedAt().Time, HTMLURL: i.GetHTMLURL()}
	if i.IsPullRequest() {
		out.PullRequest = &struct{}{}
	}
	return out
}

// Issue is issue (or PR) N.
func (c *Client) Issue(ctx context.Context, owner, repo string, n int) (*forgeapi.Issue, error) {
	i, err := read(ctx, c, owner, func(cl *gh.Client) (*gh.Issue, *gh.Response, error) { return cl.Issues.Get(ctx, owner, repo, n) })
	if err != nil {
		return nil, err
	}
	out := issueOf(i)
	return &out, nil
}

func state(s string) string {
	if s == "" {
		return "open"
	}
	return s
}

// Issues is a repository's issues (or pull requests) that match Q. GitHub lists
// both together; a text query is a search.
func (c *Client) Issues(ctx context.Context, owner, repo string, q forgeapi.IssueQuery) ([]forgeapi.Issue, error) {
	if q.Text != "" {
		found, err := c.search(ctx, owner, "repo:"+owner+"/"+repo, q)
		if err != nil {
			return nil, err
		}
		out := make([]forgeapi.Issue, 0, len(found))
		for _, f := range found {
			out = append(out, f.Issue)
		}
		return out, nil
	}
	is, err := pages(ctx, c, owner, func(cl *gh.Client, lo gh.ListOptions) ([]*gh.Issue, *gh.Response, error) {
		return cl.Issues.ListByRepo(ctx, owner, repo, &gh.IssueListByRepoOptions{State: state(q.State),
			Labels: q.Labels, Since: q.Since, ListOptions: lo})
	})
	if err != nil {
		return nil, err
	}
	var out []forgeapi.Issue
	for _, i := range is {
		if i.IsPullRequest() == q.Pulls {
			out = append(out, issueOf(i))
		}
	}
	return out, nil
}

// Search is the issues across OWNER's repositories that match Q.
func (c *Client) Search(ctx context.Context, owner string, q forgeapi.IssueQuery) ([]forgeapi.Found, error) {
	isOrg, err := c.org(ctx, owner)
	if err != nil {
		return nil, err
	}
	scope := "user:" + owner
	if isOrg {
		scope = "org:" + owner
	}
	return c.search(ctx, owner, scope, q)
}

// searchQuery is Q in GitHub's search syntax, within SCOPE.
func searchQuery(scope string, q forgeapi.IssueQuery) string {
	parts := []string{scope, "is:issue"}
	if q.Pulls {
		parts[1] = "is:pr"
	}
	if s := state(q.State); s != "all" {
		parts = append(parts, "state:"+s)
	}
	for _, l := range q.Labels {
		parts = append(parts, fmt.Sprintf("label:%q", l))
	}
	if !q.Since.IsZero() {
		parts = append(parts, "updated:>="+q.Since.UTC().Format(time.RFC3339))
	}
	if q.Text != "" {
		parts = append(parts, fmt.Sprintf("%q in:title", q.Text))
	}
	return strings.Join(parts, " ")
}

func (c *Client) search(ctx context.Context, owner, scope string, q forgeapi.IssueQuery) ([]forgeapi.Found, error) {
	query := searchQuery(scope, q)
	is, err := pages(ctx, c, owner, func(cl *gh.Client, lo gh.ListOptions) ([]*gh.Issue, *gh.Response, error) {
		r, res, err := cl.Search.Issues(ctx, query, &gh.SearchOptions{ListOptions: lo})
		if r == nil {
			return nil, res, err
		}
		return r.Issues, res, err
	})
	if err != nil {
		return nil, err
	}
	out := make([]forgeapi.Found, 0, len(is))
	for _, i := range is {
		out = append(out, forgeapi.Found{Issue: issueOf(i), Repo: repoFromURL(i.GetRepositoryURL())})
	}
	return out, nil
}

// repoFromURL is the repository name at the end of an API repository URL.
func repoFromURL(u string) string {
	return u[strings.LastIndex(u, "/")+1:]
}

// Timeline is issue N's events. A labeled or unlabeled event is Forgejo's
// "label" event: Body "1" when added, "" when removed.
func (c *Client) Timeline(ctx context.Context, owner, repo string, n int) ([]forgeapi.TimelineEvent, error) {
	evs, err := pages(ctx, c, owner, func(cl *gh.Client, lo gh.ListOptions) ([]*gh.Timeline, *gh.Response, error) {
		return cl.Issues.ListIssueTimeline(ctx, owner, repo, n, &lo)
	})
	if err != nil {
		return nil, err
	}
	out := make([]forgeapi.TimelineEvent, 0, len(evs))
	for _, e := range evs {
		te := forgeapi.TimelineEvent{Type: e.GetEvent(), User: userOf(e.Actor), CreatedAt: e.GetCreatedAt().Time}
		switch e.GetEvent() {
		case "labeled":
			te.Type, te.Body = "label", "1"
		case "unlabeled":
			te.Type = "label"
		}
		if e.Label != nil {
			te.Label = &forgeapi.Label{Name: e.Label.GetName()}
		}
		out = append(out, te)
	}
	return out, nil
}

// Comments is issue (or PR) N's comments.
func (c *Client) Comments(ctx context.Context, owner, repo string, n int) ([]forgeapi.Comment, error) {
	cs, err := pages(ctx, c, owner, func(cl *gh.Client, lo gh.ListOptions) ([]*gh.IssueComment, *gh.Response, error) {
		return cl.Issues.ListComments(ctx, owner, repo, n, &gh.IssueListCommentsOptions{ListOptions: lo})
	})
	if err != nil {
		return nil, err
	}
	out := make([]forgeapi.Comment, 0, len(cs))
	for _, cm := range cs {
		out = append(out, commentOf(cm))
	}
	return out, nil
}

func commentOf(cm *gh.IssueComment) forgeapi.Comment {
	return forgeapi.Comment{ID: cm.GetID(), Body: cm.GetBody(), User: userOf(cm.User),
		CreatedAt: cm.GetCreatedAt().Time, HTMLURL: cm.GetHTMLURL()}
}

// pullOf reads merged from merged_at too: GitHub's pull request list leaves out
// `merged`, so a merged PR in a list would otherwise read as closed unmerged.
func pullOf(p *gh.PullRequest) forgeapi.PullRequest {
	merged := p.GetMerged() || p.MergedAt != nil
	out := forgeapi.PullRequest{Number: p.GetNumber(), State: p.GetState(), Merged: merged, Body: p.GetBody(),
		User: userOf(p.User), Head: forgeapi.Ref{Ref: p.GetHead().GetRef(), SHA: p.GetHead().GetSHA()},
		Base: forgeapi.Ref{Ref: p.GetBase().GetRef(), SHA: p.GetBase().GetSHA()}, Mergeable: p.Mergeable,
		HTMLURL: p.GetHTMLURL(), Labels: labelsOf(p.Labels), CreatedAt: p.GetCreatedAt().Time}
	for _, u := range p.RequestedReviewers {
		out.RequestedReviewers = append(out.RequestedReviewers, userOf(u))
	}
	return out
}

// PullRequest is PR N.
func (c *Client) PullRequest(ctx context.Context, owner, repo string, n int) (*forgeapi.PullRequest, error) {
	p, err := read(ctx, c, owner, func(cl *gh.Client) (*gh.PullRequest, *gh.Response, error) {
		return cl.PullRequests.Get(ctx, owner, repo, n)
	})
	if err != nil {
		return nil, err
	}
	out := pullOf(p)
	return &out, nil
}

// PullRequests is a repository's pull requests that match Q.
func (c *Client) PullRequests(ctx context.Context, owner, repo string, q forgeapi.PullQuery) ([]forgeapi.PullRequest, error) {
	opts := func(lo gh.ListOptions) *gh.PullRequestListOptions {
		o := &gh.PullRequestListOptions{State: state(q.State), ListOptions: lo}
		if q.Recent > 0 {
			o.Sort, o.Direction = "updated", "desc"
		}
		return o
	}
	var ps []*gh.PullRequest
	var err error
	if q.Recent > 0 {
		ps, err = read(ctx, c, owner, func(cl *gh.Client) ([]*gh.PullRequest, *gh.Response, error) {
			return cl.PullRequests.List(ctx, owner, repo, opts(gh.ListOptions{PerPage: q.Recent}))
		})
	} else {
		ps, err = pages(ctx, c, owner, func(cl *gh.Client, lo gh.ListOptions) ([]*gh.PullRequest, *gh.Response, error) {
			return cl.PullRequests.List(ctx, owner, repo, opts(lo))
		})
	}
	if err != nil {
		return nil, err
	}
	out := make([]forgeapi.PullRequest, 0, len(ps))
	for _, p := range ps {
		out = append(out, pullOf(p))
	}
	return out, nil
}

// reviewStates are GitHub's review states in Forgejo's words.
var reviewStates = map[string]string{"CHANGES_REQUESTED": "REQUEST_CHANGES", "COMMENTED": "COMMENT"}

// Reviews is PR's reviews. A dismissed review is Dismissed; GitHub has no stale
// review, so the caller's pin to the head commit is the check.
func (c *Client) Reviews(ctx context.Context, owner, repo string, pr int) ([]forgeapi.Review, error) {
	rs, err := pages(ctx, c, owner, func(cl *gh.Client, lo gh.ListOptions) ([]*gh.PullRequestReview, *gh.Response, error) {
		return cl.PullRequests.ListReviews(ctx, owner, repo, pr, &lo)
	})
	if err != nil {
		return nil, err
	}
	out := make([]forgeapi.Review, 0, len(rs))
	for _, r := range rs {
		st := r.GetState()
		if s, ok := reviewStates[st]; ok {
			st = s
		}
		out = append(out, forgeapi.Review{ID: r.GetID(), User: userOf(r.User), State: st,
			SubmittedAt: r.GetSubmittedAt().Time, CommitID: r.GetCommitID(), Dismissed: st == "DISMISSED",
			HTMLURL: r.GetHTMLURL()})
	}
	return out, nil
}

// Files is the files PR changes.
func (c *Client) Files(ctx context.Context, owner, repo string, pr int) ([]forgeapi.ChangedFile, error) {
	fs, err := pages(ctx, c, owner, func(cl *gh.Client, lo gh.ListOptions) ([]*gh.CommitFile, *gh.Response, error) {
		return cl.PullRequests.ListFiles(ctx, owner, repo, pr, &lo)
	})
	if err != nil {
		return nil, err
	}
	out := make([]forgeapi.ChangedFile, 0, len(fs))
	for _, f := range fs {
		out = append(out, forgeapi.ChangedFile{Filename: f.GetFilename(), PreviousFilename: f.GetPreviousFilename()})
	}
	return out, nil
}

// CreateIssue opens an issue as AS.
func (c *Client) CreateIssue(ctx context.Context, owner, repo, title, body, as string) (*forgeapi.Issue, error) {
	cl, err := c.as(ctx, owner, as)
	if err != nil {
		return nil, err
	}
	i, _, err := cl.Issues.Create(ctx, owner, repo, gh.CreateIssueRequest{Title: title, Body: &body})
	if err != nil {
		return nil, conv(err)
	}
	out := issueOf(i)
	return &out, nil
}

// Comment comments on issue (or PR) N as AS.
func (c *Client) Comment(ctx context.Context, owner, repo string, n int, body, as string) (*forgeapi.Comment, error) {
	cl, err := c.as(ctx, owner, as)
	if err != nil {
		return nil, err
	}
	cm, _, err := cl.Issues.CreateComment(ctx, owner, repo, n, gh.IssueCommentRequest{Body: body})
	if err != nil {
		return nil, conv(err)
	}
	out := commentOf(cm)
	return &out, nil
}

// AddLabels adds labels, by name, as AS.
func (c *Client) AddLabels(ctx context.Context, owner, repo string, n int, names []string, as string) error {
	cl, err := c.as(ctx, owner, as)
	if err != nil {
		return err
	}
	_, _, err = cl.Issues.AddLabelsToIssue(ctx, owner, repo, n, names)
	return conv(err)
}

// RemoveLabel removes label L (GitHub goes by its name).
func (c *Client) RemoveLabel(ctx context.Context, owner, repo string, n int, l forgeapi.Label) error {
	cl, err := c.as(ctx, owner, c.Self)
	if err != nil {
		return err
	}
	_, err = cl.Issues.RemoveLabelForIssue(ctx, owner, repo, n, l.Name)
	return conv(err)
}

// EditIssue changes issue N.
func (c *Client) EditIssue(ctx context.Context, owner, repo string, n int, e forgeapi.IssueEdit) error {
	cl, err := c.as(ctx, owner, c.Self)
	if err != nil {
		return err
	}
	_, _, err = cl.Issues.Update(ctx, owner, repo, n, gh.UpdateIssueRequest{State: e.State, Body: e.Body})
	return conv(err)
}

// RequestReview asks WHO to review PR, or stops asking, as AS.
func (c *Client) RequestReview(ctx context.Context, owner, repo string, pr int, who string, withdraw bool, as string) error {
	cl, err := c.as(ctx, owner, as)
	if err != nil {
		return err
	}
	req := gh.ReviewersRequest{Reviewers: []string{who}}
	if withdraw {
		_, err = cl.PullRequests.RemoveReviewers(ctx, owner, repo, pr, req)
	} else {
		_, _, err = cl.PullRequests.RequestReviewers(ctx, owner, repo, pr, req)
	}
	return conv(err)
}

// mergeMethods are the merge methods GitHub has.
var mergeMethods = map[string]bool{"merge": true, "squash": true, "rebase": true}

// Merge merges PR as AS, pinned to M.Head: GitHub PUTs, with the sha the head
// must still be. A refusal (405 not mergeable, 409 the head moved, 403, ...) is
// the answer.
func (c *Client) Merge(ctx context.Context, owner, repo string, pr int, m forgeapi.Merge, as string) (*forgeapi.Refusal, error) {
	if !mergeMethods[m.Method] {
		return nil, fmt.Errorf("merge method %q: GitHub merges by merge, squash or rebase", m.Method)
	}
	if m.Head == "" {
		return nil, errors.New("a merge is pinned to a head commit; none given")
	}
	cl, done, err := c.mergeClient(ctx, owner, repo, pr, as)
	if err != nil {
		return nil, err
	}
	defer done()
	_, _, err = cl.PullRequests.Merge(ctx, owner, repo, pr, "", &gh.PullRequestOptions{SHA: m.Head, MergeMethod: m.Method})
	var he *forgeapi.HTTPError
	if errors.As(conv(err), &he) {
		return &forgeapi.Refusal{Code: he.Code, Body: he.Body}, nil
	}
	return nil, err
}

// mergeClient is the client a merge as AS into OWNER/REPO calls with, and what
// ends its token after: MergeToken's own token when it gives one.
func (c *Client) mergeClient(ctx context.Context, owner, repo string, pr int, as string) (*gh.Client, func(), error) {
	if c.MergeToken != nil {
		files, err := c.Files(ctx, owner, repo, pr)
		if err != nil {
			return nil, nil, fmt.Errorf("the files of PR #%d, to scope its merge token: %w", pr, err)
		}
		tok, done, err := c.MergeToken(ctx, as, owner, repo, ChangesWorkflows(files))
		if err != nil {
			return nil, nil, err
		}
		if tok != "" {
			base := strings.TrimRight(c.Base, "/") + "/"
			cl, err := gh.NewClient(gh.WithHTTPClient(c.HTTP), gh.WithAuthToken(tok), gh.WithURLs(&base, &base),
				gh.WithUserAgent("guppi"))
			if err != nil {
				done()
				return nil, nil, err
			}
			return cl, done, nil
		}
	}
	cl, err := c.as(ctx, owner, as)
	return cl, func() {}, err
}

// Labels is the repository's labels.
func (c *Client) Labels(ctx context.Context, owner, repo string) ([]forgeapi.Label, error) {
	ls, err := pages(ctx, c, owner, func(cl *gh.Client, lo gh.ListOptions) ([]*gh.Label, *gh.Response, error) {
		return cl.Issues.ListLabels(ctx, owner, repo, &lo)
	})
	if err != nil {
		return nil, err
	}
	out := make([]forgeapi.Label, 0, len(ls))
	for _, l := range ls {
		out = append(out, forgeapi.Label{ID: l.GetID(), Name: l.GetName(), Color: l.GetColor(), Description: l.GetDescription()})
	}
	return out, nil
}

// CreateLabel adds label L to the repository, as the dispatcher. GitHub has no
// exclusive labels: L.Exclusive is ignored.
func (c *Client) CreateLabel(ctx context.Context, owner, repo string, l forgeapi.Label) error {
	cl, err := c.as(ctx, owner, c.Self)
	if err != nil {
		return err
	}
	_, _, err = cl.Issues.CreateLabel(ctx, owner, repo, gh.CreateIssueLabelRequest{Name: l.Name,
		Color: gh.Ptr(strings.TrimPrefix(l.Color, "#")), Description: gh.Ptr(l.Description)})
	return conv(err)
}

// EditLabel sets label NAME to L, as the dispatcher.
func (c *Client) EditLabel(ctx context.Context, owner, repo, name string, l forgeapi.Label) error {
	cl, err := c.as(ctx, owner, c.Self)
	if err != nil {
		return err
	}
	_, _, err = cl.Issues.UpdateLabel(ctx, owner, repo, name, gh.UpdateIssueLabelRequest{NewName: gh.Ptr(l.Name),
		Color: gh.Ptr(strings.TrimPrefix(l.Color, "#")), Description: gh.Ptr(l.Description)})
	return conv(err)
}

// InstalledRepos is the names of OWNER's repositories WHO's App installation
// reaches: who can work where, for guppi doctor.
func (c *Client) InstalledRepos(ctx context.Context, owner, who string) ([]string, error) {
	cl, err := c.as(ctx, owner, who)
	if err != nil {
		return nil, err
	}
	var out []string
	lo := gh.ListOptions{PerPage: 100}
	for {
		l, res, err := cl.Apps.ListRepos(ctx, &lo)
		if err != nil {
			return nil, conv(err)
		}
		for _, r := range repos(l.Repositories, owner) {
			out = append(out, r.Name)
		}
		if res.NextPage == 0 {
			return out, nil
		}
		lo.Page = res.NextPage
	}
}

// ChangesWorkflows: one of FILES (a rename's old path included) is a workflow,
// under .github/workflows/.
func ChangesWorkflows(files []forgeapi.ChangedFile) bool {
	for _, f := range files {
		for _, p := range []string{f.Filename, f.PreviousFilename} {
			if strings.HasPrefix(p, ".github/workflows/") {
				return true
			}
		}
	}
	return false
}
