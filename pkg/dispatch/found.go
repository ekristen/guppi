package dispatch

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ekristen/guppi/pkg/forgeapi"
	"github.com/ekristen/guppi/pkg/policy"
)

// A found bug's body starts with the line Khan writes when he files it
// (authorize-issue, "Bugs found along the way"):
//
//	Found by <agent> while working OWNER/REPO#N (PR OWNER/REPO#P): <link>.
var foundRe = regexp.MustCompile(`^Found by .+? while working ([\w.-]+)/([\w.-]+)#(\d+)\b`)

// maxChain bounds how far FoundChain follows the links, against a loop.
const maxChain = 10

// FoundWindow is how far back the daily cap counts.
const FoundWindow = 24 * time.Hour

// foundParent is the item a found bug was found while working on, from its body.
func foundParent(body string) (owner, repo string, n int, ok bool) {
	m := foundRe.FindStringSubmatch(strings.TrimSpace(body))
	if m == nil {
		return "", "", 0, false
	}
	n, err := strconv.Atoi(m[3])
	if err != nil {
		return "", "", 0, false
	}
	return m[1], m[2], n, true
}

// IsFound is whether the item is a bug Khan filed from a found-bug entry.
func (it *Item) IsFound() bool {
	_, _, _, ok := foundParent(it.Issue.Body)
	return ok
}

// FoundChain is the found-bug depth of the item and the items above it, nearest
// first. Depth 0: not a found bug. 1: found while working an item that isn't one.
// 2: found while working a depth-1 bug, and so on. A link the dispatcher can't
// follow (another owner, a missing issue) still counts, and ends the chain.
func (it *Item) FoundChain() (int, []string, error) {
	depth, chain := 0, []string(nil)
	seen := map[string]bool{it.Ref: true}
	body := it.Issue.Body
	for depth < maxChain {
		owner, repo, n, ok := foundParent(body)
		if !ok {
			break
		}
		ref := fmt.Sprintf("%s/%s#%d", owner, repo, n)
		depth++
		chain = append(chain, ref)
		if owner != it.d.P.Owner || seen[ref] {
			break
		}
		seen[ref] = true
		parent, err := it.d.F.Issue(it.ctx, owner, repo, n)
		if forgeapi.NotFound(err) {
			break
		}
		if err != nil {
			return 0, nil, err
		}
		body = parent.Body
	}
	return depth, chain, nil
}

// FoundAuthorized is the found bugs in the portfolio that took `auto/authorized`
// since SINCE, by reference.
func (d *Dispatcher) FoundAuthorized(ctx context.Context, since time.Time) ([]string, error) {
	found, err := d.F.Search(ctx, d.P.Owner, forgeapi.IssueQuery{State: "all", Labels: []string{"auto/authorized"},
		Since: since})
	if err != nil {
		return nil, err
	}
	var out []string
	for _, s := range found {
		if _, _, _, ok := foundParent(s.Body); !ok {
			continue
		}
		tl, err := d.F.Timeline(ctx, d.P.Owner, s.Repo, s.Number)
		if err != nil {
			return nil, err
		}
		for _, e := range tl {
			if e.Type == "label" && e.Label != nil && e.Label.Name == "auto/authorized" && e.Body == "1" &&
				!e.CreatedAt.Before(since) {
				out = append(out, fmt.Sprintf("%s/%s#%d", d.P.Owner, s.Repo, s.Number))
				break
			}
		}
	}
	return out, nil
}

// FoundFacts is what Khan is told about a found bug in the backlog, so his
// authorization check reads numbers the dispatcher counted: "" when the item isn't
// a found bug or the policy sets no limit.
func (it *Item) FoundFacts(fb *policy.FoundBugs) (string, error) {
	if fb == nil || !it.IsFound() {
		return "", nil
	}
	depth, chain, err := it.FoundChain()
	if err != nil {
		return "", err
	}
	authorized, err := it.d.FoundAuthorized(it.ctx, time.Now().Add(-FoundWindow))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(" It is a found bug: chain depth %d (found while working %s), max_depth %d; found bugs "+
		"authorized in this portfolio in the last 24h: %d, max_per_day %d.", depth, strings.Join(chain, " ← "),
		fb.MaxDepth, len(authorized), fb.MaxPerDay), nil
}

// FoundOverLimit is why an authorized found bug may not start, or "" when it may:
// the dispatcher's own check of the found-bug limits, behind Khan's. It counts only
// the bug's first start (no PR yet); a send-back is the same authorization.
func (it *Item) FoundOverLimit(fb *policy.FoundBugs) (string, error) {
	if fb == nil || it.Status != "status/implement" || !it.Has("auto/authorized") || !it.IsFound() {
		return "", nil
	}
	prs, err := it.PRs()
	if err != nil || len(prs) > 0 {
		return "", err
	}
	depth, chain, err := it.FoundChain()
	if err != nil {
		return "", err
	}
	if fb.MaxDepth > 0 && depth > fb.MaxDepth {
		return fmt.Sprintf("found-bug chain depth %d (found while working %s) is past max_depth %d", depth,
			strings.Join(chain, " ← "), fb.MaxDepth), nil
	}
	if fb.MaxPerDay > 0 {
		authorized, err := it.d.FoundAuthorized(it.ctx, time.Now().Add(-FoundWindow))
		if err != nil {
			return "", err
		}
		others := 0
		for _, ref := range authorized {
			if ref != it.Ref {
				others++
			}
		}
		if others >= fb.MaxPerDay {
			return fmt.Sprintf("%d other found bugs were authorized in the last 24h, at max_per_day %d",
				others, fb.MaxPerDay), nil
		}
	}
	return "", nil
}

// holdFound moves an authorized found bug over the limit back to the backlog for
// the operator, and says why.
func (it *Item) holdFound(why string, dry bool) error {
	pol, err := policy.Load()
	if err != nil {
		return err
	}
	body := fmt.Sprintf("**Found-bug limit (policy %s)** — %s\n\nThe %s is %s, so the dispatcher moved it back "+
		"to `status/backlog` with `needs/decision` instead of starting it. To go ahead, %s moves it to "+
		"`status/implement`.", pol.Portfolio, it.Ref, "found-bug limit", why, it.d.operator())
	if err := it.Comment(body, dry); err != nil {
		return err
	}
	return it.Move("status/backlog", dry, []string{"needs/decision"}, nil)
}
