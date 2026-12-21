package persona

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ekristen/guppi/pkg/portfolio"
)

func TestPathOwner(t *testing.T) {
	for p, want := range map[string]string{
		"/api/v1/repos/lab/${repo}/pulls": "lab",
		"/api/v1/orgs/lab/labels":         "lab",
		"/api/v1/repos/${owner}/${repo}":  "${owner}",
		"/api/v3/repos/ekristen/x":        "ekristen",
		"/lab/${repo}.git/**":             "lab",
		"/${owner}/${repo}.git/info/refs": "${owner}",
	} {
		got, ok := pathOwner(p, false)
		assert.True(t, ok, p)
		assert.Equal(t, want, got, p)
	}
	for _, p := range []string{"/api/v1/user", "/api/v1/version"} {
		_, ok := pathOwner(p, false)
		assert.False(t, ok, p)
	}
	// On an API host of its own (api.github.com) the paths have no /api prefix.
	for p, want := range map[string]string{
		"/repos/${owner}/${repo}/pulls": "${owner}",
		"/orgs/initech/repos":           "initech",
		"/users/*/repos":                "*",
		"/repos/**":                     "**",
	} {
		got, ok := pathOwner(p, true)
		assert.True(t, ok, p)
		assert.Equal(t, want, got, p)
	}
	for _, p := range []string{"/search/issues", "/graphql", "/installation/repositories"} {
		_, ok := pathOwner(p, true)
		assert.False(t, ok, p)
	}
}

func TestOutsideOwner(t *testing.T) {
	paths := []string{"/api/v1/repos/lab/${repo}", "/api/v1/user"}
	other := []string{"/api/v1/repos/initech/x"}
	d := &roleDoc{Routes: []route{
		{Hosts: []string{"forge.example"}, Paths: &paths},
		{Hosts: []string{"forge.example"}, Paths: &other, Blocked: true},
	}}
	fj := func(host, owner string) *portfolio.Portfolio {
		return portfolio.New(portfolio.Portfolio{Owner: owner}, "forgejo", host, "https://"+host+"/api/v1")
	}
	assert.Empty(t, outsideOwner(d, fj("forge.example", "lab")), "a blocked route allows nothing")
	assert.Equal(t, []string{"allows 1 paths outside owner initech, such as /api/v1/repos/lab/${repo}"},
		outsideOwner(d, fj("forge.example", "initech")))
	assert.Equal(t, []string{"route 0 reaches forge.example, not other.example"},
		outsideOwner(d, fj("other.example", "initech")), "another host is reported once, not its paths too")
}

func TestOutsideOwnerGitHub(t *testing.T) {
	gh := portfolio.New(portfolio.Portfolio{Owner: "ekristen"}, "github", "github.com", "https://api.github.com")
	api := []string{"/repos/${owner}/${repo}/**", "/repos/*/*/issues", "/users/*/repos", "/search/issues"}
	git := []string{"/${owner}/${repo}.git/git-upload-pack"}
	mcp := []string{"/mcp/**"}
	d := &roleDoc{Routes: []route{
		{Hosts: []string{"api.github.com"}, Paths: &api},
		{Hosts: []string{"github.com"}, Paths: &git},
		{Hosts: []string{"api.githubcopilot.com"}, Paths: &mcp},
	}}
	assert.Empty(t, outsideOwner(d, gh), "the API, git and MCP hosts, and wildcard owners: the installation decides")

	elsewhere := []string{"/repos/initech/x"}
	d = &roleDoc{Routes: []route{
		{Hosts: []string{"api.github.com"}, Paths: &elsewhere},
		{Hosts: []string{"example.com"}, Paths: &mcp},
	}}
	assert.Equal(t, []string{
		"route 1 reaches example.com, not api.github.com or api.githubcopilot.com or github.com",
		"allows 1 paths outside owner ekristen, such as /repos/initech/x",
	}, outsideOwner(d, gh))
}
