package forgeapi

import "time"

// User is a forge account.
type User struct {
	Login string `json:"login"`
}

// Label is an issue label.
type Label struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Color is hex without a leading #; Exclusive is Forgejo's scoped-label flag
	// (GitHub has none). Set on a repository's labels, not always on an issue's.
	Color       string `json:"color,omitempty"`
	Description string `json:"description,omitempty"`
	Exclusive   bool   `json:"exclusive,omitempty"`
}

// Issue is an issue or, when PullRequest is set, a pull request's issue side.
type Issue struct {
	Number      int       `json:"number"`
	Title       string    `json:"title"`
	Body        string    `json:"body"`
	State       string    `json:"state"`
	User        User      `json:"user"`
	Labels      []Label   `json:"labels"`
	CreatedAt   time.Time `json:"created_at"`
	HTMLURL     string    `json:"html_url"`
	PullRequest *struct{} `json:"pull_request"`
}

// LabelNames is the issue's labels by name.
func (i *Issue) LabelNames() map[string]bool {
	out := make(map[string]bool, len(i.Labels))
	for _, l := range i.Labels {
		out[l.Name] = true
	}
	return out
}

// Comment is an issue or PR comment.
type Comment struct {
	ID        int64     `json:"id"`
	Body      string    `json:"body"`
	User      User      `json:"user"`
	CreatedAt time.Time `json:"created_at"`
	HTMLURL   string    `json:"html_url"`
}

// Ref is one side of a PR.
type Ref struct {
	Ref string `json:"ref"`
	SHA string `json:"sha"`
}

// PullRequest is a pull request.
type PullRequest struct {
	Number             int     `json:"number"`
	State              string  `json:"state"`
	Merged             bool    `json:"merged"`
	Body               string  `json:"body"`
	User               User    `json:"user"`
	Head               Ref     `json:"head"`
	Base               Ref     `json:"base"`
	Mergeable          *bool   `json:"mergeable"`
	RequestedReviewers []User  `json:"requested_reviewers"`
	HTMLURL            string  `json:"html_url"`
	Labels             []Label `json:"labels"`
	// CreatedAt is when the PR was opened.
	CreatedAt time.Time `json:"created_at"`
}

// TimelineEvent is one entry of an issue's timeline. A label event's Body is "1"
// when the label was added and "" when it was removed.
type TimelineEvent struct {
	Type      string    `json:"type"`
	Body      string    `json:"body"`
	Label     *Label    `json:"label"`
	User      User      `json:"user"`
	CreatedAt time.Time `json:"created_at"`
}

// Review is a PR review.
type Review struct {
	ID          int64     `json:"id"`
	User        User      `json:"user"`
	State       string    `json:"state"`
	SubmittedAt time.Time `json:"submitted_at"`
	CommitID    string    `json:"commit_id"`
	Stale       bool      `json:"stale"`
	Dismissed   bool      `json:"dismissed"`
	HTMLURL     string    `json:"html_url"`
}

// Repo is a repository.
type Repo struct {
	Name          string `json:"name"`
	DefaultBranch string `json:"default_branch"`
}

// Branch is a branch and the commit it names.
type Branch struct {
	Commit struct {
		ID string `json:"id"`
	} `json:"commit"`
}

// Compare is a compare result.
type Compare struct {
	TotalCommits int `json:"total_commits"`
}

// CombinedStatus is a commit's statuses.
type CombinedStatus struct {
	Statuses []struct {
		Status string `json:"status"`
		State  string `json:"state"`
	} `json:"statuses"`
}

// ChangedFile is one file a PR changes.
type ChangedFile struct {
	Filename         string `json:"filename"`
	PreviousFilename string `json:"previous_filename"` // a rename's old path
}
