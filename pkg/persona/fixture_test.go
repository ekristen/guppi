package persona

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/config"
)

// fixture copies testdata/config into a scratch directory, applies EDIT (path ->
// content; empty content removes the file), and makes it the working directory,
// as a build does.
func fixture(t *testing.T, edit map[string]string) {
	t.Helper()
	src, err := filepath.Abs(filepath.Join("testdata", "config"))
	require.NoError(t, err)
	dir := t.TempDir()
	require.NoError(t, config.CopyInputs(src, dir))
	for p, c := range edit {
		full := filepath.Join(dir, p)
		if c == "" {
			require.NoError(t, os.Remove(full))
			continue
		}
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(c), 0o600))
	}
	t.Chdir(dir)
}

// compiled compiles the fixture in the working directory and returns a compiled
// file, dist/<path>.
func compiled(t *testing.T, path string) string {
	t.Helper()
	require.NoError(t, Compile(io.Discard, nil))
	b, err := os.ReadFile(filepath.Join("dist", path))
	require.NoError(t, err)
	return string(b)
}

func TestFixtureCompilesClean(t *testing.T) {
	fixture(t, nil)
	require.NoError(t, Compile(io.Discard, nil))
	rep := Validate()
	assert.Empty(t, rep.Errors)
	assert.Empty(t, rep.Warnings)
}

func TestCheckPoliciesParsed(t *testing.T) {
	fixture(t, map[string]string{"portfolios/defaults.yaml": `dispatcher: guppi
policy: {trusted_code: [op], max_in_flight: 1, protected_paths: [], send_backs: {max_rounds: 3},
  merge: {enabled: false}, public_replies: {enabled: true}, authorize: {classes: [class/feature]}}
`})
	errs := Validate().Errors
	assert.Contains(t, errs, "portfolios/private.yaml policy: the private portfolio's issues are private; no automated replies")
	assert.Contains(t, errs, "portfolios/lab.yaml policy: class/feature can never be authorized by policy")
	assert.NotContains(t, strings.Join(errs, "\n"), "needs merge.enabled", "a flow mapping is read as one")
}

func TestCheckCommunity(t *testing.T) {
	fixture(t, map[string]string{"portfolios/lab.yaml": strings.Replace(read(filepath.Join("testdata", "config",
		"portfolios", "lab.yaml")), "policy:\n", "policy:\n  community: {mode: auto}\n", 1)})
	assert.Contains(t, strings.Join(Validate().Errors, "\n"),
		"community.mode auto needs since (RFC 3339 or YYYY-MM-DD)")
}
