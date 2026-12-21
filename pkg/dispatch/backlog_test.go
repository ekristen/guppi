package dispatch

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/boxlog"
	"github.com/ekristen/guppi/pkg/forgeapi"
	"github.com/ekristen/guppi/pkg/policy"
	"github.com/ekristen/guppi/pkg/portfolio"
)

// khanBoxAt records a Khan box on lab/aws-nuke#5 for EVENT at WHEN, as a launch does.
func khanBoxAt(t *testing.T, id, event, when string) {
	t.Helper()
	_, err := boxlog.NoteBox(id, stamp(at(when)), map[string]string{"persona": PM, "stage": "pm", "event": event,
		"item": "lab/aws-nuke#5"})
	require.NoError(t, err)
}

func label(names ...string) []forgeapi.Label {
	out := make([]forgeapi.Label, 0, len(names))
	for i, n := range names {
		out = append(out, forgeapi.Label{ID: int64(900 + i), Name: n})
	}
	return out
}

func TestLeftInBacklog(t *testing.T) {
	classes := &policy.Lab{}
	classes.Authorize.Classes = []string{"class/bug", "class/chore"}
	authorized := forgeapi.Comment{User: forgeapi.User{Login: PM}, Body: "**Authorized (policy lab)** — lab/aws-nuke#5",
		CreatedAt: at("2026-12-11T10:05:00-07:00")}
	child := func(n int, state string, labels ...string) forgeapi.Found {
		return forgeapi.Found{Repo: "aws-nuke", Issue: forgeapi.Issue{Number: n, State: state, Labels: label(labels...),
			Body: "Outcome: x\n\nPart of lab/aws-nuke#5\n"}}
	}
	cases := []struct {
		name     string
		labels   []string
		comments []forgeapi.Comment
		found    []forgeapi.Found
		kind     string
		why      string
	}{
		{"a feature waits on the operator", []string{"class/feature"}, nil, nil,
			KindOperator, "class/feature is never authorized by policy"},
		{"a class outside authorize.classes", []string{"class/docs"}, nil, nil,
			KindOperator, "class/docs is never authorized by policy"},
		{"no class", nil, nil, nil, KindOperator, "no class/ label"},
		{"a bug Khan left without a word", []string{"class/bug"}, nil, nil,
			KindOperator, "Khan left it unauthorized and posted no reason"},
		{"a bug Khan authorized", []string{"class/bug"}, []forgeapi.Comment{authorized}, nil,
			KindIdle, "Khan authorized it"},
		{"a parent with open children", []string{"class/feature"}, nil,
			[]forgeapi.Found{child(8, "open", "class/feature", "status/requested"), child(7, "closed", "status/done")},
			KindIdle, "tracks #7 closed, #8 requested"},
		{"a parent whose children are all closed", []string{"class/feature"}, nil,
			[]forgeapi.Found{child(7, "closed", "status/done")},
			KindOperator, "every child is closed: an approver closes it"},
		{"a mention of the parent that isn't a Part of line", []string{"class/feature"}, nil,
			[]forgeapi.Found{{Repo: "aws-nuke", Issue: forgeapi.Issue{Number: 9, State: "open",
				Body: "See lab/aws-nuke#5 for why."}}},
			KindOperator, "class/feature is never authorized by policy"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake()
			f.setStatus("status/backlog", t0)
			for _, l := range c.labels {
				f.addLabel(l)
			}
			f.issueCs = c.comments
			f.found = c.found
			d := setupLab(t, f)
			it, err := d.Load(context.Background(), "aws-nuke", 5)
			require.NoError(t, err)
			kind, why, err := it.leftInBacklog(classes)
			require.NoError(t, err)
			assert.Equal(t, c.kind, kind)
			assert.Contains(t, why, c.why)
		})
	}
}

