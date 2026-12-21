package persona

import (
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVariant(t *testing.T) {
	fixture(t, map[string]string{"personas/khan/local@github-reply.md": "LOCAL REPLY\n", "personas/khan/local.md": "LOCAL KHAN\n"})
	doc := compiled(t, "khan@github-reply/AGENTS.md")
	assert.Contains(t, doc, "# Persona: khan, as github-reply")
	assert.Contains(t, doc, "# User", "the fragments it lists")
	for _, gone := range []string{"# Pipeline", "The policy.", "# Rules", "LOCAL KHAN", "## Forgejo", "forge.example"} {
		assert.NotContains(t, doc, gone, "no implicit fragments, none of the persona's own prose, one forge")
	}
	reply, local := strings.Index(doc, "# Replies"), strings.Index(doc, "LOCAL REPLY")
	assert.True(t, reply >= 0 && local > reply, "its instructions, then local@<role>.md")
	assert.Contains(t, doc, "You act on GitHub (`github.com`) as **khan-x[bot]**", "the forge identity stays")
	assert.Contains(t, doc, "Your role is `github-reply`.")
	assert.Equal(t, doc, read(filepath.Join("dist", "khan@github-reply", "skills", "persona", "PERSONA.md")))

	assert.FileExists(t, filepath.Join("dist", "khan@github-reply", "roles", "oss", "github-reply.json"))
	assert.NoFileExists(t, filepath.Join("dist", "khan@github-reply", "roles", "oss", "github-pm.json"))
	assert.NoFileExists(t, filepath.Join("dist", "khan", "roles", "oss", "github-reply.json"),
		"the persona itself hands the role over")
	assert.Contains(t, read(filepath.Join("dist", "khan", "launch.sh")),
		`[[ ${ROLE:-} == github-reply ]] && exec "$here/../khan@github-reply/launch.sh" "$@"`)
	assert.Contains(t, read(filepath.Join("dist", "khan", "AGENTS.md")), "LOCAL KHAN")
	assert.NotContains(t, read(filepath.Join("dist", "khan", "AGENTS.md")), "LOCAL REPLY")

	dist, err := filepath.Abs("dist")
	require.NoError(t, err)
	l, err := LaunchCommand(".", dist, "khan", LaunchInput{Forge: "github", Owner: "someone", Repo: "r",
		Role: "github-reply", Issue: "7"})
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dist, "khan@github-reply"), l.Dir)
	assert.Contains(t, l.Args, "khan-github:GH_TOKEN,policy=roles/oss/github-reply.json,issue=7,repo=r")
	assert.Contains(t, l.Args, "persona=khan", "still Khan, for the usage gate and the box log")
	assert.Empty(t, Validate().Errors)
}

func TestVariantChecked(t *testing.T) {
	fixture(t, map[string]string{
		"personas/khan/persona.yaml": "description: Khan.\nidentity:\n  forgejo: {role: forgejo-pm}\n" +
			"  github: {account: \"khan-x[bot]\", role: github-pm, alt_roles: [github-reply]}\n" +
			"variants:\n  github-reply: {extends: [nope], instructions: [missing.md], skills: [none]}\n" +
			"  github-pm: {}\n  forgejo-research: {}\n",
		"personas/khan/local@other.md": "x\n",
	})
	assert.Error(t, Compile(io.Discard, nil))
	errs := strings.Join(Validate().Errors, "\n")
	assert.Contains(t, errs, "variants.forgejo-research: no identity has the role forgejo-research")
	assert.Contains(t, errs, "variants.github-pm: github-pm is identity.github's role; a variant is for one of its alt_roles")
	assert.Contains(t, errs, "variants.github-reply: shared fragment nope not found")
	assert.Contains(t, errs, "variants.github-reply: instructions file missing.md not found")
	assert.Contains(t, errs, "variants.github-reply: skill none not found")
	assert.Contains(t, errs, "personas/khan/local@other.md: persona khan has no variant other to add to")
}
