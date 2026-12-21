package forgeapi

import "context"

// WithAccounts is F speaking in persona names: every login F answers with that is
// one of ACCOUNTS (login -> name) comes back as the name, so the protocol knows
// a persona's work by its name whatever the account is called on the forge
// (bob on Forgejo, bob1-alice-dev[bot] as a GitHub App). Writes name who
// they are made as by name already: the client finds that name's token. With no
// login that differs from its name, F is returned as it is.
func WithAccounts(f Forge, accounts map[string]string) Forge {
	m := map[string]string{}
	taken := map[string]bool{}
	for login, name := range accounts {
		if login != name {
			m[login] = name
			taken[name] = true
		}
	}
	if len(m) == 0 {
		return f
	}
	// A name the roster also holds as its own login (Forgejo's) is the roster's.
	for login, name := range accounts {
		if login == name {
			delete(taken, name)
		}
	}
	if a, ok := f.(*aliased); ok {
		f = a.Forge
	}
	return &aliased{Forge: f, names: m, taken: taken}
}

// Outside marks a login that isn't the roster's but spells one of its names
// (a GitHub user called bob, where Bob is bob-dev[bot]): it can't pass for the
// persona, and it isn't a login anyone could have.
const Outside = "[outside]"

// Unwrap is the Forge F wraps, if F is WithAccounts', else F.
func Unwrap(f Forge) Forge {
	if a, ok := f.(*aliased); ok {
		return a.Forge
	}
	return f
}

type aliased struct {
	Forge
	names map[string]string
	taken map[string]bool // the names logins are turned into
}

func (a *aliased) user(u *User) {
	if n, ok := a.names[u.Login]; ok {
		u.Login = n
	} else if a.taken[u.Login] {
		u.Login += Outside
	}
}

func (a *aliased) issue(i *Issue) { a.user(&i.User) }

func (a *aliased) pull(p *PullRequest) {
	a.user(&p.User)
	for i := range p.RequestedReviewers {
		a.user(&p.RequestedReviewers[i])
	}
}

func (a *aliased) Issue(ctx context.Context, owner, repo string, n int) (*Issue, error) {
	i, err := a.Forge.Issue(ctx, owner, repo, n)
	if i != nil {
		a.issue(i)
	}
	return i, err
}

func (a *aliased) Issues(ctx context.Context, owner, repo string, q IssueQuery) ([]Issue, error) {
	is, err := a.Forge.Issues(ctx, owner, repo, q)
	for i := range is {
		a.issue(&is[i])
	}
	return is, err
}

func (a *aliased) Search(ctx context.Context, owner string, q IssueQuery) ([]Found, error) {
	fs, err := a.Forge.Search(ctx, owner, q)
	for i := range fs {
		a.issue(&fs[i].Issue)
	}
	return fs, err
}

func (a *aliased) Timeline(ctx context.Context, owner, repo string, n int) ([]TimelineEvent, error) {
	tl, err := a.Forge.Timeline(ctx, owner, repo, n)
	for i := range tl {
		a.user(&tl[i].User)
	}
	return tl, err
}

func (a *aliased) Comments(ctx context.Context, owner, repo string, n int) ([]Comment, error) {
	cs, err := a.Forge.Comments(ctx, owner, repo, n)
	for i := range cs {
		a.user(&cs[i].User)
	}
	return cs, err
}

func (a *aliased) PullRequest(ctx context.Context, owner, repo string, n int) (*PullRequest, error) {
	p, err := a.Forge.PullRequest(ctx, owner, repo, n)
	if p != nil {
		a.pull(p)
	}
	return p, err
}

func (a *aliased) PullRequests(ctx context.Context, owner, repo string, q PullQuery) ([]PullRequest, error) {
	ps, err := a.Forge.PullRequests(ctx, owner, repo, q)
	for i := range ps {
		a.pull(&ps[i])
	}
	return ps, err
}

func (a *aliased) Reviews(ctx context.Context, owner, repo string, pr int) ([]Review, error) {
	rs, err := a.Forge.Reviews(ctx, owner, repo, pr)
	for i := range rs {
		a.user(&rs[i].User)
	}
	return rs, err
}

func (a *aliased) CreateIssue(ctx context.Context, owner, repo, title, body, as string) (*Issue, error) {
	i, err := a.Forge.CreateIssue(ctx, owner, repo, title, body, as)
	if i != nil {
		a.issue(i)
	}
	return i, err
}

func (a *aliased) Comment(ctx context.Context, owner, repo string, n int, body, as string) (*Comment, error) {
	c, err := a.Forge.Comment(ctx, owner, repo, n, body, as)
	if c != nil {
		a.user(&c.User)
	}
	return c, err
}
