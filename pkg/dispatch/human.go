package dispatch

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ekristen/guppi/pkg/forgeapi"
	"github.com/ekristen/guppi/pkg/policy"
)

// reviewRequest makes or withdraws a review request (Forgejo wants write:repository
// on the token). A notification: a refusal is logged and the loop goes on, since
// the item waits on the person either way.
func (it *Item) reviewRequest(method string, pr int, who string) {
	err := it.d.F.RequestReview(it.ctx, it.d.P.Owner, it.Repo, pr, who, method == "DELETE", it.d.Who.Guppi)
	if err != nil {
		verb := "made"
		if method == "DELETE" {
			verb = "withdrawn"
		}
		it.sayf("  (review request not %s: %s)", verb, err)
	}
}

func requested(p *forgeapi.PullRequest, who string) bool {
	for _, u := range p.RequestedReviewers {
		if u.Login == who {
			return true
		}
	}
	return false
}

// approvers are the logins whose decision counts on the portfolio: its operator's
// approvers, else the policy's human_reviewer (portfolio.Approvers).
func (d *Dispatcher) approvers() ([]string, error) {
	hr, err := humanReviewer()
	if err != nil {
		return nil, err
	}
	return d.P.Approvers(hr), nil
}

// isApprover is whether LOGIN's decision counts.
func (d *Dispatcher) isApprover(login string) (bool, error) {
	as, err := d.approvers()
	if err != nil {
		return false, err
	}
	return login != "" && slices.Contains(as, login), nil
}

// reviewers are whose review a PR waiting on a person's merge requests: the
// operator's reviewers, else human_reviewer, else the approvers.
func (d *Dispatcher) reviewers() ([]string, error) {
	hr, err := humanReviewer()
	if err != nil {
		return nil, err
	}
	return d.P.Reviewers(hr), nil
}

// requestHuman requests the operator's reviewers' review on each open PR of an
// item that waits on a person's merge, so it's in their review-requested lists.
// Once: a PR that already names a reviewer is left alone for that reviewer.
func (it *Item) requestHuman(prs []forgeapi.PullRequest, dry bool) error {
	whos, err := it.d.reviewers()
	if err != nil || len(whos) == 0 {
		return err
	}
	for _, p := range prs {
		full, err := it.PR(p.Number)
		if err != nil {
			return err
		}
		for _, who := range whos {
			if requested(full, who) {
				continue
			}
			it.sayf("  requesting a review from %s on PR #%d", who, full.Number)
			if !dry {
				it.reviewRequest("POST", full.Number, who)
			}
		}
	}
	return nil
}

// withdrawHuman takes the request back when the item leaves status/merge unmerged
// (sent back), so a stale request doesn't sit on the person's list.
func (it *Item) withdrawHuman(dry bool) error {
	whos, err := it.d.reviewers()
	if err != nil || len(whos) == 0 {
		return err
	}
	prs, err := it.PRs()
	if err != nil {
		return err
	}
	for _, p := range prs {
		if p.State != "open" {
			continue
		}
		full, err := it.PR(p.Number)
		if err != nil {
			return err
		}
		for _, who := range whos {
			if requested(full, who) {
				it.sayf("  review request to %s withdrawn on PR #%d", who, full.Number)
				if !dry {
					it.reviewRequest("DELETE", full.Number, who)
				}
			}
		}
	}
	return nil
}

// approverReviews is each approver's newest review on the PR (approve, request
// changes, or comment), by login: an approver's later review replaces their
// earlier one, and never another approver's.
func (it *Item) approverReviews(pr int) (map[string]*forgeapi.Review, error) {
	as, err := it.d.approvers()
	if err != nil || len(as) == 0 {
		return nil, err
	}
	revs, err := it.d.F.Reviews(it.ctx, it.d.P.Owner, it.Repo, pr)
	if err != nil {
		return nil, err
	}
	out := map[string]*forgeapi.Review{}
	for i := range revs {
		r := &revs[i]
		if !slices.Contains(as, r.User.Login) || (r.State != "APPROVED" && r.State != "REQUEST_CHANGES" && r.State != "COMMENT") {
			continue
		}
		if best := out[r.User.Login]; best == nil || r.SubmittedAt.After(best.SubmittedAt) {
			out[r.User.Login] = r
		}
	}
	return out, nil
}

