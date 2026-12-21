package forgejo

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ekristen/guppi/pkg/forgeapi"
)

var _ forgeapi.Forge = (*Client)(nil)

func repoPath(owner, repo string) string { return "/repos/" + owner + "/" + repo }

func state(s string) string {
	if s == "" {
		return "open"
	}
	return s
}

// Repos is OWNER's repositories (an organization).
func (c *Client) Repos(ctx context.Context, owner string) ([]forgeapi.Repo, error) {
	return Pages[forgeapi.Repo](ctx, c, "/orgs/"+owner+"/repos")
}

// Repo is one repository.
func (c *Client) Repo(ctx context.Context, owner, repo string) (*forgeapi.Repo, error) {
	var r forgeapi.Repo
	return &r, c.Get(ctx, repoPath(owner, repo), &r)
}

// Branch is one branch.
func (c *Client) Branch(ctx context.Context, owner, repo, name string) (*forgeapi.Branch, error) {
	var b forgeapi.Branch
	return &b, c.Get(ctx, fmt.Sprintf("%s/branches/%s", repoPath(owner, repo), name), &b)
}

// Compare is BASE...HEAD.
func (c *Client) Compare(ctx context.Context, owner, repo, base, head string) (*forgeapi.Compare, error) {
	var cmp forgeapi.Compare
	return &cmp, c.Get(ctx, fmt.Sprintf("%s/compare/%s...%s", repoPath(owner, repo), base, head), &cmp)
}

// Statuses is commit SHA's combined status.
func (c *Client) Statuses(ctx context.Context, owner, repo, sha string) (*forgeapi.CombinedStatus, error) {
	var s forgeapi.CombinedStatus
	return &s, c.Get(ctx, fmt.Sprintf("%s/commits/%s/status", repoPath(owner, repo), sha), &s)
}

// Issue is issue (or PR) N.
func (c *Client) Issue(ctx context.Context, owner, repo string, n int) (*forgeapi.Issue, error) {
	var i forgeapi.Issue
	return &i, c.Get(ctx, fmt.Sprintf("%s/issues/%d", repoPath(owner, repo), n), &i)
}

func issueParams(q forgeapi.IssueQuery) string {
	typ := "issues"
	if q.Pulls {
		typ = "pulls"
	}
	s := fmt.Sprintf("state=%s&type=%s", state(q.State), typ)
	if len(q.Labels) > 0 {
		s += "&labels=" + url.QueryEscape(strings.Join(q.Labels, ","))
	}
	if !q.Since.IsZero() {
		s += "&since=" + url.QueryEscape(q.Since.UTC().Format(time.RFC3339))
	}
	if q.Text != "" {
		s += "&q=" + url.QueryEscape(q.Text)
	}
	return s
}

// Issues is a repository's issues (or pull requests) that match Q.
func (c *Client) Issues(ctx context.Context, owner, repo string, q forgeapi.IssueQuery) ([]forgeapi.Issue, error) {
	return Pages[forgeapi.Issue](ctx, c, repoPath(owner, repo)+"/issues?"+issueParams(q))
}

type searchIssue struct {
	forgeapi.Issue
	Repository struct {
		Name string `json:"name"`
	} `json:"repository"`
}

// Search is the issues across OWNER's repositories that match Q.
func (c *Client) Search(ctx context.Context, owner string, q forgeapi.IssueQuery) ([]forgeapi.Found, error) {
	found, err := Pages[searchIssue](ctx, c, "/repos/issues/search?owner="+url.QueryEscape(owner)+"&"+issueParams(q))
	if err != nil {
		return nil, err
	}
	out := make([]forgeapi.Found, 0, len(found))
	for _, s := range found {
		out = append(out, forgeapi.Found{Issue: s.Issue, Repo: s.Repository.Name})
	}
	return out, nil
}

// Timeline is issue N's events.
func (c *Client) Timeline(ctx context.Context, owner, repo string, n int) ([]forgeapi.TimelineEvent, error) {
	return Pages[forgeapi.TimelineEvent](ctx, c, fmt.Sprintf("%s/issues/%d/timeline", repoPath(owner, repo), n))
}

// Comments is issue (or PR) N's comments.
func (c *Client) Comments(ctx context.Context, owner, repo string, n int) ([]forgeapi.Comment, error) {
	return Pages[forgeapi.Comment](ctx, c, fmt.Sprintf("%s/issues/%d/comments", repoPath(owner, repo), n))
}

// PullRequest is PR N.
func (c *Client) PullRequest(ctx context.Context, owner, repo string, n int) (*forgeapi.PullRequest, error) {
	var p forgeapi.PullRequest
	return &p, c.Get(ctx, fmt.Sprintf("%s/pulls/%d", repoPath(owner, repo), n), &p)
}

// PullRequests is a repository's pull requests that match Q.
func (c *Client) PullRequests(ctx context.Context, owner, repo string, q forgeapi.PullQuery) ([]forgeapi.PullRequest, error) {
	path := fmt.Sprintf("%s/pulls?state=%s", repoPath(owner, repo), state(q.State))
	if q.Recent == 0 {
		return Pages[forgeapi.PullRequest](ctx, c, path)
	}
	var ps []forgeapi.PullRequest
	return ps, c.Get(ctx, fmt.Sprintf("%s&limit=%d&sort=recentupdate", path, q.Recent), &ps)
}

