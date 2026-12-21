package dispatch

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/forgeapi"
	"github.com/ekristen/guppi/pkg/policy"
)

func TestPlanResearchHandsFindingsToKhan(t *testing.T) {
	f := newFake()
	f.setStatus("status/research", t0)
	f.issueCs = []forgeapi.Comment{
		{ID: 1, User: forgeapi.User{Login: PM}, Body: "**Research question** — lab/aws-nuke#5",
			CreatedAt: at("2026-12-11T09:59:00-07:00")},
		{ID: 2, User: forgeapi.User{Login: Bill}, Body: "**Research findings (Bill)** — lab/aws-nuke#5\n\nAnswer.",
			CreatedAt: at("2026-12-11T11:00:00-07:00"), HTMLURL: "http://x/5#issuecomment-2"},
	}
	d := setupLab(t, f)
	it, err := d.Load(context.Background(), "aws-nuke", 5)
	require.NoError(t, err)
	// Clone checkouts: Khan's launch line needs no branch head from the fake forge.
	require.NoError(t, os.WriteFile(filepath.Join(config.Root(), "portfolios", "lab.yaml"),
		policy.Wrap("mode: on\nhuman_reviewer: alice\ncheckouts: clone\n"), 0o600))
	rc, err := it.Plan(false)
	require.NoError(t, err)
	assert.Equal(t, 2, rc, "Khan's turn")
	assert.Equal(t, "research", it.KhanKey)
	assert.Contains(t, it.KhanEvent, "http://x/5#issuecomment-2")
	assert.Empty(t, f.writes, "the move to status/requested is Khan's")
}

func TestPlanResearchWaitsOnBill(t *testing.T) {
	for name, c := range map[string]forgeapi.Comment{
		"before the status": {User: forgeapi.User{Login: Bill}, Body: "**Research findings (Bill)** — lab/aws-nuke#5",
			CreatedAt: at("2026-12-11T09:00:00-07:00")},
		"not Bill": {User: forgeapi.User{Login: "someone"}, Body: "**Research findings (Bill)** — lab/aws-nuke#5",
			CreatedAt: at("2026-12-11T11:00:00-07:00")},
		"not findings": {User: forgeapi.User{Login: Bill}, Body: "Looking into it.",
			CreatedAt: at("2026-12-11T11:00:00-07:00")},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake()
			f.setStatus("status/research", t0)
			f.issueCs = []forgeapi.Comment{{User: forgeapi.User{Login: PM}, Body: "**Research question** — lab/aws-nuke#5",
				CreatedAt: at("2026-12-11T09:59:00-07:00")}, c}
			d := setupLab(t, f)
			it, err := d.Load(context.Background(), "aws-nuke", 5)
			require.NoError(t, err)
			rc, err := it.Plan(false)
			require.NoError(t, err)
			assert.Equal(t, 0, rc)
			assert.Empty(t, it.KhanKey)
			assert.Empty(t, it.OperatorWhy)
		})
	}
}

func TestPlanResearchWithoutQuestionWaitsOnOperator(t *testing.T) {
	f := newFake()
	f.setStatus("status/research", t0)
	f.issueCs = []forgeapi.Comment{{User: forgeapi.User{Login: PM}, Body: "**Plan** — lab/aws-nuke#5",
		CreatedAt: at("2026-12-11T09:59:00-07:00")}}
	d := setupLab(t, f)
	it, err := d.Load(context.Background(), "aws-nuke", 5)
	require.NoError(t, err)
	rc, err := it.Plan(false)
	require.NoError(t, err)
	assert.Equal(t, 0, rc)
	assert.Contains(t, it.OperatorWhy, "no **Research question**")
	assert.Empty(t, f.writes)
}

func TestResearchIsBillsStage(t *testing.T) {
	st, ok := NewRoster(labPortfolio()).Stage("status/research")
	require.True(t, ok)
	assert.Equal(t, Bill, st.Persona)
}

func TestOperatorAnsweredPlan(t *testing.T) {
	plan := forgeapi.Comment{ID: 1, User: forgeapi.User{Login: PM}, Body: "**Plan** — lab/aws-nuke#5\n\n...",
		CreatedAt: at("2026-12-11T10:10:00-07:00")}
	approve := forgeapi.Comment{ID: 2, User: forgeapi.User{Login: "alice"}, Body: "approve",
		CreatedAt: at("2026-12-11T10:20:00-07:00")}
	stranger := forgeapi.Comment{ID: 3, User: forgeapi.User{Login: "someone"}, Body: "approve",
		CreatedAt: at("2026-12-11T10:20:00-07:00")}
	early := forgeapi.Comment{ID: 4, User: forgeapi.User{Login: "alice"}, Body: "please plan this",
		CreatedAt: at("2026-12-11T10:05:00-07:00")}

	cases := []struct {
		name     string
		status   string
		comments []forgeapi.Comment
		want     string
	}{
		{"the operator approves a drafted plan", "status/drafted", []forgeapi.Comment{plan, approve}, "**Plan**"},
		{"a stranger's approve", "status/drafted", []forgeapi.Comment{plan, stranger}, ""},
		{"the operator's comment before the plan", "status/drafted", []forgeapi.Comment{early, plan}, ""},
		{"a plan outside status/drafted", "status/requested", []forgeapi.Comment{plan, approve}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake()
			f.setStatus(c.status, t0)
			f.issueCs = c.comments
			d := setupLab(t, f)
			it, err := d.Load(context.Background(), "aws-nuke", 5)
			require.NoError(t, err)
			ans, kind, err := it.operatorAnswered()
			require.NoError(t, err)
			assert.Equal(t, c.want, kind)
			assert.Equal(t, c.want != "", ans != nil)
		})
	}
}

func TestOperatorAnsweredDecisionStillWorks(t *testing.T) {
	f := newFake()
	f.setStatus("status/backlog", t0)
	f.issueCs = []forgeapi.Comment{
		{ID: 1, User: forgeapi.User{Login: PM}, Body: "**Decision needed** — which way?",
			CreatedAt: at("2026-12-11T10:10:00-07:00")},
		{ID: 2, User: forgeapi.User{Login: "alice"}, Body: "the first",
			CreatedAt: at("2026-12-11T10:20:00-07:00")},
	}
	d := setupLab(t, f)
	it, err := d.Load(context.Background(), "aws-nuke", 5)
	require.NoError(t, err)
	ans, kind, err := it.operatorAnswered()
	require.NoError(t, err)
	require.NotNil(t, ans)
	assert.Equal(t, "**Decision needed**", kind)
}

func TestEventModel(t *testing.T) {
	f := newFake()
	setupLab(t, f)
	dir := filepath.Join(config.SnapshotDir(), "personas", PM)
	require.NoError(t, os.MkdirAll(dir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "persona.yaml"), []byte(
		"name: khan\nmodel: claude-sonnet-5-5\nevent_models:\n  requested: claude-opus-5-5\n  plan-answer: claude-opus-5-5\n"), 0o600))
	for key, want := range map[string]string{"requested": "claude-opus-5-5", "plan-answer": "claude-opus-5-5",
		"answer": "", "triage": "", "found": ""} {
		got, err := EventModel(PM, key)
		require.NoError(t, err)
		assert.Equal(t, want, got, key)
	}
}
