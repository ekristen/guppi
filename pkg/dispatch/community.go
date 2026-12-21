package dispatch

import (
	"fmt"
	"slices"

	"github.com/ekristen/guppi/pkg/forgeapi"
	"github.com/ekristen/guppi/pkg/policy"
)

// The community lane: a PR from outside the team is tracked by an issue, the
// reviewer gives each head a safety read (the community-review skill) before
// reviewing it, and nothing of it runs until an approver has added
// review/requested. With policy community.mode auto, every outside PR opened
// since community.since is tracked without the label, but those by a login in
// community.ignore.

// CommunitySkill is the reviewer's skill for an outside PR.
const CommunitySkill = "community-review"

// request is why an outside PR is in the pipeline: By is the approver who added
// review/requested ("" when none did), and Auto is whether policy community.mode
// auto tracks it without the label.
type request struct {
	By   string
	Auto bool
}

// Tracked is whether the PR is in the pipeline at all.
func (r request) Tracked() bool { return r.By != "" || r.Auto }

// Runnable is whether QA may run the PR: only on an approver's review/requested.
func (r request) Runnable() bool { return r.By != "" }

// Who says who put it in the pipeline, for posted text.
func (r request) Who(portfolio string) string {
	if r.By != "" {
		return r.By
	}
	return "policy " + portfolio + " (community.mode auto)"
}

// extRequest is why PR P on REPO is in the pipeline, if it is.
func (d *Dispatcher) extRequest(it *Item, repo string, p *forgeapi.PullRequest) (request, error) {
	if slices.ContainsFunc(p.Labels, func(l forgeapi.Label) bool { return l.Name == ExtLabel }) {
		by, err := d.extRequested(it, repo, p.Number) // who added it, from the timeline
		if err != nil || by != "" {
			return request{By: by}, err
		}
	}
	pol, err := policy.Load()
	if err != nil {
		return request{}, err
	}
	auto, since, err := pol.Community.Resolve()
	if err != nil || !auto || p.CreatedAt.Before(since) || pol.Community.Ignores(p.User.Login) {
		return request{}, err
	}
	outside, err := d.outside(pol, p.User.Login)
	return request{Auto: outside}, err
}

// outside is whether LOGIN's PRs are from outside the team: no roster account,
// and not in trusted_code (unset, the approvers).
func (d *Dispatcher) outside(pol *policy.Lab, login string) (bool, error) {
	if d.Who.Member(login) {
		return false, nil
	}
	trusted := pol.TrustedCode
	if len(trusted) == 0 {
		as, err := d.approvers()
		if err != nil {
			return false, err
		}
		trusted = as
	}
	return !slices.Contains(trusted, login), nil
}

// communityPrompt is the reviewer's launch for an outside PR at HEAD: the safety
// read comes first, of this head.
func communityPrompt(owner, repo string, pr int, head string) string {
	return fmt.Sprintf(" Use the %s skill on %s/%s#%d: a safety read of head `%s` first, and the review only if it "+
		"says safe. A read that isn't safe ends in your HUMAN REVIEW verdict.", CommunitySkill, owner, repo, pr, short12(head))
}
