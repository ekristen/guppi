package dispatch

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/ekristen/guppi/pkg/forgeapi"
)

func comment(who, body string) forgeapi.Comment {
	return forgeapi.Comment{User: forgeapi.User{Login: who}, Body: body}
}

func TestArtifacts(t *testing.T) {
	ref := "lab/aws-nuke#5"
	cs := []forgeapi.Comment{
		comment(Dev, "**Completion report** — lab/aws-nuke#5\n\nbody"),
		comment(Dev, "**Completion report** — lab/aws-nuke#6"), // another item
		comment(Review, "**Review: CLEAR**"),
		comment(Review, "**Review: BLOCKING (2)**"),
		comment(Review, "**Review: HUMAN REVIEW**"),
		comment("stranger", "**Review: CLEAR**"), // wrong author
		comment(QA, "**Verification: VERIFIED**"),
		comment(QA, "**Verification: REFUTED**"),
		comment(QA, "**Verification: NOT VERIFIED**\nStopped by: head moved, at abc"),
		comment(QA, "**Verification: NOT VERIFIED**\nStopped by: out of reach"),
		comment(QA, "**Verification: NOT VERIFIED**\nStopped by: change"),
		comment(QA, "**Verification: NOT VERIFIED**\nno reason"),
		comment(QA, "**Verification: NOT VERIFIED**"),
	}
	var kinds []string
	for _, a := range Artifacts(NewRoster(labPortfolio()), cs, ref) {
		kinds = append(kinds, a.Kind)
	}
	assert.Equal(t, []string{"report", "clear", "blocking", "human", "verified", "refuted", "nv-head-moved",
		"nv-out-of-reach", "nv-change", "nv-malformed", "nv-malformed"}, kinds)
}

func TestParseFiled(t *testing.T) {
	cases := map[string][]Filed{
		"Filed lab/aws-nuke#1 from Bob's report.": {{"aws-nuke", 1, "Bob's report"}},
		"Filed lab/aws-nuke#1 and lab/aws-nuke#2 from Mulder's verification.": {
			{"aws-nuke", 1, "Mulder's verification"}, {"aws-nuke", 2, "Mulder's verification"}},
		"Filed lab/aws-nuke#1 from X, lab/aws-nuke#2 from Y, and lab/libnuke#3 from Z.": {
			{"aws-nuke", 1, "X"}, {"aws-nuke", 2, "Y"}, {"libnuke", 3, "Z"}},
		"Filed lab/aws-nuke#9.": {{"aws-nuke", 9, ""}},
		"Nothing filed":         nil,
	}
	for in, want := range cases {
		assert.Equal(t, want, ParseFiled("lab", in), in)
	}
}

func TestGlobRe(t *testing.T) {
	yes := map[string][]string{
		".github/**":    {".github/workflows/a.yml", ".github/x"},
		"**/*.sh":       {"a.sh", "scripts/x/a.sh"},
		"Dockerfile*":   {"Dockerfile", "Dockerfile.dev"},
		".goreleaser*":  {".goreleaser.yml"},
		"go.mod":        {"go.mod"},
		"**/CLAUDE.md":  {"CLAUDE.md", "libs/x/CLAUDE.md"},
		"**/AGENTS.md":  {"AGENTS.md", "a/AGENTS.md"},
		"**/.claude/**": {".claude/settings.json", ".claude/skills/x/SKILL.md", "sub/.claude/agents/a.md"},
	}
	no := map[string][]string{
		"**/CLAUDE.md": {"CLAUDE.md.bak", "docs/NOTCLAUDE.md"},
		".github/**":   {"x/.github/a"},
		"**/*.sh":      {"a.shx"},
		"Dockerfile*":  {"build/Dockerfile"},
		"go.mod":       {"sub/go.mod", "go.mod.bak"},
	}
	for g, xs := range yes {
		for _, x := range xs {
			assert.True(t, GlobRe(g).MatchString(x), "%s should match %s", g, x)
		}
	}
	for g, xs := range no {
		for _, x := range xs {
			assert.False(t, GlobRe(g).MatchString(x), "%s should not match %s", g, x)
		}
	}
}

func TestRepoGlob(t *testing.T) {
	assert.True(t, repoGlob("lab/*", "lab/aws-nuke"))
	assert.False(t, repoGlob("lab/*", "alice/aws-nuke"))
	assert.True(t, repoGlob("lab/aws-nuke", "lab/aws-nuke"))
}

func TestWindow(t *testing.T) {
	loc := time.Local
	at := func(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, loc) }
	cases := []struct{ now, start, end time.Time }{
		{at(11, 15, 30), at(11, 7, 0), at(11, 14, 0)}, // day window
		{at(11, 7, 0), at(10, 14, 0), at(11, 7, 0)},   // exactly on the slot
		{at(11, 3, 0), at(10, 7, 0), at(10, 14, 0)},   // before 07:00: yesterday's day
		{at(11, 10, 0), at(10, 14, 0), at(11, 7, 0)},  // overnight
	}
	for _, c := range cases {
		s, e, err := Window(c.now, "", "")
		assert.NoError(t, err)
		assert.Equal(t, c.start, s, "start for %s", c.now)
		assert.Equal(t, c.end, e, "end for %s", c.now)
	}
	s, e, err := Window(at(11, 10, 0), "2026-12-11T07:00:00-07:00", "2026-12-11T14:00:00-07:00")
	assert.NoError(t, err)
	assert.Equal(t, 7*time.Hour, e.Sub(s))
}

func TestShellQuote(t *testing.T) {
	assert.Equal(t, "abc", shellQuote("abc"))
	assert.Equal(t, "''", shellQuote(""))
	assert.Equal(t, `'it'"'"'s here'`, shellQuote("it's here"))
}

func TestMatchTags(t *testing.T) {
	have := map[string]string{"persona": "bob", "item": "lab/x#1", "event": ""}
	assert.True(t, matchTags(have, []string{"persona", "item=lab/x#1"}))
	assert.False(t, matchTags(have, []string{"event"}))
	assert.False(t, matchTags(have, []string{"persona=khan"}))
}

func TestRoundHalfEven(t *testing.T) {
	assert.Equal(t, 2.0, roundHalfEven(2.5))
	assert.Equal(t, 4.0, roundHalfEven(3.5))
	assert.Equal(t, 3.0, roundHalfEven(2.51))
}

func TestFirstReason(t *testing.T) {
	assert.Equal(t, "Check 9: no", firstReason("**Not auto-merged** — x\n\nCheck 9: no"))
	assert.Equal(t, "no reason given", firstReason("**Not auto-merged**"))
}
