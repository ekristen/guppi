package dispatch

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/forgeapi"
)

func TestParseCommand(t *testing.T) {
	for body, want := range map[string]string{
		"approve": "approve", "Approve.": "approve", "/build": "build", "hold!": "hold", "plan\n\nplease": "plan",
		"approved": "approve", "approve this, but": "", "I approve": "", "": "", "building": "",
	} {
		assert.Equal(t, want, parseCommand(body), body)
	}
}

func TestCommand(t *testing.T) {
	scope := forgeapi.Comment{ID: 10, User: forgeapi.User{Login: PM}, Body: "**Scope** — lab/aws-nuke#5",
		CreatedAt: at("2026-12-11T09:00:00-07:00")}
	say := func(id int64, who, body, when string) forgeapi.Comment {
		return forgeapi.Comment{ID: id, User: forgeapi.User{Login: who}, Body: body, CreatedAt: at(when)}
	}
	after := "2026-12-11T10:30:00-07:00"
	cases := []struct {
		name   string
		status string
		cs     []forgeapi.Comment
		writes []string
		did    string
	}{
		{"approve on an idea asks for a plan", "status/idea", []forgeapi.Comment{say(1, "bob", "approve", after)},
			[]string{"+status/requested", "-status/idea", "comment:**Command** — lab/aws-nuke#5"}, "status/idea → status/requested"},
		{"build on a scoped backlog item authorizes it", "status/backlog", []forgeapi.Comment{scope, say(1, "alice", "build", after)},
			[]string{"+status/implement", "-status/backlog", "comment:**Command** — lab/aws-nuke#5"}, "authorized by alice (a person merges it)"},
		{"build with no scope moves nothing, and says so", "status/backlog", []forgeapi.Comment{say(1, "alice", "build", after)},
			[]string{"comment:**Command** — lab/aws-nuke#5"}, "nothing moved: there is no **Scope**"},
		{"hold adds needs/decision", "status/implement", []forgeapi.Comment{say(1, "bob", "hold", after)},
			[]string{"+needs/decision", "comment:**Command** — lab/aws-nuke#5"}, "added needs/decision"},
		{"a stranger's command", "status/idea", []forgeapi.Comment{say(1, "mallory", "approve", after)}, nil, ""},
		{"a command from before the status", "status/idea", []forgeapi.Comment{say(1, "bob", "approve", "2026-12-11T09:00:00-07:00")}, nil, ""},
		{"a command already answered", "status/idea", []forgeapi.Comment{say(1, "bob", "approve", after),
			say(2, Guppi, "**Command** — lab/aws-nuke#5\n\nbob's `approve` (c1): …", after)}, nil, ""},
		{"approve on a drafted plan is Khan's answer", "status/drafted", []forgeapi.Comment{
			say(9, PM, "**Plan** — lab/aws-nuke#5", "2026-12-11T10:10:00-07:00"), say(1, "bob", "approve", after)}, nil, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake()
			f.setStatus(c.status, t0)
			f.issueCs = c.cs
			d := setupLab(t, f)
			team(d)
			it, err := d.Load(context.Background(), "aws-nuke", 5)
			require.NoError(t, err)
			did, err := it.command(false)
			require.NoError(t, err)
			if c.did == "" {
				assert.Empty(t, did)
			} else {
				assert.Contains(t, did, c.did)
			}
			assert.Equal(t, c.writes, f.writes)
		})
	}
}

func TestCommandBy(t *testing.T) {
	move := at("2026-12-11T11:00:00-07:00")
	ack := forgeapi.Comment{User: forgeapi.User{Login: Guppi}, CreatedAt: at("2026-12-11T11:00:02-07:00"),
		Body: "**Command** — lab/aws-nuke#5\n\nalice's `build` (c12): status/backlog → status/implement (x). — GUPPI"}
	assert.Equal(t, "alice (`build`)", commandBy(Guppi, []forgeapi.Comment{ack}, move))
	assert.Empty(t, commandBy(Guppi, []forgeapi.Comment{ack}, at("2026-12-11T10:00:00-07:00")), "another move")
	forged := ack
	forged.User.Login = "mallory"
	assert.Empty(t, commandBy(Guppi, []forgeapi.Comment{forged}, move), "only guppi's own comment")
}
