package persona

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/defaults"
)

// characters are the shipped characters' names, which no role persona's compiled
// output may carry.
var characters = regexp.MustCompile(`\b(Khan|Bill|Bob|Garfield|Mulder|Howard)\b`)

// shippedConfig writes a configuration of three portfolios (lab and private on a
// Forgejo, oss on GitHub) whose stages are STAGES (private's implement is
// PRIVATEDEV), with a placeholder identity for each persona staged, plus FILES.
// It returns the configuration's directory.
func shippedConfig(t *testing.T, stages map[string]string, privateDev string, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	write := func(p, c string) {
		full := filepath.Join(root, p)
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(c), 0o600))
	}
	var st strings.Builder
	st.WriteString("stages:\n")
	for _, s := range []string{"pm", "research", "repro", "implement", "review", "qa"} {
		st.WriteString("  " + s + ": {persona: " + stages[s] + "}\n")
	}
	write("forges/github.yaml", "kind: github\n")
	write("forges/myforge.yaml", "kind: forgejo\nhost: forge.example\n")
	write("usage.json", "{}\n")
	write("portfolios/defaults.yaml", "dispatcher: guppi\noperator: \"@op\"\n"+st.String()+`policy:
  human_reviewer: op
  trusted_code: [op]
  authorize: {trusted_authors: [op]}
  max_in_flight: 1
  protected_paths: [".github/**"]
  send_backs: {max_rounds: 3}
  merge: {enabled: false}
  public_replies: {enabled: false}
`)
	write("portfolios/lab.yaml", "extends: defaults.yaml\nforge: myforge\nowner: lab\ninbox: ops\npolicy:\n  mode: on\n")
	write("portfolios/oss.yaml", "extends: defaults.yaml\nforge: github\nowner: someone\ninbox: ops-oss\n"+
		"dispatcher_account: \"guppi-x[bot]\"\npolicy:\n  mode: shadow\n")
	write("portfolios/private.yaml", "extends: defaults.yaml\nforge: myforge\nowner: initech\ninbox: ops-initech\n"+
		"stages:\n  implement: {persona: "+privateDev+"}\npolicy:\n  mode: off\n")
	seen := map[string]bool{privateDev: true}
	for _, n := range stages {
		seen[n] = true
	}
	for n := range seen {
		if _, ok := files["personas/"+n+"/persona.yaml"]; ok {
			continue
		}
		write("personas/"+n+"/persona.yaml", "identity:\n  github: {account: \""+n+"-x[bot]\"}\n  forgejo: {}\n")
	}
	for p, c := range files {
		write(p, c)
	}
	return root
}

// buildShipped materializes ROOT over the shipped tree, compiles and checks it in
// a scratch directory that becomes the working directory.
func buildShipped(t *testing.T, root string) *Report {
	t.Helper()
	dst := t.TempDir()
	warnings, err := Materialize(root, dst, defaults.FS())
	require.NoError(t, err)
	t.Chdir(dst)
	require.NoError(t, Compile(io.Discard, nil))
	rep := Validate()
	rep.Warnings = append(warnings, rep.Warnings...)
	return rep
}

var roleStages = map[string]string{"pm": "pm", "research": "researcher", "repro": "qa", "implement": "developer",
	"review": "reviewer", "qa": "qa"}

var characterStages = map[string]string{"pm": "khan", "research": "bill", "repro": "mulder", "implement": "bob",
	"review": "garfield", "qa": "mulder"}

// distText is every file of dist/NAME, by path.
func distText(t *testing.T, name string) map[string]string {
	t.Helper()
	out := map[string]string{}
	require.NoError(t, filepath.WalkDir(filepath.Join("dist", name), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		out[p] = read(p)
		return nil
	}))
	return out
}

