package dispatch

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/ekristen/guppi/pkg/forgeapi"
	"github.com/ekristen/guppi/pkg/policy"
)

// researchFindingsRe is the first line of the researcher's findings: bold
// "Research findings", with the persona's name in parentheses as it was once
// written, or without.
var researchFindingsRe = regexp.MustCompile(`^\*\*Research findings( \([^)]*\))?\*\*`)

// Plan applies (or with dry, describes) the next mechanical move. It returns 2 when
// Khan is needed (KhanEvent is set), else 0.
func (it *Item) Plan(dry bool) (int, error) {
	ref := it.Ref
	if it.Issue.PullRequest != nil {
		return 0, refuse("%s is a PR; give the issue it closes", ref)
	}
	if len(it.StatusAll) != 1 {
		return it.khan("status-labels", fmt.Sprintf("%s has %d status labels %v", ref, len(it.StatusAll), it.StatusAll),
			fmt.Sprintf("%s on %s has status labels %v.", ref, it.d.where(), it.StatusAll))
	}
	st := it.Status
	if dry { // the watch carries a command out in step, before Plan; status shows it
		did, err := it.command(true)
		if err != nil {
			return 0, err
		}
		if did != "" {
			it.sayf("  %s", did)
		}
	}
	claimed := ""
	if it.Has(Claim) {
		claimed = " (claimed)"
	}
	it.sayf("%s: %s%s, issue %s", ref, st, claimed, it.Issue.State)

	// An external PR closed unmerged ends its tracking issue in any status: after a
	// HUMAN REVIEW stop it waits in status/backlog, where the stage checks don't look.
	ext := it.Tracks()
	if ext != nil && st != "status/done" && st != "status/declined" {
		pr, err := it.PR(ext.PR)
		if err != nil {
			return 0, err
		}
		if pr.State == "closed" && !pr.Merged {
			return 0, it.decline(ext.PR, dry, []string{"needs/decision"})
		}
		// Stopped for the operator (a HUMAN REVIEW, or a CLEAR nobody asked to run):
		// a new head is new content, and gets a safety read of its own.
		if st == "status/backlog" && it.Has("needs/decision") && pr.State == "open" {
			judged, err := it.lastJudgedHead(pr.Number)
			if err != nil {
				return 0, err
			}
			if judged != "" && !strings.HasPrefix(pr.Head.SHA, judged) {
				it.sayf("  the contributor pushed %s after %s; back to review", short12(pr.Head.SHA), short12(judged))
				if err := it.Move("status/review", dry, nil, []string{"needs/decision"}); err != nil {
					return 0, err
				}
				return 0, it.Comment(fmt.Sprintf("PR %s/%s#%d has a new head, `%s`, since the verdict on `%s`: "+
					"back to review, with a safety read of the new head first. — %s", it.d.P.Owner, it.Repo, ext.PR,
					short12(pr.Head.SHA), short12(judged), Sign), dry)
			}
		}
	}

	// Reproduction verdicts and research findings live on the issue itself.
	if st == "status/repro" {
		return it.planRepro(dry)
	}
	if st == "status/research" {
		return it.planResearch(dry)
	}

	switch st {
	case "status/implement", "status/review", "status/qa", "status/merge":
	default:
		it.sayf("  nothing mechanical in %s", st)
		return 0, nil
	}

	prs, err := it.PRs()
	if err != nil {
		return 0, err
	}
	var open, merged []forgeapi.PullRequest
	for _, p := range prs {
		if p.State == "open" {
			open = append(open, p)
		}
		if p.Merged {
			merged = append(merged, p)
		}
	}
	// The operator's changes-requested review comes before any verdict or merge: their call.
	out, err := it.sendBackOnChanges(open, dry)
	if err != nil {
		return 0, err
	}
	if out != "" {
		it.sayf("  %s", out)
		return 0, nil
	}
	if ext != nil && len(open) == 0 {
		// The external PR was merged (by the operator: the gate never merges one) or closed.
		// A tracking issue has no Closes link, so nothing else closes it.
		if len(merged) == 0 {
			return 0, it.decline(ext.PR, dry, nil)
		}
		if it.Issue.State == "open" && !dry {
			if err := it.Close(); err != nil {
				return 0, err
			}
		}
		it.sayf("  external PR #%d merged; closing the tracking issue", ext.PR)
		if st != "status/merge" {
			if err := it.Move("status/done", dry, nil, nil); err != nil {
				return 0, err
			}
			return 0, it.d.recordUsageQuiet(it, dry)
		}
		if !dry {
			if err := it.Refresh(); err != nil {
				return 0, err
			}
		}
	}
	if st == "status/merge" {
		return it.planMerge(dry, ext, open, merged)
	}
	if len(open) == 0 {
		if st == "status/implement" {
			it.sayf("  no open PR yet")
			return 0, nil
		}
		it.sayf("  no open PR links it")
		return it.khan("no-pr", "no open PR", fmt.Sprintf("%s on %s is in %s with no open PR.", ref, it.d.where(), st))
	}
	if len(open) > 1 {
		return it.khan("paired", fmt.Sprintf("%d open PRs link it (paired work)", len(open)),
			fmt.Sprintf("%s on %s has several open PRs.", ref, it.d.where()))
	}
	pr := open[0]
	if ext != nil {
		req, err := it.d.extRequest(it, it.Repo, &pr)
		if err != nil {
			return 0, err
		}
		if !req.Tracked() {
			it.sayf("  PR #%d is no longer tracked: no %s from an approver, and community.mode auto doesn't take it",
				pr.Number, ExtLabel)
			it.OperatorWhy = "PR #" + strconv.Itoa(pr.Number) + " has no " + ExtLabel +
				" from an approver, and policy doesn't track it; nothing more runs"
			return 0, nil
		}
		if st == "status/implement" {
			// The contributor's turn: a new head since the last verdict goes back to review.
			judged, err := it.lastJudgedHead(pr.Number)
			if err != nil {
				return 0, err
			}
			if judged != "" && !strings.HasPrefix(pr.Head.SHA, judged) {
				it.sayf("  the contributor pushed %s after %s", short12(pr.Head.SHA), short12(judged))
				return 0, it.Move("status/review", dry, nil, nil)
			}
			it.sayf("  waiting on the contributor's push")
			return 0, nil
		}
	} else if pr.User.Login != it.d.Who.Dev {
		return it.khan("foreign-pr", fmt.Sprintf("PR #%d is by %s, not %s", pr.Number, pr.User.Login, it.d.Who.Dev),
			fmt.Sprintf("%s on %s: PR #%d is not the developer's.", ref, it.d.where(), pr.Number))
	}
	return it.planStage(dry, pr)
}

