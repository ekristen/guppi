package persona

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParsePersonaDefaults(t *testing.T) {
	root := writeCache(t, map[string]string{
		"personas/bob/persona.yaml": "description: Bob.\nextends: [found-bugs, pipeline]\n" +
			"identity:\n  forgejo: {role: forgejo-deliver}\n  github: {account: \"bob[bot]\", role: github-deliver}\n",
		"personas/khan/persona.yaml": "name: khan\ninstructions: [rules.md]\nharness: codex\n" +
			"identity:\n  forgejo: {account: khan-bot}\n",
		"personas/odd/persona.yaml": "name: other\n",
	})
	p, err := parsePersona(root, "bob")
	require.NoError(t, err)
	assert.Equal(t, "bob", p.Name, "the directory's name")
	assert.Equal(t, []string{"identity.md", "role.md", "soul.md", "rules.md"}, p.Instructions)
	assert.Equal(t, []string{"operator", "pipeline", "found-bugs"}, p.Extends, "operator and pipeline first, each once")
	assert.Equal(t, "claude-code", p.Harness)
	assert.Equal(t, "bob", p.Identity["forgejo"].Account, "a Forgejo account is the persona's name")
	assert.Equal(t, "bob[bot]", p.Identity["github"].Account, "a GitHub account is never guessed")

	p, err = parsePersona(root, "khan")
	require.NoError(t, err, "a name equal to the directory's is accepted")
	assert.Equal(t, []string{"rules.md"}, p.Instructions)
	assert.Equal(t, []string{"operator", "pipeline"}, p.Extends)
	assert.Equal(t, "codex", p.Harness)
	assert.Equal(t, "khan-bot", p.Identity["forgejo"].Account)

	_, err = parsePersona(root, "odd")
	assert.ErrorContains(t, err, `name "other" does not match the directory`)
}