func TestShippedRolePersonas(t *testing.T) {
	rep := buildShipped(t, shippedConfig(t, roleStages, "developer", nil))
	assert.Empty(t, rep.Errors)
	assert.Empty(t, rep.Warnings, "no installation logins in shipped prose, nothing unbuilt")
	for _, name := range []string{"pm", "pm@github-reply", "researcher", "developer", "reviewer", "qa"} {
		files := distText(t, name)
		require.NotEmpty(t, files, name)
		for p, text := range files {
			assert.NotRegexp(t, characters, text, "%s names a character", p)
			assert.NotRegexp(t, placeholderRe, text, "%s has a placeholder left", p)
		}
	}
	assert.Contains(t, read("dist/qa/AGENTS.md"), "the reviewer's review came back CLEAR")
	assert.Contains(t, read("dist/reviewer/AGENTS.md"), "attack list addressed to QA")
	assert.Contains(t, read("dist/pm/AGENTS.md"), "# Persona: pm\n\nThe PM, product and project management.")
	assert.NoDirExists(t, "dist/khan", "only staged personas are built")
	assert.Contains(t, read("personas/pm/persona.yaml"), "role: github-pm", "the job's role fills the identity")
}

func TestShippedCharacters(t *testing.T) {
	rep := buildShipped(t, shippedConfig(t, characterStages, "bob", nil))
	assert.Empty(t, rep.Errors)
	assert.Empty(t, rep.Warnings)
	mulder := read("dist/mulder/AGENTS.md")
	assert.Contains(t, mulder, "You are Mulder: you refuse to accept a summary")
	assert.Contains(t, mulder, "Garfield's review came back CLEAR")
	assert.Contains(t, read("dist/garfield/AGENTS.md"), "attack list addressed to Mulder")
	assert.Contains(t, read("dist/khan/AGENTS.md"), "asking Bill one question")
	assert.Contains(t, read("dist/khan/skills/plan-issue/SKILL.md"), "Bill")
	assert.Contains(t, read("dist/khan@github-reply/AGENTS.md"), "You are Khan in a reply box")
	assert.NotContains(t, read("dist/khan/AGENTS.md"), "{{")
	assert.NoDirExists(t, "dist/pm", "a character's role persona isn't built unless staged")
}

func TestShippedMixedHolders(t *testing.T) {
	rep := buildShipped(t, shippedConfig(t, characterStages, "howard", map[string]string{
		"personas/howard/persona.yaml": "from: developer\ndescription: Howard.\nidentity:\n  forgejo: {}\n",
		"personas/howard/identity.md":  "# Howard\n\nYou are Howard. You do not hurry.\n",
		"personas/howard/local.md":     "LOCAL HOWARD for {{self}}\n",
	}))
	assert.Empty(t, rep.Errors)
	assert.Contains(t, read("dist/khan/skills/triage-issue/SKILL.md"), "opened by Bob (Howard in private)",
		"the PM holds every portfolio, whose developers differ")
	howard := read("dist/howard/AGENTS.md")
	assert.Contains(t, howard, "You are Howard. You do not hurry.", "his identity replaces the developer's")
	assert.Contains(t, howard, "# Rules — Howard", "the developer's rules, his name")
	assert.Contains(t, howard, "LOCAL HOWARD for Howard")
	assert.Contains(t, read("personas/howard/persona.yaml"), "deliver-issue", "the developer's settings")
}

