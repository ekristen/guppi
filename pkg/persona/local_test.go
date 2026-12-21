package persona

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAdditions(t *testing.T) {
	fixture(t, map[string]string{
		"personas/_shared/operator.local.md": "LOCAL USER\n",
		"personas/bob/local.md":              "LOCAL BOB\n",
	})
	doc := compiled(t, "bob/AGENTS.md")
	user, local, pipeline := strings.Index(doc, "# User"), strings.Index(doc, "LOCAL USER"), strings.Index(doc, "# Pipeline")
	require.True(t, user >= 0 && local >= 0 && pipeline >= 0)
	assert.Less(t, user, local, "the addition follows its fragment")
	assert.Less(t, local, pipeline, "and comes before the next one")
	rules, bob, ctx := strings.Index(doc, "# Rules"), strings.Index(doc, "LOCAL BOB"), strings.Index(doc, "# Operating context")
	assert.Less(t, rules, bob, "local.md follows the persona's instructions")
	assert.Less(t, bob, ctx, "ahead of the generated context")
	assert.NotContains(t, compiled(t, "khan/AGENTS.md"), "LOCAL BOB", "only bob's")
	assert.Contains(t, compiled(t, "khan/AGENTS.md"), "LOCAL USER", "every persona extending user")
	assert.Empty(t, Validate().Errors)
}

func TestAdditionUnknown(t *testing.T) {
	fixture(t, map[string]string{"personas/_shared/nothing.local.md": "x\n"})
	rep := Validate()
	assert.Contains(t, rep.Warnings, "personas/_shared/nothing.local.md: no personas/_shared/nothing.md, so no persona extends it")
}
