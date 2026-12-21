package policy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

const testDefaults = `# Defaults for every portfolio.
policy:
  # Who reviews.
  human_reviewer: alice

  # Paths a person merges.
  protected_paths:
    - ".github/**"
    - "go.mod"

  merge:
    enabled: false
    method: squash   # squash, merge or rebase

  found_bugs:
    max_depth: 1
    max_per_day: 6
`

const testLab = `name: lab
extends: defaults.yaml
forge: example
owner: lab
inbox: ops

# The lab's policy.
policy:
  mode: on
  paused: false
  merge:
    enabled: true
    authors: ["bob"]
  protected_paths:
    - ".forgejo/**"
`

func writeRoot(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	files["forges/example.yaml"] = "name: example\nkind: forgejo\nhost: forge.example\n"
	for p, c := range files {
		require.NoError(t, os.MkdirAll(filepath.Join(root, filepath.Dir(p)), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(root, p), []byte(c), 0o600))
	}
	return root
}

func TestReadEffective(t *testing.T) {
	root := writeRoot(t, map[string]string{"portfolios/lab.yaml": testLab, "portfolios/defaults.yaml": testDefaults})
	out, err := ReadEffective(root, "lab")
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, yaml.Unmarshal(out, &got))
	assert.Equal(t, "lab", got["portfolio"], "the portfolio's name")
	assert.Equal(t, "alice", got["human_reviewer"])
	// A list replaces the default's whole.
	assert.Equal(t, []any{".forgejo/**"}, got["protected_paths"])
	// A mapping merges key by key; repos is the owner's.
	assert.Equal(t, map[string]any{"enabled": true, "method": "squash", "authors": []any{"bob"},
		"repos": []any{"lab/*"}}, got["merge"])
	assert.Equal(t, map[string]any{"repos": []any{"lab/*"}, "trusted_authors": []any{"alice"}}, got["authorize"],
		"trusted_authors defaults to the approvers: human_reviewer here")
	assert.Equal(t, []any{"alice"}, got["trusted_code"], "and so does trusted_code")
	assert.Equal(t, map[string]any{"forge": "forgejo", "repo": "lab/ops"}, got["digest"])
	assert.Equal(t, map[string]any{"max_depth": 1, "max_per_day": 6}, got["found_bugs"])
	s := string(out)
	assert.Contains(t, s, "# The lab's policy.")
	assert.NotContains(t, s, "# Defaults for every portfolio.")
	assert.Contains(t, s, "# Who reviews.")
	assert.Contains(t, s, "# squash, merge or rebase")
	assert.Contains(t, s, `authors: ["bob"]`)
	// The portfolio's own keys first, then what it takes from the defaults.
	assert.Less(t, strings.Index(s, "mode: on"), strings.Index(s, "human_reviewer:"))
	assert.Less(t, strings.Index(s, "enabled: true"), strings.Index(s, "method: squash"))
}

func TestTrustedDefaults(t *testing.T) {
	for name, c := range map[string]struct{ lab, code string }{
		"a team's approvers": {"name: lab\noperator: {handle: \"@lab/x\", approvers: [a, b]}\npolicy:\n  mode: on\n", "[a, b]"},
		"a one-user handle":  {"name: lab\noperator: \"@carol\"\npolicy:\n  mode: on\n", "[carol]"},
		"a list set stays":   {"name: lab\noperator: \"@carol\"\npolicy:\n  trusted_code: [dave]\n", "[dave]"},
	} {
		t.Run(name, func(t *testing.T) {
			out, err := ReadEffective(writeRoot(t, map[string]string{"portfolios/lab.yaml": c.lab}), "lab")
			require.NoError(t, err)
			assert.Contains(t, string(out), "trusted_code: "+c.code)
		})
	}
	out, err := ReadEffective(writeRoot(t, map[string]string{"portfolios/lab.yaml": "name: lab\noperator: \"@org/team\"\npolicy:\n  mode: on\n"}), "lab")
	require.NoError(t, err)
	assert.NotContains(t, string(out), "trusted_code", "a team handle names no one")
}

func TestReadEffectiveWithoutDefaults(t *testing.T) {
	root := writeRoot(t, map[string]string{"portfolios/lab.yaml": strings.Replace(testLab, "extends: defaults.yaml\n", "", 1)})
	out, err := ReadEffective(root, "lab")
	require.NoError(t, err)
	assert.Contains(t, string(out), "mode: on")
	assert.NotContains(t, string(out), "human_reviewer")
}

func TestReadEffectiveRefuses(t *testing.T) {
	root := writeRoot(t, map[string]string{"portfolios/lab.yaml": "name: lab\n"})
	_, err := ReadEffective(root, "lab")
	assert.ErrorContains(t, err, "needs a policy: block")
	root = writeRoot(t, map[string]string{"portfolios/lab.yaml": "name: lab\npolicy:\n  portfolio: oss\n"})
	_, err = ReadEffective(root, "lab")
	assert.ErrorContains(t, err, "the file's name")
	root = writeRoot(t, map[string]string{"portfolios/lab.yaml": testLab})
	_, err = ReadEffective(root, "lab")
	assert.ErrorContains(t, err, "defaults.yaml", "a base that isn't there")
}

// A base may hold more than policy: what it sets elsewhere is the portfolio's too,
// and the policy is still only the policy.
func TestReadEffectiveBaseBeyondPolicy(t *testing.T) {
	root := writeRoot(t, map[string]string{
		"portfolios/lab.yaml":      testLab,
		"portfolios/defaults.yaml": "notify:\n  matrix: {room: \"#ops\"}\n" + testDefaults[strings.Index(testDefaults, "policy:"):],
	})
	out, err := ReadEffective(root, "lab")
	require.NoError(t, err)
	assert.NotContains(t, string(out), "notify")
	assert.Contains(t, string(out), "human_reviewer")
}

func TestWrap(t *testing.T) {
	assert.Equal(t, "policy:\n  mode: on\n  merge:\n    enabled: true\n", string(Wrap("mode: on\nmerge:\n  enabled: true\n")))
}
