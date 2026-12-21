package dispatch

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/ekristen/guppi/pkg/forgeapi"
	"github.com/ekristen/guppi/pkg/policy"
)

// neverAuthorized are the classes no policy authorizes, whatever its file says
// (authorize-issue, step 3, check 2).
var neverAuthorized = map[string]bool{"class/security": true, "class/compliance": true,
	"class/feature": true, "class/question": true}

// inFlight are the statuses max_in_flight counts (authorize-issue, step 3, check 8).
var inFlight = []string{"status/implement", "status/review", "status/qa"}

// leftInBacklog is what an item in status/backlog waits on once Khan has had its
// backlog event and left it there: KindIdle when it waits on nothing the operator
// does, KindOperator with the reason otherwise. Without it, an item Khan couldn't
// authorize looks idle forever.
func (it *Item) leftInBacklog(pol *policy.Lab) (kind, why string, err error) {
	setAt, _, err := it.StatusSetAt()
	if err != nil {
		return "", "", err
	}
	setAt = utcSecond(setAt)
	cs, err := it.Comments(it.N)
	if err != nil {
		return "", "", err
	}
	for _, c := range cs {
		if c.User.Login == it.d.Who.PM && !utcSecond(c.CreatedAt).Before(setAt) &&
			strings.HasPrefix(forgeapi.FirstLine(c.Body), "**Authorized (policy") {
			return KindIdle, it.d.Who.PMNameStart() + " authorized it; waiting for the move to status/implement", nil
		}
	}
	kids, err := it.Children()
	if err != nil {
		return "", "", err
	}
	if len(kids) > 0 {
		return tracking(it.Repo, kids)
	}
	class := ""
	for name := range it.Labels {
		if strings.HasPrefix(name, "class/") {
			class = name
		}
	}
	switch {
	case class == "":
		return KindOperator, "no class/ label, so no policy can authorize it: an approver comments `build`", nil
	case neverAuthorized[class] || (len(pol.Authorize.Classes) > 0 && !contains(pol.Authorize.Classes, class)):
		return KindOperator, class + " is never authorized by policy: an approver comments `build`", nil
	}
	return KindOperator, it.d.Who.PMNameStart() + " left it unauthorized and posted no reason: an approver comments `build`, " +
		"or asks @" + it.d.Who.PM + " why on the issue", nil
}

// tracking is the outcome for a plan's parent: it waits on its children, and on the
// operator only to close it once every child is closed.
func tracking(repo string, kids []forgeapi.Found) (kind, why string, err error) {
	open := 0
	var parts []string
	for i := range kids {
		k := &kids[i]
		ref := fmt.Sprintf("%s#%d", k.Repo, k.Number)
		if k.Repo == repo {
			ref = fmt.Sprintf("#%d", k.Number)
		}
		st := "closed"
		if k.State != "closed" {
			open++
			st = "no status"
			for _, l := range k.Labels {
				if strings.HasPrefix(l.Name, "status/") {
					st = strings.TrimPrefix(l.Name, "status/")
				}
			}
		}
		parts = append(parts, fmt.Sprintf("%s %s", ref, st))
	}
	list := strings.Join(parts, ", ")
	if open == 0 {
		return KindOperator, fmt.Sprintf("tracks %s; every child is closed: an approver closes it", list), nil
	}
	return KindIdle, "tracks " + list, nil
}

// Children is the issues in the portfolio whose body names the item as their
// parent (`Part of OWNER/REPO#N`, plan-issue step 3), lowest number first.
func (it *Item) Children() ([]forgeapi.Found, error) {
	ref := fmt.Sprintf("%s/%s#%d", it.d.P.Owner, it.Repo, it.N)
	found, err := it.d.F.Search(it.ctx, it.d.P.Owner, forgeapi.IssueQuery{State: "all", Text: ref})
	if err != nil {
		return nil, err
	}
	re := regexp.MustCompile(`(?m)^Part of ` + regexp.QuoteMeta(ref) + `\b`)
	var out []forgeapi.Found
	for i := range found {
		f := &found[i]
		if (f.Repo == it.Repo && f.Number == it.N) || f.PullRequest != nil || !re.MatchString(f.Body) {
			continue
		}
		out = append(out, *f)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Repo != out[j].Repo {
			return out[i].Repo < out[j].Repo
		}
		return out[i].Number < out[j].Number
	})
	return out, nil
}

// InFlightFacts is what Khan is told about max_in_flight with a backlog event, so
// his authorization check reads a number the dispatcher counted, with its own
// token, instead of searching from his box: "" when the policy sets no limit.
func (it *Item) InFlightFacts(limit int) (string, error) {
	if limit <= 0 {
		return "", nil
	}
	seen := map[string]bool{}
	for _, st := range inFlight {
		found, err := it.d.F.Search(it.ctx, it.d.P.Owner, forgeapi.IssueQuery{Labels: []string{st}})
		if err != nil {
			return "", err
		}
		for i := range found {
			if f := &found[i]; f.PullRequest == nil {
				seen[fmt.Sprintf("%s#%d", f.Repo, f.Number)] = true
			}
		}
	}
	return fmt.Sprintf(" Items in status/implement, review or qa in this portfolio now: %d, max_in_flight %d.",
		len(seen), limit), nil
}

// operatorComment is an approver's newest comment on the item that Khan hasn't
// been launched on, when it is addressed to him: it mentions him, or the item is
// one he left in status/backlog and it came after his box there. Nil otherwise.
// Only comments after Khan's newest box on the item count, so an old comment never
// starts him; a command (commands.go) is guppi's to carry out, not his.
func (it *Item) operatorComment(cs []forgeapi.Comment, approvers []string) (*forgeapi.Comment, error) {
	boxes, err := it.Boxes()
	if err != nil {
		return nil, err
	}
	var last time.Time
	leftBacklog := false
	for _, b := range boxes {
		if b.Persona == it.d.Who.PM && b.At.After(last) {
			last, leftBacklog = b.At, b.Event == "backlog"
		}
	}
	leftBacklog = leftBacklog && it.Status == "status/backlog"
	mention := regexp.MustCompile(`(?i)(^|[^\w@/.-])@` + regexp.QuoteMeta(it.d.Who.PM) + `\b`)
	for i := len(cs) - 1; i >= 0; i-- {
		c := &cs[i]
		if !utcSecond(c.CreatedAt).After(utcSecond(last)) {
			break
		}
		if !slices.Contains(approvers, c.User.Login) || parseCommand(c.Body) != "" {
			continue
		}
		if leftBacklog || mention.MatchString(c.Body) {
			return c, nil
		}
	}
	return nil, nil
}
