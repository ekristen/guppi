package persona

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeCache(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for p, c := range files {
		full := filepath.Join(dir, p)
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o700))
		require.NoError(t, os.WriteFile(full, []byte(c), 0o600))
	}
	return dir
}

func TestDiffBuilds(t *testing.T) {
	policy := func(n string) string { return "found_bugs:\n  max_per_day: " + n + "\nintake: label\n" }
	bob := "# Bob\n\nYou deliver.\n\n"
	// The same section further down: the same hunk at other line numbers. (A hunk
	// whose context differs is another change.)
	khan := "# Khan\n\nYou plan.\nYou triage.\n\n" + bob
	a := writeCache(t, map[string]string{
		"dist/bob/AGENTS.md":                   bob + policy("6"),
		"dist/bob/CLAUDE.md":                   bob + policy("6"),
		"dist/khan/AGENTS.md":                  khan + policy("6"),
		"dist/khan/skills/fj/SKILL.md":         "fj\n",
		"dist/bob/skills/fj/SKILL.md":          "fj\n",
		"dist/bob/skills/old/SKILL.md":         "old\n",
		"roles/projects/lab-aws-nuke-dev.json": "{}\n",
	})
	b := writeCache(t, map[string]string{
		"dist/bob/AGENTS.md":                   bob + policy("4"),
		"dist/bob/CLAUDE.md":                   bob + policy("4"),
		"dist/khan/AGENTS.md":                  khan + policy("4"),
		"dist/khan/skills/fj/SKILL.md":         "fj, better\n",
		"dist/bob/skills/fj/SKILL.md":          "fj, better\n",
		"dist/bob/skills/new/SKILL.md":         "new\n",
		"roles/projects/lab-aws-nuke-dev.json": "{}\n",
	})

	changes, err := DiffBuilds(a, b)
	require.NoError(t, err)
	require.Len(t, changes, 4)

	// One policy edit: bob's two identical files, and khan's at other lines.
	assert.Equal(t, []Place{{"bob", "AGENTS.md"}, {"bob", "CLAUDE.md"}, {"khan", "AGENTS.md"}}, changes[0].Places)
	assert.True(t, changes[0].merged)
	assert.Contains(t, changes[0].Hunks, "-  max_per_day: 6\n+  max_per_day: 4\n")

	// A shared skill, once.
	assert.Equal(t, []Place{{"bob", "skills/fj/SKILL.md"}, {"khan", "skills/fj/SKILL.md"}}, changes[1].Places)
	assert.False(t, changes[1].merged)

	assert.Equal(t, []Place{{"bob", "skills/new/SKILL.md"}}, changes[2].Places)
	assert.Nil(t, changes[2].Old)
	assert.Equal(t, []Place{{"bob", "skills/old/SKILL.md"}}, changes[3].Places)
	assert.Nil(t, changes[3].New)

	var out bytes.Buffer
	PrintChanges(&out, changes, "HEAD", "working tree")
	text := out.String()
	assert.Contains(t, text, "=== change 1 of 4, in bob: AGENTS.md CLAUDE.md; khan: AGENTS.md\n(line numbers are bob: AGENTS.md's)\n--- HEAD\n+++ working tree\n@@")
	assert.Contains(t, text, "--- /dev/null\n+++ working tree\n@@ -0,0 +1 @@\n+new\n")
	assert.Contains(t, text, "--- HEAD\n+++ /dev/null\n")
	assert.Equal(t, 4, strings.Count(text, "=== change"))

	out.Reset()
	PrintStat(&out, changes)
	assert.Equal(t, "  bob   AGENTS.md CLAUDE.md skills/fj/SKILL.md skills/new/SKILL.md (new) skills/old/SKILL.md (gone)\n"+
		"  khan  AGENTS.md skills/fj/SKILL.md\n", out.String())

	t.Run("the same build has no changes", func(t *testing.T) {
		changes, err := DiffBuilds(a, a)
		require.NoError(t, err)
		assert.Empty(t, changes)
	})
}

func TestBuildInfoTag(t *testing.T) {
	assert.Empty(t, BuildInfo{}.Tag())
	assert.Equal(t, "0123456789ab", BuildInfo{Commit: "0123456789abcdef"}.Tag())
	assert.Equal(t, "0123456789ab-dirty", BuildInfo{Commit: "0123456789abcdef", Dirty: true}.Tag())

	cache := t.TempDir()
	got, err := ReadBuildInfo(cache)
	require.NoError(t, err)
	assert.Equal(t, BuildInfo{}, got, "a cache from before the record")
	want := BuildInfo{Commit: "abc", Dirty: true, Inputs: "h"}
	require.NoError(t, WriteBuildInfo(cache, want))
	got, err = ReadBuildInfo(cache)
	require.NoError(t, err)
	assert.Equal(t, want, got)
}