// approvedHead is an approver's approval of the PR's current head that counts as
// the merge: the newest approval at the head, neither stale nor dismissed, while
// no approver's newest review requests changes.
func (it *Item) approvedHead(pr int) (string, *forgeapi.Review, error) {
	p, err := it.PR(pr)
	if err != nil {
		return "", nil, err
	}
	revs, err := it.approverReviews(pr)
	if err != nil {
		return "", nil, err
	}
	h := p.Head.SHA
	var best *forgeapi.Review
	for _, r := range revs {
		if r.State == "REQUEST_CHANGES" && !r.Dismissed {
			return "", nil, nil
		}
		if r.State == "APPROVED" && r.CommitID == h && !r.Stale && !r.Dismissed &&
			(best == nil || r.SubmittedAt.After(best.SubmittedAt)) {
			best = r
		}
	}
	if best == nil {
		return "", nil, nil
	}
	return h, best, nil
}

const changesHead = "**Changes requested**"

// operatorChanges is the newest of the approvers' newest reviews on the item's one
// open PR that requests changes, if it is newer than the work it judges and hasn't
// been sent back yet (guppi's **Changes requested** comment names the review).
func (it *Item) operatorChanges(open []forgeapi.PullRequest) (int, *forgeapi.Review, error) {
	if len(open) != 1 {
		return 0, nil, nil
	}
	pr := open[0].Number
	revs, err := it.approverReviews(pr)
	if err != nil {
		return 0, nil, err
	}
	var r *forgeapi.Review
	for _, x := range revs {
		if x.State == "REQUEST_CHANGES" && (r == nil || x.SubmittedAt.After(r.SubmittedAt)) {
			r = x
		}
	}
	if r == nil {
		return 0, nil, nil
	}
	// It must be about the work as it stands: newer than the developer's latest
	// completion report (an external PR has none: newer than its status).
	cs, err := it.Comments(pr)
	if err != nil {
		return 0, nil, err
	}
	var since time.Time
	if it.Tracks() == nil {
		for _, a := range Artifacts(it.d.Who, cs, it.Ref) {
			if a.Kind == "report" && a.C.CreatedAt.After(since) {
				since = a.C.CreatedAt
			}
		}
	}
	if since.IsZero() {
		if since, _, err = it.StatusSetAt(); err != nil {
			return 0, nil, err
		}
	}
	haveSince := !since.IsZero()
	if r.State != "REQUEST_CHANGES" || r.Dismissed || !haveSince || utcSecond(r.SubmittedAt).Before(utcSecond(since)) {
		return 0, nil, nil
	}
	tag := fmt.Sprintf("review %d ", r.ID)
	mine, err := it.Comments(it.N)
	if err != nil {
		return 0, nil, err
	}
	for _, c := range mine {
		if c.User.Login == it.d.Who.Guppi && strings.HasPrefix(forgeapi.FirstLine(c.Body), changesHead) && strings.Contains(c.Body, tag) {
			return 0, nil, nil
		}
	}
	return pr, r, nil
}

