package dispatch

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ekristen/guppi/pkg/forgeapi"
)

// Item is one issue in the pipeline, read fresh from the forge.
type Item struct {
	d   *Dispatcher
	ctx context.Context //nolint:containedctx // one item lives for one step

	Repo      string
	N         int
	R         string // /repos/lab/REPO
	Ref       string // lab/REPO#N
	Issue     forgeapi.Issue
	Labels    map[string]int64
	Status    string // the one status/ label, or "" when there are none or several
	StatusAll []string

	comments map[int][]forgeapi.Comment
	timeline []forgeapi.TimelineEvent
	tlRead   bool

	// What the last plan said, line by line, and the label changes it made.
	Lines   []string
	Changes []string

	// Set by plan when Khan is needed: the event, its key, and why.
	KhanEvent, KhanKey, KhanWhy string
	// Set by plan when the item waits on the operator: why.
	OperatorWhy string
}

// Load reads an item.
func (d *Dispatcher) Load(ctx context.Context, repo string, n int) (*Item, error) {
	it := &Item{d: d, ctx: ctx, Repo: repo, N: n,
		R:   fmt.Sprintf("/repos/%s/%s", d.P.Owner, repo),
		Ref: fmt.Sprintf("%s/%s#%d", d.P.Owner, repo, n)}
	return it, it.Refresh()
}

// Refresh rereads the issue, its labels, and drops cached comments and timeline.
func (it *Item) Refresh() error {
	iss, err := it.d.F.Issue(it.ctx, it.d.P.Owner, it.Repo, it.N)
	if err != nil {
		return err
	}
	it.Issue = *iss
	it.Labels = map[string]int64{}
	it.StatusAll = nil
	for _, l := range iss.Labels {
		it.Labels[l.Name] = l.ID
		if strings.HasPrefix(l.Name, "status/") {
			it.StatusAll = append(it.StatusAll, l.Name)
		}
	}
	it.Status = ""
	if len(it.StatusAll) == 1 {
		it.Status = it.StatusAll[0]
	}
	it.comments = map[int][]forgeapi.Comment{}
	it.timeline, it.tlRead = nil, false
	return nil
}

// Has is whether the item carries a label.
func (it *Item) Has(name string) bool {
	_, ok := it.Labels[name]
	return ok
}

// say records a line of what plan does; callers print or fold them.
func (it *Item) sayf(format string, a ...any) {
	it.Lines = append(it.Lines, fmt.Sprintf(format, a...))
}

// Timeline is the issue's timeline, read once per refresh.
func (it *Item) Timeline() ([]forgeapi.TimelineEvent, error) {
	if !it.tlRead {
		tl, err := it.d.F.Timeline(it.ctx, it.d.P.Owner, it.Repo, it.N)
		if err != nil {
			return nil, err
		}
		it.timeline, it.tlRead = tl, true
	}
	return it.timeline, nil
}

// StatusSetAt is when the current status label was last added, and by whom.
func (it *Item) StatusSetAt() (time.Time, string, error) {
	tl, err := it.Timeline()
	if err != nil {
		return time.Time{}, "", err
	}
	var at time.Time
	var by string
	for _, e := range tl {
		if e.Type == "label" && e.Label != nil && e.Label.Name == it.Status && e.Body == "1" {
			at, by = e.CreatedAt, e.User.Login
		}
	}
	return at, by, nil
}

// LabelAddedBy is who last added label NAME, or "".
func (it *Item) LabelAddedBy(name string) (string, error) {
	tl, err := it.Timeline()
	if err != nil {
		return "", err
	}
	by := ""
	for _, e := range tl {
		if e.Type == "label" && e.Label != nil && e.Label.Name == name && e.Body == "1" {
			by = e.User.Login
		}
	}
	return by, nil
}

// SendBacks counts the item's send-back moves on its timeline.
func (it *Item) SendBacks() (int, error) {
	tl, err := it.Timeline()
	if err != nil {
		return 0, err
	}
	n, cur := 0, ""
	for _, e := range tl {
		if e.Type != "label" || e.Body != "1" || e.Label == nil || !strings.HasPrefix(e.Label.Name, "status/") {
			continue
		}
		to := strings.TrimPrefix(e.Label.Name, "status/")
		if sendBackMoves[[2]string{cur, to}] {
			n++
		}
		cur = to
	}
	return n, nil
}

