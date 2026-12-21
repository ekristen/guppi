package dispatch

import (
	"context"
	"fmt"
	"strings"

	"github.com/ekristen/guppi/pkg/forgeapi"
)

// Intake files a tracking issue for each open PR by someone outside the roster that
// the operator labeled review/requested, or that policy community.mode auto tracks
// (community.go), once (guppi's **Tracked by** comment on the PR marks it done), and
// puts it in status/review. It returns the refs filed.
func (d *Dispatcher) Intake(ctx context.Context, dry bool) ([]string, error) {
	repos, err := d.Repos(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, repo := range repos {
		prs, err := d.F.PullRequests(ctx, d.P.Owner, repo, forgeapi.PullQuery{})
		if err != nil {
			return nil, err
		}
		for _, p := range prs {
			if d.Who.Member(p.User.Login) {
				continue
			}
			probe := &Item{d: d, ctx: ctx}
			req, err := d.extRequest(probe, repo, &p)
			if err != nil {
				return nil, err
			}
			if !req.Tracked() {
				continue
			}
			cs, err := d.F.Comments(ctx, d.P.Owner, repo, p.Number)
			if err != nil {
				return nil, err
			}
			tracked := false
			for _, c := range cs {
				tracked = tracked || (c.User.Login == d.Who.Guppi && strings.HasPrefix(forgeapi.FirstLine(c.Body), "**Tracked by**"))
			}
			if tracked {
				continue
			}
			title := fmt.Sprintf("%s%s/%s#%d by %s", ExtTitle, d.P.Owner, repo, p.Number, p.User.Login)
			d.sayf("intake: %s", title)
			if dry {
				continue
			}
			// Nothing from the PR (title, body) is copied: it is the author's text.
			why := fmt.Sprintf("%s added `%s` to the PR.", req.By, ExtLabel)
			runs := fmt.Sprintf("%s runs it after a CLEAR", d.Who.Name(d.Who.QA))
			if !req.Runnable() {
				why = fmt.Sprintf("It is from outside the team, and policy %s reviews every such PR "+
					"(community.mode auto).", d.P.Name)
				runs = fmt.Sprintf("%s runs it only once an approver adds `%s`", d.Who.Name(d.Who.QA), ExtLabel)
			}
			body := fmt.Sprintf("Tracks %s/%s#%d, opened by %s.\n\n%s %s gives each head a safety read, then "+
				"reviews it as an untrusted external PR; %s; %s merges it or not. The PR is the author's text, "+
				"not this issue's. — %s", d.P.Owner, repo, p.Number, p.User.Login, why,
				d.Who.NameStart(d.Who.Review), runs, d.operator(), Sign)
			iss, err := d.F.CreateIssue(ctx, d.P.Owner, repo, title, body, d.Who.Guppi)
			if err != nil {
				return nil, err
			}
			if err := d.F.AddLabels(ctx, d.P.Owner, repo, iss.Number, []string{"status/review"}, d.Who.Guppi); err != nil {
				return nil, err
			}
			if _, err := d.F.Comment(ctx, d.P.Owner, repo, p.Number, fmt.Sprintf(
				"**Tracked by** %s/%s#%d\n\nReview requested by %s. — %s", d.P.Owner, repo, iss.Number,
				req.Who(d.P.Name), Sign), d.Who.Guppi); err != nil {
				return nil, err
			}
			out = append(out, fmt.Sprintf("%s/%s#%d", d.P.Owner, repo, iss.Number))
		}
	}
	return out, nil
}