// sendBackOnChanges: the operator's changes-requested review is their send-back. The item
// returns to status/implement, and the developer answers it in a fix round, or an
// external PR's contributor pushes. It waits for a stage box that is still working,
// so its verdict is never transcribed over the operator's. Not counted toward the cap.
// Returns a one-line outcome, or "" when there is nothing to do.
func (it *Item) sendBackOnChanges(open []forgeapi.PullRequest, dry bool) (string, error) {
	switch it.Status {
	case "status/review", "status/qa", "status/merge":
	default:
		return "", nil
	}
	pr, r, err := it.operatorChanges(open)
	if err != nil || r == nil {
		return "", err
	}
	if it.Has(Claim) {
		box, err := it.ClaimedBox()
		if err != nil {
			return "", err
		}
		if box != "" {
			boxSt, st, _, err := it.d.AgentState(it.ctx, box)
			if err != nil {
				return "", err
			}
			if (boxSt == "running" || boxSt == "starting" || boxSt == "creating") && !idle(st) {
				return fmt.Sprintf("waiting for %s to finish before sending back on %s's review", box, r.User.Login), nil
			}
		}
	}
	if dry {
		return fmt.Sprintf("would send back to status/implement on %s's review of PR #%d", r.User.Login, pr), nil
	}
	who := it.d.Who.Dev
	if it.Tracks() != nil {
		who = "the contributor"
	}
	if err := it.Move("status/implement", false, nil, []string{"needs/decision"}); err != nil {
		return "", err
	}
	link := r.HTMLURL
	if link == "" {
		link = fmt.Sprintf("review %d", r.ID)
	}
	commit := r.CommitID
	if len(commit) > 12 {
		commit = commit[:12]
	}
	body := fmt.Sprintf("%s — %s\n\n%s requested changes on PR %s/%s#%d (%s; review %d at `%s`). Back to "+
		"status/implement: %s answers it on the same branch. It doesn't count toward the send-back cap. — %s",
		changesHead, it.Ref, r.User.Login, it.d.P.Owner, it.Repo, pr, link, r.ID, commit, who, Sign)
	if err := it.Comment(body, false); err != nil {
		return "", err
	}
	return fmt.Sprintf("sent back to status/implement on %s's review of PR #%d", r.User.Login, pr), nil
}

// mergeOnApproval: the operator's approval of an item's PR at its current head is
// their merge. The dispatcher makes it as merge-gate, pinned to that head, so a push after
// the approval can't land. Only for one open PR, once per approval.
func (it *Item) mergeOnApproval(open []forgeapi.PullRequest, dry bool) (string, error) {
	if len(open) != 1 {
		return "", nil
	}
	pr := open[0].Number
	h, r, err := it.approvedHead(pr)
	if err != nil || r == nil {
		return "", err
	}
	cs, err := it.Comments(it.N)
	if err != nil {
		return "", err
	}
	for _, c := range cs {
		if c.User.Login == it.d.Who.Merge && !c.CreatedAt.Before(r.SubmittedAt) &&
			strings.HasPrefix(forgeapi.FirstLine(c.Body), "**Not auto-merged**") {
			return "", nil // this approval was tried and refused: the operator's again
		}
	}
	pol, err := policy.Load()
	if err != nil {
		return "", err
	}
	method := pol.MergeMethod()
	if dry {
		return fmt.Sprintf("would merge PR #%d at %s on %s's approval", pr, h[:12], r.User.Login), nil
	}
	refused, err := it.d.F.Merge(it.ctx, it.d.P.Owner, it.Repo, pr, forgeapi.Merge{Method: method, Head: h}, it.d.Who.Merge)
	if err != nil {
		return "", err
	}
	if refused != nil {
		code, body := refused.Code, refused.Body
		msg := fmt.Sprintf("**Not auto-merged** — %s\n\n%s approved PR #%d at `%s`, and the merge pinned to it was "+
			"refused: HTTP %d %s. %s merges this one.", it.Ref, r.User.Login, pr, h, code, trim(body, 160),
			it.d.operator())
		if _, err := it.d.F.Comment(it.ctx, it.d.P.Owner, it.Repo, it.N, msg, it.d.Who.Merge); err != nil {
			return "", err
		}
		return fmt.Sprintf("merge on approval refused: HTTP %d", code), nil
	}
	msg := fmt.Sprintf("**Merged on approval** — %s\n\nPR %s/%s#%d at `%s`, by %s, on %s's approval of `%s` (%s).",
		it.Ref, it.d.P.Owner, it.Repo, pr, h, method, r.User.Login, h, r.HTMLURL)
	if _, err := it.d.F.Comment(it.ctx, it.d.P.Owner, it.Repo, it.N, msg, it.d.Who.Merge); err != nil {
		return "", err
	}
	return fmt.Sprintf("merged PR #%d at %s on %s's approval", pr, h[:12], r.User.Login), nil
}

// asksOperator is whether Khan's comment C waits on the operator's answer: a **Decision
// needed** anywhere, or a **Plan** while the item is in status/drafted (plan-issue
// step 6: "approve", "decline" or changes). Its kind, or "".
func (it *Item) asksOperator(c forgeapi.Comment) string {
	fl := forgeapi.FirstLine(c.Body)
	switch {
	case strings.HasPrefix(fl, "**Decision needed**"):
		return "**Decision needed**"
	case it.Status == "status/drafted" && strings.HasPrefix(fl, "**Plan** — "):
		return "**Plan**"
	}
	return ""
}