func TestShippedLayering(t *testing.T) {
	root := shippedConfig(t, roleStages, "developer", map[string]string{
		"personas/reviewer/persona.yaml":           "model: claude-sonnet-5-5\nidentity:\n  github: {account: \"rev-x[bot]\"}\n  forgejo: {}\n",
		"personas/reviewer/soul.md":                "# Soul\n\nMINE. Failure mode to watch: none.\n",
		"personas/_shared/pipeline.local.md":       "PIPELINE ADDITION\n",
		"skills/review-pr/references/house.md":     "HOUSE RULES\n",
		"roles/README.md":                          "replaced\n",
		"personas/developer/role.md":               "OWN ROLE. You do not merge.\n",
		"personas/_shared/operator.local.md":       "The operator is @op.\n",
		"personas/unstaged/persona.yaml":           "description: x\n",
		"personas/_shared/nothing-here.local.md":   "x\n",
		"personas/reviewer/local@nothing.md":       "x\n",
		"personas/qa/local.md":                     "QA ADDITION\n",
		"personas/pm/persona.yaml":                 "identity:\n  github: {account: \"pm-x[bot]\"}\n  forgejo: {}\n",
		"personas/researcher/persona.yaml":         "identity:\n  github: {account: \"researcher-x[bot]\"}\n  forgejo: {}\n",
		"personas/developer/persona.yaml":          "identity:\n  github: {account: \"developer-x[bot]\"}\n  forgejo: {}\n",
		"personas/qa/persona.yaml":                 "identity:\n  github: {account: \"qa-x[bot]\"}\n  forgejo: {}\n",
		"personas/researcher/rules.md":             "# Rules\n\nAsk {{nobody}}.\n\n## Prohibited\n\n- x\n",
		"personas/_shared/found-bugs.local.md":     "",
		"personas/reviewer/identity.md":            "# The reviewer\n\nYou are {{self}}.\n",
		"skills/review-pr/references/ignored.json": "{}\n",
	})
	require.NoError(t, os.Remove(filepath.Join(root, "personas", "_shared", "found-bugs.local.md")))
	dst := t.TempDir()
	warnings, err := Materialize(root, dst, defaults.FS())
	require.NoError(t, err)
	assert.Contains(t, warnings, "personas/unstaged: holds no stage in any portfolio, so it isn't built")
	t.Chdir(dst)
	err = Compile(io.Discard, nil)
	require.Error(t, err)
	assert.ErrorContains(t, err, "researcher: personas/researcher/rules.md: unknown placeholder {{nobody}}")

	rev := read("dist/reviewer/AGENTS.md")
	assert.Contains(t, rev, "MINE.", "same path replaces")
	assert.NotContains(t, rev, "Observant and comparative", "the shipped soul is gone")
	assert.Contains(t, rev, "You are the reviewer.")
	assert.Contains(t, rev, "PIPELINE ADDITION", "a fragment's addition follows it")
	assert.Contains(t, read("dist/reviewer/claude-settings.json"), "claude-sonnet-5-5", "persona.yaml merges")
	assert.Contains(t, read("dist/reviewer/skills/review-pr/references/house.md"), "HOUSE RULES")
	assert.Contains(t, read("dist/reviewer/skills/review-pr/SKILL.md"), "name: review-pr", "the shipped skill stays")
	assert.Equal(t, "replaced\n", read("roles/README.md"))
	dev := read("dist/developer/AGENTS.md")
	assert.Contains(t, dev, "OWN ROLE.")
	assert.Contains(t, read("dist/qa/AGENTS.md"), "QA ADDITION")
	rep := Validate()
	assert.Contains(t, rep.Errors, "personas/reviewer/local@nothing.md: persona reviewer has no variant nothing to add to")
	assert.Contains(t, rep.Warnings,
		"personas/_shared/nothing-here.local.md: no personas/_shared/nothing-here.md, so no persona extends it")
}

func TestShippedFromChecked(t *testing.T) {
	for name, tc := range map[string]struct{ yaml, want string }{
		"two levels": {"from: garfield\n", "from: garfield, which is itself from reviewer; from: is one level"},
		"unshipped":  {"from: nobody\n", "from: nobody, which guppi doesn't ship"},
		"itself":     {"from: bob\n", "from: names itself"},
	} {
		t.Run(name, func(t *testing.T) {
			root := shippedConfig(t, characterStages, "bob", map[string]string{"personas/bob/persona.yaml": tc.yaml})
			_, err := Materialize(root, t.TempDir(), defaults.FS())
			assert.ErrorContains(t, err, tc.want)
		})
	}
	root := shippedConfig(t, characterStages, "nobody", nil)
	require.NoError(t, os.RemoveAll(filepath.Join(root, "personas", "nobody")))
	_, err := Materialize(root, t.TempDir(), defaults.FS())
	assert.ErrorContains(t, err, "personas/nobody: a portfolio stages it, and it is neither shipped")
	root = shippedConfig(t, characterStages, "bob", map[string]string{"local/bob.md": "x\n"})
	_, err = Materialize(root, t.TempDir(), defaults.FS())
	assert.ErrorContains(t, err, "local/ is no longer read")
}