func short12(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

// decline ends an external PR's tracking issue whose PR was closed unmerged.
func (it *Item) decline(pr int, dry bool, extraRemove []string) error {
	if err := it.Move("status/declined", dry, nil, extraRemove); err != nil {
		return err
	}
	if err := it.Comment(fmt.Sprintf("PR %s/%s#%d was closed without a merge. — %s", it.d.P.Owner, it.Repo, pr, Sign), dry); err != nil {
		return err
	}
	if !dry {
		return it.Close()
	}
	return nil
}

// planResearch hands Bill's findings to Khan. Moving the item back to
// status/requested is Khan's (plan-issue step 4), so the dispatcher only ends Bill's
// turn: it drops the claim and archives his box, then launches Khan once.
func (it *Item) planResearch(dry bool) (int, error) {
	setAt, _, err := it.StatusSetAt()
	if err != nil {
		return 0, err
	}
	cs, err := it.Comments(it.N)
	if err != nil {
		return 0, err
	}
	for i := len(cs) - 1; i >= 0; i-- {
		c := cs[i]
		if c.User.Login != it.d.Who.Research || setAt.IsZero() || c.CreatedAt.Before(setAt) {
			continue
		}
		if !researchFindingsRe.MatchString(forgeapi.FirstLine(c.Body)) {
			continue
		}
		if it.Has(Claim) {
			box, err := it.ClaimedBox()
			if err != nil {
				return 0, err
			}
			if err := it.Remove(Claim, dry); err != nil {
				return 0, err
			}
			if err := it.ArchiveBox(box, dry); err != nil {
				return 0, err
			}
		}
		return it.khan("research", "the researcher posted research findings",
			fmt.Sprintf("%s on %s: the researcher posted **Research findings** (%s); the item is in status/research.",
				it.Ref, it.d.where(), c.HTMLURL))
	}
	// Bill answers Khan's one question (plan-issue step 3), and nothing else: without
	// it, the item waits on the operator instead of starting a box with nothing to answer.
	asked := false
	for _, c := range cs {
		if c.User.Login == it.d.Who.PM && strings.HasPrefix(forgeapi.FirstLine(c.Body), "**Research question**") {
			asked = true
		}
	}
	if !asked {
		it.sayf("  no **Research question** from %s on it", it.d.Who.PMName())
		it.OperatorWhy = fmt.Sprintf("in status/research with no **Research question** from %s: %s has nothing to answer",
			it.d.Who.PMName(), it.d.Who.Name(it.d.Who.Research))
		return 0, nil
	}
	it.sayf("  waiting on %s's research findings", it.d.Who.Name(it.d.Who.Research))
	return 0, nil
}

func (it *Item) planRepro(dry bool) (int, error) {
	setAt, _, err := it.StatusSetAt()
	if err != nil {
		return 0, err
	}
	cs, err := it.Comments(it.N)
	if err != nil {
		return 0, err
	}
	for i := len(cs) - 1; i >= 0; i-- {
		c := cs[i]
		if c.User.Login != it.d.Who.Repro || setAt.IsZero() || c.CreatedAt.Before(setAt) {
			continue
		}
		switch fl := forgeapi.FirstLine(c.Body); fl {
		case "**Reproduction: CONFIRMED**":
			if err := it.Move("status/backlog", dry, nil, []string{"needs/repro"}); err != nil {
				return 0, err
			}
			return it.khan("confirmed", "CONFIRMED reproduction: authorize-issue may apply",
				fmt.Sprintf("%s on %s: %s's **Reproduction: CONFIRMED** was transcribed; the item is "+
					"in status/backlog.", it.Ref, it.d.where(), it.d.Who.Name(it.d.Who.Repro)))
		case "**Reproduction: NOT REPRODUCED**":
			// Keep needs/repro, adding it if triage missed it: it is what marks the
			// item unconfirmed, and authorize-issue never sends it back.
			if err := it.Move("status/backlog", dry, []string{"needs/repro"}, nil); err != nil {
				return 0, err
			}
			it.sayf("  NOT REPRODUCED: waits in status/backlog for the operator")
			return 0, nil
		case "**Reproduction: OUT OF REACH**":
			// The box couldn't exercise what decides it. The operator decides, always.
			if err := it.Move("status/backlog", dry, []string{"needs/repro", "needs/decision"}, nil); err != nil {
				return 0, err
			}
			it.sayf("  OUT OF REACH: waits in status/backlog for the operator (needs/decision)")
			return 0, nil
		default:
			return it.khan("repro-odd", fmt.Sprintf("%s posted %q on the issue, not a reproduction verdict", it.d.Who.NameStart(it.d.Who.Repro), fl),
				fmt.Sprintf("%s on %s: %s posted an unrecognized comment.", it.Ref, it.d.where(), it.d.Who.Name(it.d.Who.Repro)))
		}
	}
	it.sayf("  waiting on %s's reproduction", it.d.Who.Name(it.d.Who.Repro))
	return 0, nil
}

func (it *Item) planMerge(dry bool, ext *Tracked, open, merged []forgeapi.PullRequest) (int, error) {
	if (it.Issue.State == "closed" || (ext != nil && dry)) && len(merged) > 0 && len(open) == 0 {
		// Found bugs are filed before the item is done: it stays closed in
		// status/merge, which keeps it in the loop, until Khan has had them.
		pend, err := it.foundPending()
		if err != nil {
			return 0, err
		}
		if len(pend) > 0 {
			box, err := it.ClaimedBox()
			if err != nil {
				return 0, err
			}
			if err := it.Remove(Claim, dry); err != nil {
				return 0, err
			}
			if err := it.ArchiveBox(box, dry); err != nil {
				return 0, err
			}
			return it.fileFound(pend, "was merged and closed")
		}
		if err := it.Move("status/done", dry, nil, nil); err != nil {
			return 0, err
		}
		return 0, it.d.recordUsageQuiet(it, dry)
	}
	// The operator's approval of the head is their merge, whoever was to merge it.
	out, err := it.mergeOnApproval(open, dry)
	if err != nil {
		return 0, err
	}
	if out != "" {
		it.sayf("  %s", out)
		if strings.HasPrefix(out, "merged") && !dry {
			if err := it.Refresh(); err != nil {
				return 0, err
			}
			return it.Plan(dry) // close out now: done, or found bugs first
		}
		if strings.HasPrefix(out, "would") {
			return 0, nil
		}
	}
	setAt, _, err := it.StatusSetAt()
	if err != nil {
		return 0, err
	}
	cs, err := it.Comments(it.N)
	if err != nil {
		return 0, err
	}
	since := func(c forgeapi.Comment, prefix string) bool {
		return c.User.Login == it.d.Who.Merge && !setAt.IsZero() && !c.CreatedAt.Before(setAt) &&
			strings.HasPrefix(forgeapi.FirstLine(c.Body), prefix)
	}
	refused, mergedNote := false, false
	for _, c := range cs {
		refused = refused || since(c, "**Not auto-merged**")
		mergedNote = mergedNote || since(c, "**Auto-merged")
	}
	if refused {
		return it.planRefused(dry, open)
	}
	if mergedNote {
		it.sayf("  merged; waiting for the forge to close the issue")
		return 0, nil
	}
	if !it.Has("auto/authorized") {
		// The operator authorized it, so the merge gate never runs: they merge it.
		if err := it.requestHuman(open, dry); err != nil {
			return 0, err
		}
		if ext != nil {
			it.OperatorWhy = "an external PR: the operator merges it or not"
		} else {
			it.OperatorWhy = "authorized by the operator, who merges it"
		}
		return 0, nil
	}
	it.sayf("  waiting on the operator or the merge gate")
	return 0, nil
}

// planRefused handles the merge gate's refusal, posted since the item reached
// status/merge: a conflict or a head behind its base goes to Khan for a fix, the
// rest to the operator.
func (it *Item) planRefused(dry bool, open []forgeapi.PullRequest) (int, error) {
	if err := it.Remove(Claim, dry); err != nil {
		return 0, err
	}
	if len(open) > 0 {
		pr, err := it.PR(open[0].Number)
		if err != nil {
			return 0, err
		}
		if pr.Mergeable != nil && !*pr.Mergeable {
			return it.khan("conflict", fmt.Sprintf("the merge gate refused: PR #%d conflicts with its base", pr.Number),
				fmt.Sprintf("pull_request on %s, %s/%s PR #%d for %s conflicts with its base (mergeable: false) "+
					"at head %s; the merge gate posted **Not auto-merged**.", it.d.where(), it.d.P.Owner, it.Repo, pr.Number,
					it.Ref, short12(pr.Head.SHA)))
		}
		if pr.Mergeable != nil && *pr.Mergeable {
			behind, err := it.behindBase(pr.Head.SHA, pr.Base.Ref)
			if err != nil {
				return 0, err
			}
			if behind > 0 {
				return it.khan("behind", fmt.Sprintf("the merge gate refused: PR #%d is behind its base", pr.Number),
					fmt.Sprintf("pull_request on %s, %s/%s PR #%d for %s is behind %s by %d commit(s) at head "+
						"%s; the merge gate posted **Not auto-merged**.", it.d.where(), it.d.P.Owner, it.Repo, pr.Number,
						it.Ref, pr.Base.Ref, behind, short12(pr.Head.SHA)))
			}
		}
	}
	it.sayf("  the merge gate refused; the operator merges it or sends it back")
	if err := it.requestHuman(open, dry); err != nil {
		return 0, err
	}
	// Without this the loop launched the merge gate again: the claim is off and
	// auto/authorized is still on.
	it.OperatorWhy = "the merge gate refused; the operator merges it or sends it back"
	return 0, nil
}

// planStage transcribes the newest stage artifact on the item's one PR since its
// status was set.
func (it *Item) planStage(dry bool, pr forgeapi.PullRequest) (int, error) {
	ref, st := it.Ref, it.Status
	setAt, setBy, err := it.StatusSetAt()
	if err != nil {
		return 0, err
	}
	cs, err := it.Comments(pr.Number)
	if err != nil {
		return 0, err
	}
	arts := Artifacts(it.d.Who, cs, ref)
	var fresh []Artifact
	for _, a := range arts {
		if !setAt.IsZero() && !a.C.CreatedAt.Before(setAt) {
			fresh = append(fresh, a)
		}
	}
	kinds := "none"
	if len(fresh) > 0 {
		var ks []string
		for _, a := range fresh {
			ks = append(ks, "'"+a.Kind+"'")
		}
		kinds = "[" + strings.Join(ks, ", ") + "]"
	}
	setAtS := "None"
	if !setAt.IsZero() {
		setAtS = setAt.Format("2006-01-02T15:04:05-07:00")
	}
	it.sayf("  PR #%d; %s set by %s at %s; artifacts since: %s", pr.Number, st, setBy, setAtS, kinds)
	if len(fresh) == 0 {
		it.sayf("  waiting on the stage")
		return 0, nil
	}
	a := fresh[len(fresh)-1]
	if a.Kind == "nv-malformed" {
		return it.khan("near-miss", "NOT VERIFIED without a Stopped by: line (near miss)",
			fmt.Sprintf("%s on %s: %s's NOT VERIFIED on PR #%d has no Stopped by line.", ref, it.d.where(), it.d.Who.Name(it.d.Who.QA), pr.Number))
	}
	row := Table[a.Kind]
	want, to := row[0], row[1]
	if st != want {
		return it.khan("out-of-order", fmt.Sprintf("%s posted while the issue is in %s, not %s", a.Kind, st, want),
			fmt.Sprintf("%s on %s: a %s verdict arrived while the issue is in %s.", ref, it.d.where(), a.Kind, st))
	}
	if SendBackKinds[a.Kind] {
		prior := 0
		for _, x := range arts {
			if SendBackKinds[x.Kind] && x.C.ID != a.C.ID {
				prior++
			}
		}
		mine, err := it.Comments(it.N)
		if err != nil {
			return 0, err
		}
		for _, x := range mine {
			if x.User.Login == it.d.Who.PM && strings.HasPrefix(forgeapi.FirstLine(x.Body), "**Fix needed**") {
				prior++
			}
		}
		pol, err := policy.Load()
		if err != nil {
			return 0, err
		}
		if limit := pol.MaxRounds(); prior >= limit {
			if err := it.Move("status/backlog", dry, []string{"needs/decision"}, nil); err != nil {
				return 0, err
			}
			return 0, it.Comment(fmt.Sprintf("Send-back cap reached: %d of %d. Further rounds are not authorized. "+
				"Escalating to %s. — %s", prior, limit, it.d.operator(), Sign), dry)
		}
	}
	if a.Kind == "clear" && it.Tracks() != nil {
		req, err := it.d.extRequest(it, it.Repo, &pr)
		if err != nil {
			return 0, err
		}
		if !req.Runnable() {
			// Policy tracks it, but nobody asked for an outside PR to run: the operator
			// decides whether QA runs it, or whether it merges or closes as it is.
			if err := it.Move("status/backlog", dry, []string{"needs/decision"}, nil); err != nil {
				return 0, err
			}
			it.sayf("  CLEAR on an outside PR nobody asked to run: waits on the operator")
			it.OperatorWhy = "an outside PR's review is CLEAR; QA runs it only on " + ExtLabel
			return 0, it.Comment(fmt.Sprintf("%s's review of PR %s/%s#%d is CLEAR. Nothing of an outside PR runs "+
				"without an approver: to have %s run it, add `%s` to the PR and move this issue to status/qa. "+
				"Otherwise %s merges or closes it. — %s", it.d.Who.NameStart(it.d.Who.Review), it.d.P.Owner, it.Repo,
				pr.Number, it.d.Who.Name(it.d.Who.QA), ExtLabel, it.d.operator(), Sign), dry)
		}
	}
	if a.Kind == "human" {
		if err := it.Move(to, dry, []string{"needs/decision"}, nil); err != nil {
			return 0, err
		}
		it.sayf("  %s stopped for a person: waits on the operator, who has a review request", it.d.Who.NameStart(it.d.Who.Review))
		return 0, it.requestHuman([]forgeapi.PullRequest{pr}, dry)
	}
	if err := it.Move(to, dry, nil, nil); err != nil {
		return 0, err
	}
	// Found bugs wait for the end of the run (fileFound), unless one blocks this item.
	if blocksItem(a.C) {
		return it.khan("found-blocking", "the artifact has a found bug that blocks this item",
			fmt.Sprintf("issue_comment.created on %s, %s/%s PR #%d by %s: a %s for %s, with a \"Found, not "+
				"caused by this change\" entry marked `Blocks this item: yes`. The status move is already done; file "+
				"what it found.", it.d.where(), it.d.P.Owner, it.Repo, pr.Number, a.C.User.Login,
				forgeapi.FirstLine(a.C.Body), ref))
	}
	return 0, nil
}