// TestLeftInBacklogNamesThePM: the outcome names whoever holds the pm stage,
// not Khan.
func TestLeftInBacklogNamesThePM(t *testing.T) {
	classes := &policy.Lab{}
	classes.Authorize.Classes = []string{"class/bug"}
	for _, c := range []struct {
		name, persona, display, want string
	}{
		{"a character", "picard", "Picard", "Picard left it unauthorized"},
		{"a role persona", "pm", "", "The PM left it unauthorized"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFake()
			f.setStatus("status/backlog", t0)
			f.addLabel("class/bug")
			d := setupLab(t, f)
			p := labPortfolio()
			p.Stages["pm"] = portfolio.Stage{Persona: c.persona}
			p.Names = map[string]portfolio.PersonaName{c.persona: {Display: c.display}}
			d.Who = NewRoster(p)
			it, err := d.Load(context.Background(), "aws-nuke", 5)
			require.NoError(t, err)
			kind, why, err := it.leftInBacklog(classes)
			require.NoError(t, err)
			assert.Equal(t, KindOperator, kind)
			assert.Contains(t, why, c.want)
			assert.Contains(t, why, "@"+c.persona+" why")
			assert.NotContains(t, why, "Khan")
		})
	}
}

func TestOperatorComment(t *testing.T) {
	mention := forgeapi.Comment{ID: 10, User: forgeapi.User{Login: "alice"}, Body: "@khan why delete the tags first?",
		CreatedAt: at("2026-12-11T11:00:00-07:00"), HTMLURL: "http://x/5#issuecomment-10"}
	plain := forgeapi.Comment{ID: 11, User: forgeapi.User{Login: "alice"}, Body: "Why isn't this moving?",
		CreatedAt: at("2026-12-11T11:00:00-07:00")}
	command := forgeapi.Comment{ID: 14, User: forgeapi.User{Login: "alice"}, Body: "approved",
		CreatedAt: at("2026-12-11T11:00:00-07:00")}
	stranger := forgeapi.Comment{ID: 12, User: forgeapi.User{Login: "someone"}, Body: "@khan please",
		CreatedAt: at("2026-12-11T11:00:00-07:00")}
	lookalike := forgeapi.Comment{ID: 13, User: forgeapi.User{Login: "alice"}, Body: "cc @khanate",
		CreatedAt: at("2026-12-11T11:00:00-07:00")}

	cases := []struct {
		name     string
		box      string // Khan's newest box: event@time
		comments []forgeapi.Comment
		want     int64
	}{
		{"a mention after Khan's box", "backlog@2026-12-11T10:05:00-07:00", []forgeapi.Comment{mention}, 10},
		{"a mention with no Khan box yet", "", []forgeapi.Comment{mention}, 10},
		{"a mention before Khan's box", "backlog@2026-12-11T11:30:00-07:00", []forgeapi.Comment{mention}, 0},
		{"a plain comment on an item Khan left in backlog", "backlog@2026-12-11T10:05:00-07:00",
			[]forgeapi.Comment{plain}, 11},
		{"a plain comment after a Khan box for another event", "triage@2026-12-11T10:05:00-07:00",
			[]forgeapi.Comment{plain}, 0},
		{"a command is guppi's to carry out, not Khan's", "backlog@2026-12-11T10:05:00-07:00",
			[]forgeapi.Comment{command}, 0},
		{"a stranger's mention", "backlog@2026-12-11T10:05:00-07:00", []forgeapi.Comment{stranger}, 0},
		{"a longer login that starts with khan", "triage@2026-12-11T10:05:00-07:00",
			[]forgeapi.Comment{lookalike}, 0},
		{"answered already: an answer box after the mention", "answer@2026-12-11T11:01:00-07:00",
			[]forgeapi.Comment{mention}, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake()
			f.setStatus("status/backlog", t0)
			f.addLabel("class/bug")
			f.issueCs = c.comments
			d := setupLab(t, f)
			if c.box != "" {
				ev, when, _ := strings.Cut(c.box, "@")
				khanBoxAt(t, "sbx_khan1", ev, when)
			}
			it, err := d.Load(context.Background(), "aws-nuke", 5)
			require.NoError(t, err)
			ans, kind, err := it.operatorAnswered()
			require.NoError(t, err)
			if c.want == 0 {
				assert.Nil(t, ans)
				return
			}
			require.NotNil(t, ans)
			assert.Equal(t, c.want, ans.ID)
			assert.Equal(t, CommentKind, kind)
		})
	}
}

