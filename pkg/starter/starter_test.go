package starter

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/defaults"
	"github.com/ekristen/guppi/pkg/persona"
)

// build writes S into a fresh configuration, then compiles and checks it over the
// shipped tree, as `guppi config check` does. It returns the check's report.
func build(t *testing.T, s Starter) *persona.Report {
	t.Helper()
	root := t.TempDir()
	_, err := Write(root, s, "dist/\n")
	require.NoError(t, err)
	dst := t.TempDir()
	warnings, err := persona.Materialize(root, dst, defaults.FS())
	require.NoError(t, err)
	t.Chdir(dst)
	require.NoError(t, persona.Compile(io.Discard, nil))
	rep := persona.Validate()
	rep.Warnings = append(warnings, rep.Warnings...)
	return rep
}

func TestStarterGitHub(t *testing.T) {
	rep := build(t, Starter{Owner: "acme", Operator: "alice", Voice: "Be brief. Lead with the answer.\r\n"})
	assert.Empty(t, rep.Errors)
	assert.Empty(t, rep.Warnings)
	pf, err := os.ReadFile("portfolios/oss.yaml")
	require.NoError(t, err)
	assert.Contains(t, string(pf), "approvers: [alice]")
	assert.Contains(t, string(pf), "implement: {persona: developer}")
	agents, err := os.ReadFile(filepath.Join("dist", "developer", "AGENTS.md"))
	require.NoError(t, err)
	assert.Contains(t, string(agents), "operator @alice, approvers `alice`")
	assert.Contains(t, string(agents), "The operator is @alice. Approvers: alice.")
	assert.Contains(t, string(agents), "Be brief. Lead with the answer.")
}

func TestStarterTeamOnForgejo(t *testing.T) {
	rep := build(t, Starter{Forge: "https://forge.example.com/", Owner: "platform", Operator: "@platform/leads",
		Name: "Platform team", Approvers: []string{"alice, carol"}, Characters: true})
	_ = rep
	assert.Empty(t, rep.Errors)
	assert.Empty(t, rep.Warnings)
	assert.NoDirExists(t, "dist/khan@github-reply", "no GitHub identity, no GitHub reply variant")
	pf, err := os.ReadFile("portfolios/lab.yaml")
	require.NoError(t, err)
	assert.Contains(t, string(pf), "forge: forge\n")
	assert.Contains(t, string(pf), `handle: "@platform/leads"`)
	assert.Contains(t, string(pf), "approvers: [alice, carol]")
	assert.Contains(t, string(pf), "implement: {persona: bob}")
}

func TestStarterRefuses(t *testing.T) {
	for want, s := range map[string]Starter{
		"owner: ":          {Operator: "alice"},
		"approvers: ":      {Owner: "acme", Operator: "@acme/team"},
		"is not a login":   {Owner: "acme", Operator: "alice", Approvers: []string{"a b"}},
		"forge \"not a ho": {Owner: "acme", Operator: "alice", Forge: "not a host"},
	} {
		err := s.Normalize()
		require.Error(t, err, want)
		assert.Contains(t, err.Error(), strings.TrimSpace(want))
	}
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "portfolios"), 0o755))
	_, err := Write(dir, Starter{Owner: "acme", Operator: "alice"}, "")
	assert.ErrorContains(t, err, "already has portfolios")
}

// Every cast, and a custom one, compiles and checks clean, and prose names the
// characters.
func TestStarterCasts(t *testing.T) {
	for _, c := range append(Casts, Cast{ID: "custom"}) {
		t.Run(c.ID, func(t *testing.T) {
			s := Starter{Owner: "acme", Operator: "alice", Cast: c.ID}
			if c.ID == "custom" {
				s.Names = map[string]string{"pm": "Ada", "researcher": "grace", "qa": "linus", "developer": "ken",
					"reviewer": "barbara"}
			}
			rep := build(t, s)
			assert.Empty(t, rep.Errors)
			assert.Empty(t, rep.Warnings)
			dev := "bob"
			if c.ID == "custom" {
				dev = "ken"
			} else {
				dev = c.Members[3].Name
			}
			agents, err := os.ReadFile(filepath.Join("dist", dev, "AGENTS.md"))
			require.NoError(t, err)
			if c.ID != "bobiverse" {
				assert.Contains(t, string(agents), "You are "+display(dev)+":")
			}
		})
	}
}

func TestCastRefuses(t *testing.T) {
	s := Starter{Owner: "acme", Operator: "alice", Cast: "custom", Names: map[string]string{"pm": "bob", "researcher": "x",
		"qa": "x", "developer": "a b"}}
	err := s.Normalize()
	require.Error(t, err)
	for _, want := range []string{`"bob" is one guppi ships`, `"x" twice`, `"a b"`, "a name for the reviewer"} {
		assert.Contains(t, err.Error(), want)
	}
	assert.ErrorContains(t, (&Starter{Owner: "a", Operator: "b", Cast: "nope"}).Normalize(), "cast \"nope\"")
}

