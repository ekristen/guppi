package dispatch

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/forgeapi"
	"github.com/ekristen/guppi/pkg/policy"
)

const labPolicy = "mode: on\npaused: false\nhuman_reviewer: alice\nsend_backs:\n  max_rounds: 3\n"

// setupCommunity is the lab with #5 tracking an outside PR #6 by a stranger,
// opened at t0, under the policy's community block COMMUNITY.
func setupCommunity(t *testing.T, f *fakeForge, community string) *Dispatcher {
	t.Helper()
	f.ext = &forgeapi.PullRequest{Number: 6, State: "open", User: forgeapi.User{Login: "stranger"},
		Head: forgeapi.Ref{SHA: "abcdef1234567890"}, Base: forgeapi.Ref{Ref: "main"}, CreatedAt: at(t0)}
	d := setupLab(t, f)
	require.NoError(t, os.WriteFile(filepath.Join(config.Root(), "portfolios", "lab.yaml"),
		policy.Wrap(labPolicy+community), 0o600))
	return d
}

// labelRequested labels PR #6 review/requested, by alice, an approver.
func labelRequested(f *fakeForge) {
	f.ext.Labels = []forgeapi.Label{{Name: ExtLabel}}
	f.prTimeline = []forgeapi.TimelineEvent{{Type: "label", Body: "1", Label: &forgeapi.Label{Name: ExtLabel},
		User: forgeapi.User{Login: "alice"}, CreatedAt: at(t0)}}
}

func clearAt(f *fakeForge, sha string) {
	f.prCs = []forgeapi.Comment{{ID: 1, User: forgeapi.User{Login: Review}, Body: "**Review: CLEAR**\nReviewed `" + sha + "`",
		CreatedAt: at("2026-12-11T10:05:00-07:00")}}
}

const autoSince = "community:\n  mode: auto\n  since: 2026-12-01\n"

func TestCommunityClearWaitsWithoutARequest(t *testing.T) {
	f := newFake()
	f.setStatus("status/review", t0)
	d := setupCommunity(t, f, autoSince)
	clearAt(f, "abcdef1")
	it, err := d.Load(context.Background(), "aws-nuke", 5)
	require.NoError(t, err)
	_, err = it.Plan(false)
	require.NoError(t, err)
	assert.Contains(t, f.writes, "+status/backlog")
	assert.Contains(t, f.writes, "+needs/decision")
	assert.NotContains(t, f.writes, "+status/qa", "nothing of an outside PR runs unasked")
	assert.Contains(t, f.writes, "comment:Garfield's review of PR lab/aws-nuke#6 is CLEAR. Nothing of an outside PR "+
		"runs without an approver: to have Mulder run it, add `review/requested` to the PR and move this issue to "+
		"status/qa. Otherwise @alice merges or closes it. — "+Sign)
}

func TestCommunityClearRunsOnARequest(t *testing.T) {
	f := newFake()
	f.setStatus("status/review", t0)
	d := setupCommunity(t, f, autoSince)
	labelRequested(f)
	clearAt(f, "abcdef1")
	it, err := d.Load(context.Background(), "aws-nuke", 5)
	require.NoError(t, err)
	_, err = it.Plan(false)
	require.NoError(t, err)
	assert.Equal(t, []string{"+status/qa", "-status/review"}, f.writes)
}

func TestCommunityRequestedOnlyStopsWithoutTheLabel(t *testing.T) {
	f := newFake()
	f.setStatus("status/review", t0)
	d := setupCommunity(t, f, "")
	clearAt(f, "abcdef1")
	it, err := d.Load(context.Background(), "aws-nuke", 5)
	require.NoError(t, err)
	_, err = it.Plan(false)
	require.NoError(t, err)
	assert.Empty(t, f.writes)
	assert.Contains(t, it.OperatorWhy, "has no review/requested from an approver")
}

func TestCommunityAutoLeavesOlderPRs(t *testing.T) {
	f := newFake()
	f.setStatus("status/review", t0)
	d := setupCommunity(t, f, "community:\n  mode: auto\n  since: 2026-12-12\n")
	it, err := d.Load(context.Background(), "aws-nuke", 5)
	require.NoError(t, err)
	pr := f.pr()
	req, err := d.extRequest(it, "aws-nuke", &pr)
	require.NoError(t, err)
	assert.False(t, req.Tracked(), "opened before since")
}

func TestCommunityTeamPRsAreNotOutside(t *testing.T) {
	f := newFake()
	f.setStatus("status/review", t0)
	d := setupCommunity(t, f, autoSince)
	it, err := d.Load(context.Background(), "aws-nuke", 5)
	require.NoError(t, err)
	for _, who := range []string{"alice", Dev} { // an approver (trusted_code unset), a roster account
		p := f.pr()
		p.User.Login = who
		req, err := d.extRequest(it, "aws-nuke", &p)
		require.NoError(t, err)
		assert.False(t, req.Tracked(), who)
	}
	pr := f.pr()
	req, err := d.extRequest(it, "aws-nuke", &pr)
	require.NoError(t, err)
	assert.True(t, req.Tracked() && !req.Runnable(), "a stranger's is tracked, and doesn't run")
}