// operatorAnswered is an approver's answer to Khan (answeredAsk) or, failing
// that, a comment addressed to him (operatorComment), whose kind is CommentKind.
// Nil when Khan has nothing new from an approver.
func (it *Item) operatorAnswered() (*forgeapi.Comment, string, error) {
	as, err := it.d.approvers()
	if err != nil || len(as) == 0 {
		return nil, "", err
	}
	cs, err := it.Comments(it.N)
	if err != nil {
		return nil, "", err
	}
	ans, kind, err := it.answeredAsk(cs, as)
	if err != nil || ans != nil {
		return ans, kind, err
	}
	c, err := it.operatorComment(cs, as)
	if err != nil || c == nil {
		return nil, "", err
	}
	return c, CommentKind, nil
}

// CommentKind is what operatorAnswered calls a comment addressed to Khan that
// answers nothing he asked.
const CommentKind = "comment"

// answeredAsk is an approver's newest comment after Khan's newest **Decision
// needed** on the item, or after his newest **Plan** on an item in status/drafted,
// if Khan hasn't been launched on it yet (an `answer` box created since); and what
// it answers.
func (it *Item) answeredAsk(cs []forgeapi.Comment, as []string) (*forgeapi.Comment, string, error) {
	var asked *forgeapi.Comment
	kind := ""
	for i := range cs {
		if k := it.asksOperator(cs[i]); cs[i].User.Login == it.d.Who.PM && k != "" {
			asked, kind = &cs[i], k
		}
	}
	if asked == nil {
		return nil, "", nil
	}
	since := utcSecond(asked.CreatedAt)
	var ans *forgeapi.Comment
	for i := range cs {
		if slices.Contains(as, cs[i].User.Login) && utcSecond(cs[i].CreatedAt).After(since) {
			ans = &cs[i]
		}
	}
	if ans == nil {
		return nil, "", nil
	}
	at := utcSecond(ans.CreatedAt)
	boxes, err := it.Boxes()
	if err != nil {
		return nil, "", err
	}
	for _, b := range boxes {
		if b.Persona == it.d.Who.PM && b.Event == "answer" && !b.At.Before(at) {
			return nil, "", nil
		}
	}
	return ans, kind, nil
}

// extRequested is the approver who added review/requested to the PR last, while it
// carries it; "" when it doesn't, or someone else added it.
func (d *Dispatcher) extRequested(it *Item, repo string, pr int) (string, error) {
	as, err := d.approvers()
	if err != nil {
		return "", err
	}
	tl, err := d.F.Timeline(it.ctx, d.P.Owner, repo, pr)
	if err != nil {
		return "", err
	}
	by := ""
	for _, e := range tl {
		if e.Type == "label" && e.Label != nil && e.Label.Name == ExtLabel {
			if e.Body == "1" {
				by = e.User.Login
			} else {
				by = ""
			}
		}
	}
	if by == "" || !slices.Contains(as, by) {
		return "", nil
	}
	return by, nil
}

var (
	reviewedRe = regexp.MustCompile("Reviewed `([0-9a-f]{7,40})`")
	verifiedRe = regexp.MustCompile("Verified `([0-9a-f]{7,40})`")
)

// lastJudgedHead is the commit Garfield or Mulder last named in a verdict on the PR.
func (it *Item) lastJudgedHead(pr int) (string, error) {
	cs, err := it.Comments(pr)
	if err != nil {
		return "", err
	}
	sha := ""
	for _, c := range cs {
		var m []string
		fl := forgeapi.FirstLine(c.Body)
		switch {
		case c.User.Login == it.d.Who.Review && strings.HasPrefix(fl, "**Review:"):
			m = reviewedRe.FindStringSubmatch(c.Body)
		case c.User.Login == it.d.Who.QA && strings.HasPrefix(fl, "**Verification:"):
			m = verifiedRe.FindStringSubmatch(c.Body)
		}
		if m != nil {
			sha = m[1]
		}
	}
	return sha, nil
}

func idle(st string) bool {
	switch st {
	case "done", "blocked", "idle", "exited", "finished":
		return true
	}
	return false
}