func TestStarterPolicies(t *testing.T) {
	for _, pre := range Presets {
		for _, in := range []string{"label", "trusted", "all"} {
			t.Run(pre+"/"+in, func(t *testing.T) {
				s := Starter{Owner: "acme", Operator: "alice", Policy: Policy{Preset: pre, Intake: in, IntakeSince: "2026-12-18",
					MaxInFlight: 3, MergeMethod: "rebase", TrustedAuthors: []string{"carol"}}}
				rep := build(t, s)
				assert.Empty(t, rep.Errors)
				assert.Empty(t, rep.Warnings)
				pf, err := os.ReadFile("portfolios/oss.yaml")
				require.NoError(t, err)
				y := string(pf)
				assert.Contains(t, y, "max_in_flight: 3")
				assert.Contains(t, y, "trusted_authors: [carol]")
				switch pre {
				case Careful:
					assert.Contains(t, y, "mode: off")
					assert.Contains(t, y, "merge: {enabled: false, method: rebase}")
				case Trusted:
					assert.Contains(t, y, "mode: on")
					assert.Contains(t, y, "merge: {enabled: false")
				case HandsOff:
					assert.Contains(t, y, "mode: on")
					assert.Contains(t, y, "merge: {enabled: true, method: rebase, require_checks: true, authors: [developer]}")
					assert.Contains(t, y, "public_replies: {enabled: true, templates: [reproduced, need-info, fixed]}")
				}
				if in == "all" {
					assert.Contains(t, y, `intake: {mode: all, since: "2026-12-18", max_per_day: 10}`)
				}
			})
		}
	}
	s := Starter{Owner: "acme", Operator: "alice", Policy: Policy{Preset: "yolo", Intake: "x", MaxInFlight: 99,
		MergeMethod: "ff", IntakeSince: "soon"}}
	err := s.Normalize()
	require.Error(t, err)
	for _, want := range []string{`policy "yolo"`, `intake "x"`, "max in flight 99", `merge method "ff"`, `since "soon"`} {
		assert.Contains(t, err.Error(), want)
	}
	s = Starter{Owner: "acme", Operator: "alice", Policy: Policy{Protected: []string{}}}
	require.NoError(t, s.Normalize())
	assert.Contains(t, s.Files()["portfolios/oss.yaml"], "protected_paths: []")
}

func TestStarterKinds(t *testing.T) {
	rep := build(t, Starter{Owner: "acme", Operator: "alice", Policy: Policy{CommunitySince: "2026-12-21"}})
	assert.Empty(t, rep.Errors)
	pf, err := os.ReadFile("portfolios/oss.yaml")
	require.NoError(t, err)
	assert.Contains(t, string(pf),
		`community: {mode: auto, since: "2026-12-21", ignore: ["renovate[bot]", "dependabot[bot]"]}`, "public is the default")

	rep = build(t, Starter{Kind: "Private", Owner: "acme", Operator: "alice", Policy: Policy{Preset: HandsOff}})
	assert.Empty(t, rep.Errors, "hands-off in a portfolio named private still passes the check")
	assert.Empty(t, rep.Warnings)
	pf, err = os.ReadFile("portfolios/private.yaml")
	require.NoError(t, err, "a private kind suggests private")
	y := string(pf)
	assert.Contains(t, y, "community: {mode: requested}")
	assert.Contains(t, y, "merge: {enabled: false")
	assert.Contains(t, y, "public_replies: {enabled: false}")

	rep = build(t, Starter{Kind: Private, Portfolio: "work", Owner: "acme", Operator: "alice",
		Policy: Policy{Preset: HandsOff, Community: "auto", CommunitySince: "2026-12-21", CommunityIgnore: []string{"bot-x[bot]"}}})
	assert.Empty(t, rep.Errors)
	pf, err = os.ReadFile("portfolios/work.yaml")
	require.NoError(t, err, "the name is only a suggestion")
	y = string(pf)
	assert.Contains(t, y, `community: {mode: auto, since: "2026-12-21", ignore: ["bot-x[bot]"]}`, "every default can change")
	assert.Contains(t, y, "merge: {enabled: true")
	assert.Contains(t, y, "public_replies: {enabled: false}", "a private kind never replies")

	s := Starter{Kind: "secret", Owner: "acme", Operator: "alice", Policy: Policy{Community: "always",
		CommunitySince: "later", CommunityIgnore: []string{"not a login"}}}
	err = s.Normalize()
	require.Error(t, err)
	for _, want := range []string{`kind "secret"`, `community "always"`, `community since "later"`, `ignore "not a login"`} {
		assert.Contains(t, err.Error(), want)
	}
}