// Reviews is PR's reviews.
func (c *Client) Reviews(ctx context.Context, owner, repo string, pr int) ([]forgeapi.Review, error) {
	return Pages[forgeapi.Review](ctx, c, fmt.Sprintf("%s/pulls/%d/reviews", repoPath(owner, repo), pr))
}

// Files is the files PR changes.
func (c *Client) Files(ctx context.Context, owner, repo string, pr int) ([]forgeapi.ChangedFile, error) {
	return Pages[forgeapi.ChangedFile](ctx, c, fmt.Sprintf("%s/pulls/%d/files", repoPath(owner, repo), pr))
}

// CreateIssue opens an issue as AS.
func (c *Client) CreateIssue(ctx context.Context, owner, repo, title, body, as string) (*forgeapi.Issue, error) {
	var i forgeapi.Issue
	return &i, c.Post(ctx, repoPath(owner, repo)+"/issues", map[string]any{"title": title, "body": body}, &i, as)
}

// Comment comments on issue (or PR) N as AS.
func (c *Client) Comment(ctx context.Context, owner, repo string, n int, body, as string) (*forgeapi.Comment, error) {
	var cm forgeapi.Comment
	return &cm, c.Post(ctx, fmt.Sprintf("%s/issues/%d/comments", repoPath(owner, repo), n),
		map[string]any{"body": body}, &cm, as)
}

// AddLabels adds labels, by name, as AS.
func (c *Client) AddLabels(ctx context.Context, owner, repo string, n int, names []string, as string) error {
	return c.Post(ctx, fmt.Sprintf("%s/issues/%d/labels", repoPath(owner, repo), n), map[string]any{"labels": names}, nil, as)
}

// RemoveLabel removes label L (Forgejo goes by its id).
func (c *Client) RemoveLabel(ctx context.Context, owner, repo string, n int, l forgeapi.Label) error {
	return c.Delete(ctx, fmt.Sprintf("%s/issues/%d/labels/%d", repoPath(owner, repo), n, l.ID), nil)
}

// EditIssue changes issue N.
func (c *Client) EditIssue(ctx context.Context, owner, repo string, n int, e forgeapi.IssueEdit) error {
	body := map[string]any{}
	if e.State != nil {
		body["state"] = *e.State
	}
	if e.Body != nil {
		body["body"] = *e.Body
	}
	return c.Patch(ctx, fmt.Sprintf("%s/issues/%d", repoPath(owner, repo), n), body, nil)
}

// RequestReview asks WHO to review PR, or stops asking (Forgejo wants
// write:repository on AS's token).
func (c *Client) RequestReview(ctx context.Context, owner, repo string, pr int, who string, withdraw bool, as string) error {
	method := http.MethodPost
	if withdraw {
		method = http.MethodDelete
	}
	return c.Do(ctx, method, fmt.Sprintf("%s/pulls/%d/requested_reviewers", repoPath(owner, repo), pr),
		map[string]any{"reviewers": []string{who}}, nil, as)
}

// Merge merges PR as AS, pinned to M.Head: Forgejo POSTs, with the method as Do.
func (c *Client) Merge(ctx context.Context, owner, repo string, pr int, m forgeapi.Merge, as string) (*forgeapi.Refusal, error) {
	code, body, err := c.Try(ctx, http.MethodPost, fmt.Sprintf("%s/pulls/%d/merge", repoPath(owner, repo), pr),
		map[string]any{"Do": m.Method, "head_commit_id": m.Head}, as)
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return &forgeapi.Refusal{Code: code, Body: string(body)}, nil
	}
	return nil, nil
}

// Labels is the repository's labels.
func (c *Client) Labels(ctx context.Context, owner, repo string) ([]forgeapi.Label, error) {
	ls, err := Pages[forgeapi.Label](ctx, c, repoPath(owner, repo)+"/labels")
	for i := range ls {
		ls[i].Color = strings.TrimPrefix(ls[i].Color, "#")
	}
	return ls, err
}

func labelBody(l forgeapi.Label) map[string]any {
	return map[string]any{"name": l.Name, "color": "#" + strings.TrimPrefix(l.Color, "#"),
		"description": l.Description, "exclusive": l.Exclusive}
}

// CreateLabel adds label L to the repository.
func (c *Client) CreateLabel(ctx context.Context, owner, repo string, l forgeapi.Label) error {
	return c.Post(ctx, repoPath(owner, repo)+"/labels", labelBody(l), nil, c.Self)
}

// EditLabel sets label NAME to L (Forgejo goes by its id).
func (c *Client) EditLabel(ctx context.Context, owner, repo, name string, l forgeapi.Label) error {
	ls, err := c.Labels(ctx, owner, repo)
	if err != nil {
		return err
	}
	for _, have := range ls {
		if strings.EqualFold(have.Name, name) {
			return c.Patch(ctx, fmt.Sprintf("%s/labels/%d", repoPath(owner, repo), have.ID), labelBody(l), nil)
		}
	}
	return &forgeapi.HTTPError{Method: http.MethodPatch, Path: repoPath(owner, repo) + "/labels", Code: http.StatusNotFound,
		Body: "no label " + name}
}