func TestCommunityIgnoreLeavesABotAlone(t *testing.T) {
	f := newFake()
	f.setStatus("status/review", t0)
	d := setupCommunity(t, f, autoSince+"  ignore: [Stranger]\n")
	it, err := d.Load(context.Background(), "aws-nuke", 5)
	require.NoError(t, err)
	pr := f.pr()
	req, err := d.extRequest(it, "aws-nuke", &pr)
	require.NoError(t, err)
	assert.False(t, req.Tracked(), "auto leaves an ignored login's PR alone, whatever its case")

	labelRequested(f)
	pr = f.pr()
	req, err = d.extRequest(it, "aws-nuke", &pr)
	require.NoError(t, err)
	assert.True(t, req.Runnable(), "an approver's label still counts")
}

func TestCommunityNewHeadAfterAStopIsReadAgain(t *testing.T) {
	f := newFake()
	f.setStatus("status/backlog", t0)
	f.addLabel("needs/decision")
	d := setupCommunity(t, f, autoSince)
	f.prCs = []forgeapi.Comment{{ID: 1, User: forgeapi.User{Login: Review},
		Body: "**Review: HUMAN REVIEW**\n\nReviewed `1111111` for lab/aws-nuke#6.", CreatedAt: at("2026-12-11T10:05:00-07:00")}}
	it, err := d.Load(context.Background(), "aws-nuke", 5)
	require.NoError(t, err)
	_, err = it.Plan(false)
	require.NoError(t, err)
	assert.Contains(t, f.writes, "+status/review")
	assert.Contains(t, f.writes, "-needs/decision")
	assert.Contains(t, f.writes, "comment:PR lab/aws-nuke#6 has a new head, `abcdef123456`, since the verdict on "+
		"`1111111`: back to review, with a safety read of the new head first. — "+Sign)

	// The same head: it waits.
	f2 := newFake()
	f2.setStatus("status/backlog", t0)
	f2.addLabel("needs/decision")
	d2 := setupCommunity(t, f2, autoSince)
	f2.prCs = []forgeapi.Comment{{ID: 1, User: forgeapi.User{Login: Review},
		Body: "**Review: HUMAN REVIEW**\n\nReviewed `abcdef1` for lab/aws-nuke#6.", CreatedAt: at("2026-12-11T10:05:00-07:00")}}
	it, err = d2.Load(context.Background(), "aws-nuke", 5)
	require.NoError(t, err)
	_, err = it.Plan(false)
	require.NoError(t, err)
	assert.Empty(t, f2.writes)
}

func TestCommunityLaunchReadsTheHeadFirst(t *testing.T) {
	f := newFake()
	f.setStatus("status/review", t0)
	d := setupCommunity(t, f, autoSince)
	it, err := d.Load(context.Background(), "aws-nuke", 5)
	require.NoError(t, err)
	_, err = it.Launch(true)
	require.NoError(t, err)
	out := strings.Join(it.Lines, "\n")
	assert.Contains(t, out, "which policy lab (community.mode auto) tracks: an untrusted external PR, and "+
		"nobody has asked for it to run.")
	assert.Contains(t, out, "Use the community-review skill on lab/aws-nuke#6: a safety read of head "+
		"`abcdef123456` first")
}

func TestCommunityQAIsRefusedWithoutARequest(t *testing.T) {
	f := newFake()
	f.setStatus("status/qa", t0)
	d := setupCommunity(t, f, autoSince)
	it, err := d.Load(context.Background(), "aws-nuke", 5)
	require.NoError(t, err)
	_, err = it.Launch(true)
	assert.ErrorContains(t, err, "tracks an outside PR no approver labeled review/requested; only garfield reads it")
}

func TestCommunityResolve(t *testing.T) {
	for _, bad := range []*policy.Community{{Mode: "everything"}, {Mode: "auto"}, {Mode: "auto", Since: "soon"}} {
		_, _, err := bad.Resolve()
		assert.Error(t, err, bad.Mode+" "+bad.Since)
	}
	auto, since, err := (&policy.Community{Mode: "auto", Since: "2026-12-20"}).Resolve()
	require.NoError(t, err)
	assert.True(t, auto)
	assert.Equal(t, "2026-12-20T00:00:00Z", since.Format("2006-01-02T15:04:05Z07:00"))
	auto, _, err = (*policy.Community)(nil).Resolve()
	assert.NoError(t, err)
	assert.False(t, auto, "unset is requested")
}
