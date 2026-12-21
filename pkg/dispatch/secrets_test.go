package dispatch

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/discobox"
	"github.com/ekristen/guppi/pkg/portfolio"
)

// secretRunner answers `secret ls` with ls and records every other call.
type secretRunner struct {
	ls    string
	calls [][]string
}

func (r *secretRunner) Run(_ context.Context, args ...string) ([]byte, error) {
	if len(args) >= 2 && args[0] == "secret" && args[1] == "ls" {
		return []byte(r.ls), nil
	}
	r.calls = append(r.calls, args)
	return nil, nil
}

func ossPortfolio() *portfolio.Portfolio {
	return &portfolio.Portfolio{
		Name: "oss", Kind: "github", Host: "github.com", Owner: "alice", Dispatcher: "guppi",
		Stages: map[string]portfolio.Stage{
			"pm": {Persona: "khan"}, "research": {Persona: "bill"}, "implement": {Persona: "bob"},
			"review": {Persona: "garfield"},
		},
		Accounts:    map[string]string{"khan": "khan[bot]", "bill": "bill[bot]", "bob": "bob[bot]", "garfield": "garfield"},
		Apps:        map[string]string{"guppi": "Iv1", "khan": "Iv2", "bill": "Iv3", "bob": "Iv4"},
		Secrets:     map[string]string{"khan": "khan-github", "bill": "bill-github", "bob": "bob-github", "garfield": "garfield-github"},
		SigningKeys: map[string]string{"bob": "bob-ssh-signing"},
	}
}

func findings(fs []Finding) string {
	var b strings.Builder
	for _, f := range fs {
		b.WriteString(f.Level + " " + f.Text + "\n")
	}
	return b.String()
}

func TestSecretNeeds(t *testing.T) {
	d := &Dispatcher{P: ossPortfolio()}
	var got []string
	for _, n := range d.SecretNeeds() {
		got = append(got, n.Persona+" "+n.Name+" "+n.Kind)
	}
	// Stage order; the dispatcher holds no box secret; garfield has no App, so his
	// secret is a token kept by hand.
	assert.Equal(t, []string{"khan khan-github app", "bill bill-github app", "bob bob-github app",
		"bob bob-ssh-signing signing", "garfield garfield-github token"}, got)

	// A repository's grant: its secret is needed, and made by hand.
	d.P.Repos = map[string]portfolio.RepoSettings{"aws-nuke": {Grants: []portfolio.Grant{{
		Stages: []string{"implement", "qa"}, Secrets: map[string]string{"AWS_ACCESS_KEY_ID": "aws-static"}}}}}
	needs := d.SecretNeeds()
	last := needs[len(needs)-1]
	assert.Equal(t, SecretNeed{Name: "aws-static", Persona: d.P.Owner + "/aws-nuke implement,qa", Kind: SecretGrant}, last)
	r := &secretRunner{ls: `{"secrets":[]}`}
	d.D = &discobox.Client{R: r}
	assert.Contains(t, findings(d.Secrets(context.Background(), false)),
		"FAIL "+d.P.Owner+"/aws-nuke implement,qa: no discobox secret aws-static, which the repository's grant binds")
}

func TestSecretsCheckAndFix(t *testing.T) {
	self := selfPath()
	ls := `{"secrets":[
		{"name":"khan-github","type":"token","ttlSeconds":3000,
		 "refreshCommand":["` + self + `","--portfolio","oss","token","khan"],
		 "routes":[{"hosts":["api.github.com"]},{"hosts":["api.githubcopilot.com"]},{"hosts":["github.com"],"paths":["/alice/**"]}]},
		{"name":"bob-github","type":"token","ttlSeconds":300,
		 "refreshCommand":["` + self + `","--portfolio","oss","token","bob"],
		 "routes":[{"hosts":["api.github.com"]}]},
		{"name":"garfield-github","type":"token","refreshCommand":["gh","auth","token"]}
	]}`
	r := &secretRunner{ls: ls}
	d := &Dispatcher{P: ossPortfolio(), D: &discobox.Client{R: r}}

	// Read only: nothing is written.
	out := findings(d.Secrets(context.Background(), false))
	assert.Empty(t, r.calls)
	assert.Contains(t, out, "ok khan: discobox secret khan-github exists")
	assert.Contains(t, out, "FAIL bill: no discobox secret bill-github (guppi secrets --fix creates it)")
	assert.Contains(t, out, "warn bob: discobox secret bob-github has drifted: routes api.github.com")
	assert.Contains(t, out, "ttl 300s, want 50m")
	assert.Contains(t, out, "FAIL bob: no signing key secret bob-ssh-signing")
	assert.Contains(t, out, "ok garfield: discobox secret garfield-github exists (a github token, kept by hand)")

	// Fix: bill's is created, bob's corrected; nothing else is touched.
	out = findings(d.Secrets(context.Background(), true))
	assert.Contains(t, out, "fixed bill: created discobox secret bill-github")
	assert.Contains(t, out, "fixed bob: corrected discobox secret bob-github")
	assert.Contains(t, out, "FAIL bob: no signing key secret bob-ssh-signing")
	routes := []string{"--route", "api.github.com", "--route", "api.githubcopilot.com", "--route", "github.com/alice/**"}
	require.Len(t, r.calls, 2)
	assert.Equal(t, append(append([]string{"secret", "create", "--name", "bill-github", "--type", "token"}, routes...),
		"--refresh-command", self+" --portfolio oss token bill", "--ttl", "50m"), r.calls[0])
	assert.Equal(t, append(append([]string{"secret", "update", "bob-github"}, routes...),
		"--refresh-command", self+" --portfolio oss token bob", "--ttl", "50m"), r.calls[1])
}

// A secret of the App's name that guppi doesn't fill is reported and left alone.
func TestSecretsLeavesOthersAlone(t *testing.T) {
	r := &secretRunner{ls: `{"secrets":[{"name":"khan-github","type":"token","refreshCommand":["gh","auth","token"]}]}`}
	p := ossPortfolio()
	p.Stages = map[string]portfolio.Stage{"pm": {Persona: "khan"}}
	d := &Dispatcher{P: p, D: &discobox.Client{R: r}}
	out := findings(d.Secrets(context.Background(), true))
	assert.Contains(t, out, `FAIL khan: discobox secret khan-github is not filled by guppi token (refresh command "gh auth token")`)
	assert.Empty(t, r.calls)
}

// Posted text names the person who decides by the portfolio's operator, else a
// mention of the policy's human_reviewer: never a first name.
func TestOperator(t *testing.T) {
	d := setupFound(t, chainForge())
	assert.Equal(t, "the operator", d.operator(), "no human_reviewer in this policy")
	d.P.Operator = portfolio.Operator{Handle: "@org/maintainers"}
	assert.Equal(t, "@org/maintainers", d.operator())
}