// A configuration adds to a shipped skill, drops shipped skills, and brings its
// own, which guppi's house rules only warn about.
func TestShippedSkills(t *testing.T) {
	root := shippedConfig(t, roleStages, "developer", map[string]string{
		"skills/review-pr/SKILL.local.md": "## House\n\nREVIEW ADDITION\n",
		"skills/shipped.yaml": "keep: [gh, fj, review-pr, triage-issue, authorize-issue, plan-issue, " +
			"reply-issue, research-question, reproduce-issue, deliver-issue, verify-pr]\n",
		"skills/mine/SKILL.md": "---\nname: mine\ndescription: Mine, in my own shape.\n---\n\n# Mine\n",
		"personas/reviewer/persona.yaml": "skills: [gh, fj, review-pr, mine]\nidentity:\n  github: {account: \"reviewer-x[bot]\"}\n" +
			"  forgejo: {}\n",
	})
	rep := buildShipped(t, root)
	assert.Empty(t, rep.Errors)
	skill := read("dist/reviewer/skills/review-pr/SKILL.md")
	add, prohibited := strings.Index(skill, "REVIEW ADDITION"), strings.LastIndex(skill, "## Prohibited")
	require.True(t, add >= 0 && prohibited >= 0, "the addition is in the skill")
	assert.Less(t, add, prohibited, "ahead of the closing Prohibited section")
	assert.True(t, strings.HasSuffix(skill, "\n") && !strings.HasSuffix(skill, "\n\n"), "one final newline")
	assert.NoFileExists(t, "dist/reviewer/skills/review-pr/SKILL.local.md")
	assert.NoDirExists(t, "skills/community-review", "not kept")
	assert.NoFileExists(t, "skills/shipped.yaml", "the setting is no skill")
	assert.FileExists(t, "dist/reviewer/skills/mine/SKILL.md", "the configuration's own skill")
	assert.Contains(t, rep.Warnings, "skills/mine/SKILL.md: needs a '## Not this skill' section "+
		"(guppi's house rule, for its own skills)")
}

func TestShippedSkillsRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		files map[string]string
		want  string
	}{
		"unknown kept": {map[string]string{"skills/shipped.yaml": "keep: [gh, nothing]\n"},
			`skills/shipped.yaml: guppi ships no skill "nothing"`},
		"bad keep": {map[string]string{"skills/shipped.yaml": "keep: some\n"},
			"skills/shipped.yaml: keep is all, none, or a list of shipped skills"},
		"unknown key": {map[string]string{"skills/shipped.yaml": "kept: none\n"}, "field kept not found"},
		"addition to a dropped skill": {map[string]string{"skills/shipped.yaml": "keep: none\n",
			"skills/review-pr/SKILL.local.md": "x\n"}, "skills/review-pr/SKILL.local.md: no skill review-pr to add to"},
	} {
		t.Run(name, func(t *testing.T) {
			root := shippedConfig(t, roleStages, "developer", tc.files)
			_, err := Materialize(root, t.TempDir(), defaults.FS())
			assert.ErrorContains(t, err, tc.want)
		})
	}
	root := shippedConfig(t, roleStages, "developer", map[string]string{"skills/shipped.yaml": "keep: none\n"})
	dst := t.TempDir()
	_, err := Materialize(root, dst, defaults.FS())
	require.NoError(t, err)
	t.Chdir(dst)
	assert.ErrorContains(t, Compile(io.Discard, nil), `reviewer: skill "gh" not found`,
		"a persona's shipped skill is gone")
}
