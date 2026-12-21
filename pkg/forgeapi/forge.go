// Package forgeapi is what guppi needs of a forge, whatever its kind: the types,
// in GitHub's shape, and the Forge interface each kind's client implements
// (forgejo.Client, github.Client). Reads are as the dispatcher's own account;
// a write names the account it is made as.
package forgeapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// IssueQuery selects issues in a repository, or across an owner's.
type IssueQuery struct {
	State  string    // open, closed or all; empty is open
	Pulls  bool      // pull requests instead of issues
	Labels []string  // every one of them
	Since  time.Time // updated at or after; zero is any time
	Text   string    // matching this text (the title, at least); a search, so the caller checks
}

// PullQuery selects pull requests in a repository.
type PullQuery struct {
	State string // open, closed or all; empty is open
	// Recent: only the Recent most recently updated; zero is every one.
	Recent int
}

// Found is an issue from a search across an owner's repositories, and its
// repository.
type Found struct {
	Issue
	Repo string
}

// IssueEdit changes an issue: nil fields stay as they are.
type IssueEdit struct {
	State *string
	Body  *string
}

// Merge is a merge pinned to the head it was judged at.
type Merge struct {
	Method string // the policy's: merge, squash or rebase
	Head   string // the commit the head must still be
}

// Refusal is a call the forge refused: its status and what it said.
type Refusal struct {
	Code int
	Body string
}

// Forge is a forge's API as guppi uses it.
type Forge interface {
	// Repos is OWNER's repositories.
	Repos(ctx context.Context, owner string) ([]Repo, error)
	Repo(ctx context.Context, owner, repo string) (*Repo, error)
	Branch(ctx context.Context, owner, repo, name string) (*Branch, error)
	// Compare is how far HEAD is from BASE.
	Compare(ctx context.Context, owner, repo, base, head string) (*Compare, error)
	// Statuses is every status and check on commit SHA.
	Statuses(ctx context.Context, owner, repo, sha string) (*CombinedStatus, error)

	Issue(ctx context.Context, owner, repo string, n int) (*Issue, error)
	Issues(ctx context.Context, owner, repo string, q IssueQuery) ([]Issue, error)
	// Search is issues across every repository of OWNER.
	Search(ctx context.Context, owner string, q IssueQuery) ([]Found, error)
	// Timeline is issue N's events, oldest first. A label event is Type "label",
	// Body "1" when it was added and "" when it was removed, whatever the kind.
	Timeline(ctx context.Context, owner, repo string, n int) ([]TimelineEvent, error)
	Comments(ctx context.Context, owner, repo string, n int) ([]Comment, error)

	PullRequest(ctx context.Context, owner, repo string, n int) (*PullRequest, error)
	PullRequests(ctx context.Context, owner, repo string, q PullQuery) ([]PullRequest, error)
	Reviews(ctx context.Context, owner, repo string, pr int) ([]Review, error)
	Files(ctx context.Context, owner, repo string, pr int) ([]ChangedFile, error)

	CreateIssue(ctx context.Context, owner, repo, title, body, as string) (*Issue, error)
	Comment(ctx context.Context, owner, repo string, n int, body, as string) (*Comment, error)
	AddLabels(ctx context.Context, owner, repo string, n int, names []string, as string) error
	RemoveLabel(ctx context.Context, owner, repo string, n int, l Label) error
	EditIssue(ctx context.Context, owner, repo string, n int, e IssueEdit) error
	// RequestReview asks WHO for a review of PR, or with withdraw, stops asking.
	RequestReview(ctx context.Context, owner, repo string, pr int, who string, withdraw bool, as string) error
	// Labels is the repository's labels; CreateLabel and EditLabel seed and fix
	// them, as the dispatcher (EditLabel finds the label by name).
	Labels(ctx context.Context, owner, repo string) ([]Label, error)
	CreateLabel(ctx context.Context, owner, repo string, l Label) error
	EditLabel(ctx context.Context, owner, repo, name string, l Label) error

	// Merge merges PR as AS. A refused merge is an answer, not an error: the
	// Refusal, with a nil error.
	Merge(ctx context.Context, owner, repo string, pr int, m Merge, as string) (*Refusal, error)
}

// HTTPError is a refused API call.
type HTTPError struct {
	Method, Path string
	Code         int
	Body         string
}

func (e *HTTPError) Error() string {
	b := e.Body
	if len(b) > 200 {
		b = b[:200]
	}
	return fmt.Sprintf("%s %s: HTTP %d %q", e.Method, e.Path, e.Code, b)
}

// NotFound is whether ERR is the forge saying there is no such thing.
func NotFound(err error) bool {
	var he *HTTPError
	return errors.As(err, &he) && he.Code == http.StatusNotFound
}
