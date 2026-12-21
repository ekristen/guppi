package dispatch

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/portfolio"
)

func TestRoster(t *testing.T) {
	p := labPortfolio()
	p.Stages["repro"] = portfolio.Stage{Persona: "scully"}
	r := NewRoster(p)

	assert.Equal(t, "scully", r.Repro, "repro and qa are separate stages")
	assert.Equal(t, QA, r.QA)
	assert.True(t, r.Owns("Reproduction: ", "scully"))
	assert.False(t, r.Owns("Reproduction: ", QA))
	assert.True(t, r.Owns("Verification: ", QA))
	assert.True(t, r.Owns("Research", Bill))
	assert.True(t, r.Owns("Research", PM))
	assert.False(t, r.Owns("Completion report", Howard), "howard holds no lab stage")
	assert.True(t, r.Owns("Changes requested", Guppi))

	assert.True(t, r.Member(Howard), "a persona on the forge is the roster's, staged or not")
	assert.True(t, r.Member(Guppi))
	assert.False(t, r.Member("alice"))
	assert.True(t, r.Writer(PM))
	assert.False(t, r.Writer(Dev))

	assert.False(t, r.HasCheckout(Merge))
	assert.False(t, r.HasCheckout(Bill))
	assert.True(t, r.HasCheckout(Dev))
	assert.Equal(t, "forgejo-lab-pm", r.Role("pm"))
	assert.Empty(t, r.Role("implement"))

	st, ok := r.Stage("status/repro")
	require.True(t, ok)
	assert.Equal(t, Stage{Name: "repro", Persona: "scully", Tail: stageTails["status/repro"][1]}, st)
	_, ok = r.Stage("status/triage")
	assert.False(t, ok, "Khan's statuses launch by event")
	assert.Equal(t, "scully", r.StagePersona("repro"))
	assert.Equal(t, PM, r.StagePersona("backlog"))
}

// On GitHub a persona's login is its App's bot, and the forge reports it by name:
// an outside PR check (intake, community) sees "bob", which is the roster's.
func TestRosterMemberByName(t *testing.T) {
	p := labPortfolio()
	p.Accounts = map[string]string{Dev: "bob1-acme-dev[bot]"}
	r := NewRoster(p)
	assert.True(t, r.Member(Dev))
	assert.True(t, r.Member("bob1-acme-dev[bot]"))
	assert.False(t, r.Member("bob[outside]"))
	assert.False(t, r.Member("alice"))
}

func TestRosterNames(t *testing.T) {
	p := labPortfolio()
	p.Stages["pm"] = portfolio.Stage{Persona: "picard"}
	p.Stages["review"] = portfolio.Stage{Persona: "reviewer"}
	p.Names = map[string]portfolio.PersonaName{
		"picard":   {Display: "Captain Picard", From: "khan"},
		"reviewer": {}, // a shipped role persona: called by its job
	}
	r := NewRoster(p)
	assert.Equal(t, "Captain Picard", r.PMName(), "a character by its display name")
	assert.Equal(t, "Captain Picard", r.PMNameStart())
	assert.Equal(t, "the reviewer", r.Name(r.Review), "a role persona by its job")
	assert.Equal(t, "The reviewer", r.NameStart(r.Review))
	assert.Equal(t, "Bob", r.Name(Dev), "no persona.yaml read: its name, capitalized")

	p.Stages["pm"] = portfolio.Stage{Persona: "pm"}
	r = NewRoster(p)
	assert.Equal(t, "the PM", r.PMName())
	assert.Equal(t, "The PM", r.PMNameStart())
}