var sendBackMoves = map[[2]string]bool{{"review", "implement"}: true, {"qa", "implement"}: true,
	{"qa", "review"}: true, {"merge", "implement"}: true, {"decide", "implement"}: true}

// Tracked is an external PR's tracking issue: the PR's number and opener.
type Tracked struct {
	PR     int
	Opener string
}

// Tracks is the external PR a tracking issue the dispatcher filed tracks, or nil.
// Only guppi's issues count: anyone can type a Tracks line.
func (it *Item) Tracks() *Tracked {
	re := regexp.MustCompile(`(?m)^Tracks ` + regexp.QuoteMeta(it.d.P.Owner+"/"+it.Repo) + `#(\d+), opened by (\S+?)\.?$`)
	m := re.FindStringSubmatch(it.Issue.Body)
	if m == nil || it.Issue.User.Login != it.d.Who.Guppi || !strings.HasPrefix(it.Issue.Title, ExtTitle) {
		return nil
	}
	n, _ := strconv.Atoi(m[1])
	return &Tracked{PR: n, Opener: m[2]}
}

// PR reads one pull request in full (list results omit mergeable).
func (it *Item) PR(n int) (*forgeapi.PullRequest, error) {
	return it.d.F.PullRequest(it.ctx, it.d.P.Owner, it.Repo, n)
}

// PRs is the item's pull requests: an external PR's tracked PR, or every PR whose
// body says Closes or Part of the item.
func (it *Item) PRs() ([]forgeapi.PullRequest, error) {
	if t := it.Tracks(); t != nil {
		p, err := it.PR(t.PR)
		if err != nil {
			return nil, err
		}
		return []forgeapi.PullRequest{*p}, nil
	}
	pat := regexp.MustCompile(fmt.Sprintf(`(?m)^(Closes|Part of) %s#%d\b`,
		regexp.QuoteMeta(it.d.P.Owner+"/"+it.Repo), it.N))
	var out []forgeapi.PullRequest
	for _, st := range []string{"open", "closed"} {
		ps, err := it.d.F.PullRequests(it.ctx, it.d.P.Owner, it.Repo, forgeapi.PullQuery{State: st, Recent: 50})
		if err != nil {
			return nil, err
		}
		for _, p := range ps {
			if pat.MatchString(p.Body) {
				out = append(out, p)
			}
		}
	}
	return out, nil
}

// Comments is an issue's or PR's comments, read once per refresh: the checks of one
// pass share them, so polling for the operator's answers costs no extra request.
func (it *Item) Comments(index int) ([]forgeapi.Comment, error) {
	if cs, ok := it.comments[index]; ok {
		return cs, nil
	}
	cs, err := it.d.F.Comments(it.ctx, it.d.P.Owner, it.Repo, index)
	if err != nil {
		return nil, err
	}
	it.comments[index] = cs
	return cs, nil
}

// -- writes -------------------------------------------------------------------

// Add adds labels.
func (it *Item) Add(dry bool, names ...string) error {
	it.sayf("  + %s", strings.Join(names, ", "))
	for _, n := range names {
		it.Changes = append(it.Changes, "+"+n)
	}
	if dry {
		return nil
	}
	return it.d.F.AddLabels(it.ctx, it.d.P.Owner, it.Repo, it.N, names, it.d.Who.Guppi)
}

// Remove removes a label the item carried when last read.
func (it *Item) Remove(name string, dry bool) error {
	id, ok := it.Labels[name]
	if !ok {
		return nil
	}
	it.sayf("  - %s", name)
	it.Changes = append(it.Changes, "-"+name)
	if dry {
		return nil
	}
	return it.d.F.RemoveLabel(it.ctx, it.d.P.Owner, it.Repo, it.N, forgeapi.Label{ID: id, Name: name})
}

// Comment posts a comment as guppi.
func (it *Item) Comment(body string, dry bool) error {
	it.sayf("  comment: %s", strings.SplitN(body, "\n", 2)[0])
	if dry {
		return nil
	}
	delete(it.comments, it.N)
	_, err := it.d.F.Comment(it.ctx, it.d.P.Owner, it.Repo, it.N, body, it.d.Who.Guppi)
	return err
}

// Close closes the issue.
func (it *Item) Close() error {
	closed := "closed"
	return it.d.F.EditIssue(it.ctx, it.d.P.Owner, it.Repo, it.N, forgeapi.IssueEdit{State: &closed})
}

// Boxes is the boxes launched for this item, oldest first, from their tags.
func (it *Item) Boxes() ([]Box, error) {
	return it.d.BoxesTagged(it.ctx, "item="+it.Ref)
}

