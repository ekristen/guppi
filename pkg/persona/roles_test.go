package persona

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The isolation between portfolios on one forge: Bob holds stages in lab and oss,
// not private, so he has no role that reaches private's owner, and his lab role
// reaches lab/ and nothing else.
func TestPortfolioRolesIsolation(t *testing.T) {
	fixture(t, nil)
	require.NoError(t, Compile(io.Discard, nil))

	entries, err := os.ReadDir(filepath.Join("dist", "bob", "roles"))
	require.NoError(t, err)
	var dirs []string
	for _, e := range entries {
		dirs = append(dirs, e.Name())
	}
	assert.Equal(t, []string{"lab", "oss"}, dirs, "no role for a portfolio bob holds no stage in")
	_ = filepath.WalkDir(filepath.Join("dist", "bob"), func(p string, d os.DirEntry, err error) error {
		require.NoError(t, err)
		if !d.IsDir() {
			assert.NotContains(t, read(p), "initech", "%s names private's owner", p)
		}
		return nil
	})

	d, err := loadRole(filepath.Join("dist", "bob", "roles", "lab", "forgejo-deliver.json"))
	require.NoError(t, err)
	assert.NotContains(t, d.Parameters, "owner", "the owner is filled in, not a parameter")
	assert.Contains(t, d.Parameters, "repo", "other parameters are discobox's to fill")
	for _, r := range d.Routes {
		if r.Blocked {
			continue
		}
		for _, p := range r.paths() {
			ok := strings.HasPrefix(p, "/api/v1/repos/lab/") || strings.HasPrefix(p, "/lab/") ||
				p == "/api/v1/user" || p == "/api/v1/version"
			assert.True(t, ok, "lab role path %s is outside lab/", p)
		}
	}
	assert.NotContains(t, read(filepath.Join("dist", "bob", "roles", "lab", "forgejo-deliver.json")), "${owner}")

	// Howard holds private only; Khan both, each with its own owner.
	assert.NoDirExists(t, filepath.Join("dist", "howard", "roles", "lab"))
	assert.Contains(t, read(filepath.Join("dist", "khan", "roles", "private", "forgejo-pm.json")), "/api/v1/repos/initech/")
	assert.NotContains(t, read(filepath.Join("dist", "khan", "roles", "lab", "forgejo-pm.json")), "initech")

	var held map[string]heldPortfolio
	require.NoError(t, json.Unmarshal([]byte(read(filepath.Join("dist", "bob", manifestFile))), &held))
	assert.Equal(t, map[string]heldPortfolio{"lab": {Forge: "forgejo", Owner: "lab"},
		"oss": {Forge: "github", Owner: "someone"}}, held)
	assert.Empty(t, Validate().Errors)
}

func TestCompiledRolesChecked(t *testing.T) {
	fixture(t, map[string]string{
		// A role that names another owner literally, as the lab roles did.
		"roles/forgejo-review.json": `{"parameters": {"repo": {}}, "routes": [{"hosts": ["forge.example"],
			"paths": ["/api/v1/repos/lab/${repo}"], "methods": ["GET"]}]}`,
	})
	require.NoError(t, Compile(io.Discard, nil))
	planted := filepath.Join("dist", "bob", "roles", "private", "forgejo-deliver.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(planted), 0o755))
	require.NoError(t, os.WriteFile(planted, []byte(`{"parameters": {"owner": {}}, "routes": [{"hosts": ["forge.example"],
		"paths": ["/api/v1/repos/${owner}/x"]}]}`), 0o600))
	errs := strings.Join(Validate().Errors, "\n")
	assert.Contains(t, errs, "dist/bob/roles/private/forgejo-deliver.json: bob holds no stage in portfolio private")
	assert.Contains(t, errs, "dist/bob/roles/private/forgejo-deliver.json: ${owner} is left unfilled")
	assert.Contains(t, errs, "dist/bob/roles/private/forgejo-deliver.json: still takes an owner parameter")
	assert.Contains(t, errs, "dist/garfield/roles/private/forgejo-review.json: allows 1 paths outside owner initech")
}

func TestLaunchPicksThePortfoliosRole(t *testing.T) {
	fixture(t, nil)
	require.NoError(t, Compile(io.Discard, nil))
	dist, err := filepath.Abs("dist")
	require.NoError(t, err)
	in := LaunchInput{Forge: "forgejo", Owner: "initech", Repo: "x", Portfolio: "private"}
	l, err := LaunchCommand(".", dist, "khan", in)
	require.NoError(t, err)
	assert.Contains(t, l.Args, "khan-forgejo:FORGEJO_TOKEN,policy=roles/private/forgejo-pm.json")

	in.Portfolio = ""
	_, err = LaunchCommand(".", dist, "khan", in)
	assert.ErrorContains(t, err, "holds: lab private); set PORTFOLIO", "two portfolios on the forge: name one")

	in.Portfolio, in.Owner = "lab", "initech"
	_, err = LaunchCommand(".", dist, "khan", in)
	assert.ErrorContains(t, err, "portfolio lab is owner lab, not initech")

	_, err = LaunchCommand(".", dist, "bob", LaunchInput{Forge: "forgejo", Owner: "initech", Repo: "x",
		Portfolio: "private"})
	assert.ErrorContains(t, err, "persona bob holds no stage in portfolio 'private' on forgejo (holds: lab)")

	l, err = LaunchCommand(".", dist, "bob", LaunchInput{Forge: "forgejo", Owner: "lab", Repo: "x"})
	require.NoError(t, err, "one portfolio on the forge: it is the default")
	assert.Contains(t, l.Args, "bob-forgejo:FORGEJO_TOKEN,policy=roles/lab/forgejo-deliver.json,repo=x")
}