func TestOperatorAnsweredPrefersTheDecision(t *testing.T) {
	f := newFake()
	f.setStatus("status/backlog", t0)
	f.issueCs = []forgeapi.Comment{
		{ID: 1, User: forgeapi.User{Login: PM}, Body: "**Decision needed** — which way?",
			CreatedAt: at("2026-12-11T10:10:00-07:00")},
		{ID: 2, User: forgeapi.User{Login: "alice"}, Body: "@khan the first",
			CreatedAt: at("2026-12-11T10:20:00-07:00")},
	}
	d := setupLab(t, f)
	khanBoxAt(t, "sbx_khan1", "backlog", "2026-12-11T10:05:00-07:00")
	it, err := d.Load(context.Background(), "aws-nuke", 5)
	require.NoError(t, err)
	ans, kind, err := it.operatorAnswered()
	require.NoError(t, err)
	require.NotNil(t, ans)
	assert.Equal(t, "**Decision needed**", kind)
}

func TestInFlightFacts(t *testing.T) {
	f := newFake()
	f.setStatus("status/backlog", t0)
	f.found = []forgeapi.Found{
		{Repo: "aws-nuke", Issue: forgeapi.Issue{Number: 7, Labels: label("status/implement")}},
		{Repo: "ops", Issue: forgeapi.Issue{Number: 3, Labels: label("status/review")}},
		{Repo: "aws-nuke", Issue: forgeapi.Issue{Number: 8, Labels: label("status/qa")}},
		{Repo: "aws-nuke", Issue: forgeapi.Issue{Number: 9, Labels: label("status/backlog")}},
	}
	d := setupLab(t, f)
	it, err := d.Load(context.Background(), "aws-nuke", 5)
	require.NoError(t, err)
	facts, err := it.InFlightFacts(3)
	require.NoError(t, err)
	assert.Contains(t, facts, "now: 3, max_in_flight 3")
	facts, err = it.InFlightFacts(0)
	require.NoError(t, err)
	assert.Empty(t, facts, "no limit, nothing to tell")
}

// The plan's approval files children and leaves the parent in status/backlog with
// Khan's **Plan** on it: an "approved" there once built the parent itself.
func TestCommandWontBuildAParent(t *testing.T) {
	for _, cmd := range []string{"approved", "build"} {
		t.Run(cmd, func(t *testing.T) {
			f := newFake()
			f.setStatus("status/backlog", t0)
			f.issueCs = []forgeapi.Comment{
				{ID: 9, User: forgeapi.User{Login: PM}, Body: "**Plan** — lab/aws-nuke#5", CreatedAt: at("2026-12-11T09:00:00-07:00")},
				{ID: 1, User: forgeapi.User{Login: "alice"}, Body: cmd, CreatedAt: at("2026-12-11T10:30:00-07:00")},
			}
			f.found = []forgeapi.Found{{Repo: "aws-nuke", Issue: forgeapi.Issue{Number: 7, State: "open",
				Body: "Outcome: x\n\nPart of lab/aws-nuke#5\n"}}}
			d := setupLab(t, f)
			it, err := d.Load(context.Background(), "aws-nuke", 5)
			require.NoError(t, err)
			did, err := it.command(false)
			require.NoError(t, err)
			assert.Contains(t, did, "nothing moved: it tracks the issues filed from its plan (lab/aws-nuke#7)")
			assert.Equal(t, []string{"comment:**Command** — lab/aws-nuke#5"}, f.writes, "no label moved")
		})
	}
}