// LegacyClaim is a claim comment from before claims moved to box tags.
type LegacyClaim struct {
	Box, Persona, Status, Event string
	At                          time.Time
}

var legacyClaimRe = regexp.MustCompile("^`claimed` by the dispatcher for (\\S+), box `(sbx_\\w+)` " +
	`\((status/[\w-]+|unplaced|None)\)(?:\. Event: (.*))?`)

// LegacyClaims is claim comments from before claims moved to box tags, oldest
// first. Read only so an item in flight across the change isn't handed to Khan
// again; nothing writes them now.
func (it *Item) LegacyClaims() ([]LegacyClaim, error) {
	cs, err := it.Comments(it.N)
	if err != nil {
		return nil, err
	}
	var out []LegacyClaim
	for _, c := range cs {
		m := legacyClaimRe.FindStringSubmatch(forgeapi.FirstLine(c.Body))
		if it.d.Who.Writer(c.User.Login) && m != nil {
			out = append(out, LegacyClaim{Box: m[2], Persona: m[1], Status: m[3], Event: m[4], At: utcSecond(c.CreatedAt)})
		}
	}
	return out, nil
}

// ClaimedBox is the newest box launched for the item, while `claimed` is on: the
// dispatcher launches one box at a time on an item, and only under the claim.
func (it *Item) ClaimedBox() (string, error) {
	if !it.Has(Claim) {
		return "", nil
	}
	bs, err := it.Boxes()
	if err != nil || len(bs) == 0 {
		return "", err
	}
	return bs[len(bs)-1].ID, nil
}

// ArchiveBox archives a finished stage box. Its workspace is kept until retention
// runs out (`discobox admin box unarchive` brings it back), so it can still be read.
func (it *Item) ArchiveBox(box string, dry bool) error {
	if box == "" {
		return nil
	}
	it.sayf("  archive %s", box)
	if dry {
		return nil
	}
	// A verdict can land before the agent ends its turn (Garfield posts, then keeps
	// checking). Wait for it to stop working.
	st, err := it.d.WaitBox(it.ctx, box, time.Time{}, 10*time.Minute)
	if err != nil {
		return err
	}
	if st == "" {
		it.sayf("  (left %s running: still busy after 10m; archive it by hand)", box)
		return nil
	}
	if err := it.d.D.Archive(it.ctx, box); err != nil {
		it.sayf("  (could not archive %s: %s)", box, trim(err.Error(), 200))
		return nil
	}
	// Archived, it makes no more requests: its usage is final. The proxy keeps its
	// requests only until the box is purged, so take them now.
	if err := it.d.U.Capture(it.ctx, box, false); err != nil {
		it.sayf("  (usage of %s not captured: %s)", box, trim(err.Error(), 200))
	}
	return nil
}

// Move moves the item to status TO: adds it (and extraAdd), removes the old status,
// the claim and extraRemove, checks the result, and archives the claimed box, whose
// stage was just transcribed.
func (it *Item) Move(to string, dry bool, extraAdd, extraRemove []string) error {
	old := it.Status
	box, err := it.ClaimedBox()
	if err != nil {
		return err
	}
	if old == "status/merge" && to != "status/done" {
		if err := it.withdrawHuman(dry); err != nil { // no longer waiting on a person's merge
			return err
		}
	}
	if err := it.Add(dry, append([]string{to}, extraAdd...)...); err != nil {
		return err
	}
	// Forgejo's exclusive scope drops the old status; remove it anyway, and the claim.
	for _, name := range append([]string{old, Claim}, extraRemove...) {
		if name != "" && name != to {
			if err := it.Remove(name, dry); err != nil {
				return err
			}
		}
	}
	if !dry {
		if err := it.Refresh(); err != nil {
			return err
		}
		if len(it.StatusAll) != 1 || it.StatusAll[0] != to {
			return fmt.Errorf("after the move %s has %v; fix by hand", it.Ref, it.StatusAll)
		}
	}
	return it.ArchiveBox(box, dry)
}

// URL is the issue's web address.
func (it *Item) URL() string {
	if it.Issue.HTMLURL != "" {
		return it.Issue.HTMLURL
	}
	return fmt.Sprintf("https://%s/%s/%s/issues/%d", it.d.P.Host, it.d.P.Owner, it.Repo, it.N)
}

func trim(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return s[:n]
	}
	return s
}

func q(s string) string { return url.QueryEscape(s) }
