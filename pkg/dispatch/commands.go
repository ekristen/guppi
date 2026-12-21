package dispatch

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ekristen/guppi/pkg/forgeapi"
)

// Commands an approver gives by comment: the comment's first line is the word
// alone ("approve", "/build", "Hold."), so prose that merely mentions one is no
// command. guppi makes the move as itself and answers with a **Command** comment
// that names the approver and the comment, which is also how it knows a command
// was carried out.
//
//	approve  status/idea: to status/requested, Khan plans it
//	         status/backlog: to status/implement, as the approver's authorization
//	         status/drafted: the plan answer, left to Khan (operatorAnswered)
//	plan     status/idea or status/backlog: to status/requested
//	build    status/backlog or status/drafted: to status/implement, as the approver's
//	         authorization (it waits for a person's merge: the gate merges only
//	         auto/authorized)
//	hold     anywhere: adds needs/decision
//
// approve and build never move a plan's parent: its children are what gets built.
//
// A command counts once, from an approver, only when it is newer than the item's
// current status; a comment Khan's question waits on is an answer, not a command.
var commandWords = map[string]string{"approve": "approve", "approved": "approve", "plan": "plan",
	"build": "build", "hold": "hold"}

const commandHead = "**Command**"

// parseCommand is the command a comment's first line gives, or "".
func parseCommand(body string) string {
	w := strings.ToLower(strings.TrimSpace(forgeapi.FirstLine(body)))
	w = strings.TrimPrefix(w, "/")
	w = strings.TrimRight(w, ".! ")
	return commandWords[w]
}

// pendingCommand is the oldest approver command on the item that guppi hasn't
// answered and that is newer than the item's status, or nil.
func (it *Item) pendingCommand() (*forgeapi.Comment, string, error) {
	cs, err := it.Comments(it.N)
	if err != nil {
		return nil, "", err
	}
	setAt, _, err := it.StatusSetAt()
	if err != nil {
		return nil, "", err
	}
	answered := map[string]bool{}
	for _, c := range cs {
		if c.User.Login == it.d.Who.Guppi && strings.HasPrefix(forgeapi.FirstLine(c.Body), commandHead) {
			for _, f := range strings.Fields(c.Body) {
				answered[strings.Trim(f, "(),.;:")] = true
			}
		}
	}
	for i := range cs {
		c := &cs[i]
		cmd := parseCommand(c.Body)
		if cmd == "" || answered[fmt.Sprintf("c%d", c.ID)] || utcSecond(c.CreatedAt).Before(utcSecond(setAt)) {
			continue
		}
		ok, err := it.d.isApprover(c.User.Login)
		if err != nil {
			return nil, "", err
		}
		if ok {
			return c, cmd, nil
		}
	}
	return nil, "", nil
}

// hasKhan is whether Khan has posted a comment whose first line starts with one of
// HEADS on the item: his Scope or Plan, what a build works from.
func (it *Item) hasKhan(heads ...string) (bool, error) {
	cs, err := it.Comments(it.N)
	if err != nil {
		return false, err
	}
	for _, c := range cs {
		fl := forgeapi.FirstLine(c.Body)
		for _, h := range heads {
			if c.User.Login == it.d.Who.PM && strings.HasPrefix(fl, h) {
				return true, nil
			}
		}
	}
	return false, nil
}

// command carries out the item's pending approver command, if any, and returns
// what it did ("" for nothing). With dry it only says what it would do.
func (it *Item) command(dry bool) (string, error) {
	c, cmd, err := it.pendingCommand()
	if err != nil || c == nil {
		return "", err
	}
	// An answer Khan waits on (a plan in status/drafted, a decision) is his to act on.
	if ans, _, err := it.operatorAnswered(); err != nil {
		return "", err
	} else if ans != nil && ans.ID == c.ID {
		return "", nil
	}
	if it.Has(Claim) {
		return "", nil // a box has the item: the command waits for its turn to end
	}
	who, st := c.User.Login, it.Status
	to, why := "", ""
	switch {
	case cmd == "hold":
		if it.Has("needs/decision") {
			why = "it already carries needs/decision"
		}
	case (cmd == "approve" || cmd == "plan") && st == "status/idea",
		cmd == "plan" && st == "status/backlog":
		to = "status/requested"
	case (cmd == "approve" && st == "status/backlog") || (cmd == "build" && (st == "status/backlog" || st == "status/drafted")):
		ok, err := it.hasKhan("**Scope**", "**Plan** — ")
		if err != nil {
			return "", err
		}
		kids, err := it.Children()
		if err != nil {
			return "", err
		}
		if len(kids) > 0 {
			refs := make([]string, 0, len(kids))
			for i := range kids {
				refs = append(refs, fmt.Sprintf("%s/%s#%d", it.d.P.Owner, kids[i].Repo, kids[i].Number))
			}
			why = fmt.Sprintf("it tracks the issues filed from its plan (%s); `build` those instead", strings.Join(refs, ", "))
		} else if !ok {
			why = "there is no **Scope** or **Plan** from " + it.d.Who.PM + " to build from yet; `plan` asks for one"
		} else {
			to = "status/implement"
		}
	case cmd == "build" && st == "status/idea":
		why = "an idea has no plan to build from yet; `approve` or `plan` asks " + it.d.Who.PM + " for one"
	default:
		why = fmt.Sprintf("`%s` does nothing in %s", cmd, st)
	}
	var did string
	switch {
	case why != "":
		did = "nothing moved: " + why
	case cmd == "hold":
		did = "added needs/decision"
	default:
		did = fmt.Sprintf("%s → %s", st, to)
		if to == "status/implement" {
			did += ", authorized by " + who + " (a person merges it)"
		}
	}
	line := fmt.Sprintf("%s's `%s` (c%d): %s", who, cmd, c.ID, did)
	if dry {
		return "would carry out " + line, nil
	}
	switch {
	case why != "":
	case cmd == "hold":
		if err := it.Add(false, "needs/decision"); err != nil {
			return "", err
		}
	default:
		if err := it.Move(to, false, nil, []string{"needs/decision"}); err != nil {
			return "", err
		}
	}
	link := c.HTMLURL
	if link == "" {
		link = fmt.Sprintf("comment %d", c.ID)
	}
	body := fmt.Sprintf("%s — %s\n\n%s (%s). — %s", commandHead, it.Ref, line, link, Sign)
	if err := it.Comment(body, false); err != nil {
		return "", err
	}
	return line, nil
}

// IdeaCommands carries out approver commands on items parked in status/idea, which
// the loop doesn't otherwise look at: only ideas updated since the last call (on
// the first, the last day), so a quiet backlog of ideas costs one listing.
func (d *Dispatcher) IdeaCommands(ctx context.Context, since time.Time, dry bool) ([]string, error) {
	repos, err := d.Repos(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, repo := range repos {
		ideas, err := d.F.Issues(ctx, d.P.Owner, repo, forgeapi.IssueQuery{Labels: []string{"status/idea"}, Since: since})
		if err != nil {
			return nil, err
		}
		for _, iss := range ideas {
			if iss.PullRequest != nil || !iss.LabelNames()["status/idea"] {
				continue
			}
			it, err := d.Load(ctx, repo, iss.Number)
			if err != nil {
				return nil, err
			}
			did, err := it.command(dry)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", it.Ref, err)
			}
			if did != "" {
				out = append(out, it.Ref+": "+did)
			}
		}
	}
	return out, nil
}
