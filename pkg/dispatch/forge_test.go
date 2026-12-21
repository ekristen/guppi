package dispatch

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ekristen/guppi/pkg/forgeapi"
	"github.com/ekristen/guppi/pkg/forgejo"
	"github.com/ekristen/guppi/pkg/github"
	"github.com/ekristen/guppi/pkg/portfolio"
)

// The dispatcher's client is the portfolio's forge's kind, at its API, as its
// dispatcher, answering in persona names.
func TestUsePortfolioKinds(t *testing.T) {
	d := &Dispatcher{}
	lab := labPortfolio()
	d.UsePortfolio(lab)
	fj, ok := d.F.(*forgejo.Client)
	if assert.True(t, ok, "Forgejo's logins are the names: no wrapper") {
		assert.Equal(t, lab.API(), fj.Base)
		assert.Equal(t, Guppi, fj.Self)
	}

	oss := portfolio.New(portfolio.Portfolio{Name: "oss", Forge: "github", Owner: "alice", Inbox: "ops",
		Dispatcher: "guppi", DispatcherAccount: "guppi-dev[bot]",
		Stages: map[string]portfolio.Stage{"implement": {Persona: "bob"}}}, "github", "github.com", "https://api.github.com")
	oss.Accounts = map[string]string{"bob": "bob1-dev[bot]"}
	d.UsePortfolio(oss)
	gh, ok := forgeapi.Unwrap(d.F).(*github.Client)
	if assert.True(t, ok) {
		assert.Equal(t, "https://api.github.com", gh.Base)
		assert.Equal(t, "guppi", gh.Self, "writes and reads find guppi's token by name")
	}
	assert.NotEqual(t, forgeapi.Forge(gh), d.F, "App logins: wrapped")
	assert.Equal(t, "bob", d.Who.Dev)
	if assert.NotNil(t, d.minter, "a GitHub client gets its tokens from the minter") {
		assert.NotNil(t, gh.Token)
	}
	assert.False(t, gh.Installed, "no App for guppi: the owner's repositories")
	oss.Apps = map[string]string{"guppi": "Iv23guppi"}
	d.UsePortfolio(oss)
	assert.True(t, forgeapi.Unwrap(d.F).(*github.Client).Installed, "guppi's App: its installation's")

	d.UsePortfolio(lab)
	_, ok = d.F.(*forgejo.Client)
	assert.True(t, ok, "back on Forgejo")
}
