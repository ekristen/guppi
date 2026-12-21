package dispatch

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/forgeapi"
	"github.com/ekristen/guppi/pkg/portfolio"
)

// team makes the lab's operator a team: alice and bob approve.
func team(d *Dispatcher) {
	d.P.Operator = portfolio.Operator{Handle: "@lab/maintainers", Approvers: []string{"alice", "bob"}}
}

func TestTeamAnswer(t *testing.T) {
	f := newFake()
	f.setStatus("status/drafted", t0)
	f.issueCs = []forgeapi.Comment{
		{ID: 1, User: forgeapi.User{Login: PM}, Body: "**Plan** — lab/aws-nuke#5", CreatedAt: at("2026-12-11T10:10:00-07:00")},
		{ID: 2, User: forgeapi.User{Login: "bob"}, Body: "approve", CreatedAt: at("2026-12-11T10:20:00-07:00")},
	}
	d := setupLab(t, f)
	team(d)
	it, err := d.Load(context.Background(), "aws-nuke", 5)
	require.NoError(t, err)
	ans, kind, err := it.operatorAnswered()
	require.NoError(t, err)
	require.NotNil(t, ans, "bob is an approver, though human_reviewer is alice")
	assert.Equal(t, "bob", ans.User.Login)
	assert.Equal(t, "**Plan**", kind)
}

func TestTeamApproval(t *testing.T) {
	head := "abcdef1234567890"
	rev := func(id int64, who, state, sha, when string) forgeapi.Review {
		return forgeapi.Review{ID: id, User: forgeapi.User{Login: who}, State: state, CommitID: sha, SubmittedAt: at(when)}
	}
	cases := []struct {
		name    string
		reviews []forgeapi.Review
		want    string // who the approval that merges is by; "" none
	}{
		{"one approver approves the head", []forgeapi.Review{rev(1, "bob", "APPROVED", head, "2026-12-11T11:00:00-07:00")}, "bob"},
		{"a later comment from another approver doesn't hide it", []forgeapi.Review{
			rev(1, "bob", "APPROVED", head, "2026-12-11T11:00:00-07:00"),
			rev(2, "alice", "COMMENT", head, "2026-12-11T11:05:00-07:00")}, "bob"},
		{"another approver's changes request holds it", []forgeapi.Review{
			rev(1, "bob", "APPROVED", head, "2026-12-11T11:00:00-07:00"),
			rev(2, "alice", "REQUEST_CHANGES", head, "2026-12-11T10:00:00-07:00")}, ""},
		{"an approver's own later approval replaces their changes request", []forgeapi.Review{
			rev(1, "alice", "REQUEST_CHANGES", head, "2026-12-11T10:00:00-07:00"),
			rev(2, "alice", "APPROVED", head, "2026-12-11T11:00:00-07:00")}, "alice"},
		{"an approval of an older head", []forgeapi.Review{rev(1, "bob", "APPROVED", "0000000", "2026-12-11T11:00:00-07:00")}, ""},
		{"a stranger's approval", []forgeapi.Review{rev(1, "mallory", "APPROVED", head, "2026-12-11T11:00:00-07:00")}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake()
			f.setStatus("status/merge", t0)
			f.reviews = c.reviews
			d := setupLab(t, f)
			team(d)
			it, err := d.Load(context.Background(), "aws-nuke", 5)
			require.NoError(t, err)
			_, r, err := it.approvedHead(6)
			require.NoError(t, err)
			if c.want == "" {
				assert.Nil(t, r)
				return
			}
			require.NotNil(t, r)
			assert.Equal(t, c.want, r.User.Login)
		})
	}
}

func TestRequestedBySetter(t *testing.T) {
	for who, waits := range map[string]bool{"bob": false, "mallory": true} {
		t.Run(who, func(t *testing.T) {
			f := newFake()
			f.addLabel("status/requested")
			f.timeline = append(f.timeline, forgeapi.TimelineEvent{Type: "label", Body: "1",
				Label: &forgeapi.Label{Name: "status/requested"}, User: forgeapi.User{Login: who}, CreatedAt: at(t0)})
			d := setupLab(t, f)
			team(d)
			kind, detail, _, err := d.Step(context.Background(), "aws-nuke", 5, false)
			require.NoError(t, err)
			if waits {
				assert.Equal(t, KindOperator, kind)
				assert.Contains(t, detail, "not an approver")
			} else {
				assert.NotEqual(t, KindOperator, kind, detail)
			}
		})
	}
}

func TestDecisions(t *testing.T) {
	f := newFake()
	f.setStatus("status/idea", t0)
	f.timeline = append(f.timeline,
		forgeapi.TimelineEvent{Type: "label", Body: "1", Label: &forgeapi.Label{Name: "status/requested"},
			User: forgeapi.User{Login: "bob"}, CreatedAt: at("2026-12-11T10:05:00-07:00")},
		forgeapi.TimelineEvent{Type: "label", Body: "1", Label: &forgeapi.Label{Name: "status/implement"},
			User: forgeapi.User{Login: Guppi}, CreatedAt: at("2026-12-11T11:00:00-07:00")},
		forgeapi.TimelineEvent{Type: "label", Body: "1", Label: &forgeapi.Label{Name: "status/review"},
			User: forgeapi.User{Login: Guppi}, CreatedAt: at("2026-12-11T12:00:00-07:00")})
	f.issueCs = []forgeapi.Comment{{User: forgeapi.User{Login: Guppi}, CreatedAt: at("2026-12-11T11:00:01-07:00"),
		Body: "**Command** — lab/aws-nuke#5\n\nalice's `build` (c3): status/backlog → status/implement. — G"}}
	d := setupLab(t, f)
	team(d)
	it, err := d.Load(context.Background(), "aws-nuke", 5)
	require.NoError(t, err)
	got, err := it.decisions()
	require.NoError(t, err)
	require.Len(t, got, 2, "guppi's mechanical move to review is no one's decision: %v", got)
	assert.Contains(t, got[0], "status/requested by bob")
	assert.Contains(t, got[1], "status/implement by alice (`build`)")
}
