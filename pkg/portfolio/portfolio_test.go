package portfolio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const labYAML = `name: lab
forge: example
owner: lab
inbox: ops
dispatcher: guppi
policy: {mode: on}
stages:
  pm:        {persona: khan, role: forgejo-lab-pm}
  research:  {persona: bill}
  repro:     {persona: mulder}
  implement: {persona: bob}
  review:    {persona: garfield}
  qa:        {persona: mulder}
`

func persona(account, role string, alt ...string) string {
	s := "name: x\nidentity:\n  forgejo:\n    account: " + account + "\n    host: forge.example\n    role: " + role + "\n"
	if len(alt) > 0 {
		s += "    alt_roles: [" + strings.Join(alt, ", ") + "]\n"
	}
	return s
}

func writeRoot(t *testing.T, lab string, edit func(files map[string]string)) string {
	t.Helper()
	files := map[string]string{
		"portfolios/lab.yaml":              lab,
		"forges/example.yaml":              "name: example\nkind: forgejo\nhost: forge.example\n",
		"forges/github.yaml":               "name: github\nkind: github\nhost: github.com\n",
		"personas/khan/persona.yaml":       persona("khan", "forgejo-pm", "forgejo-lab-pm"),
		"personas/bill/persona.yaml":       persona("bill", "forgejo-research"),
		"personas/mulder/persona.yaml":     persona("mulder", "forgejo-review"),
		"personas/bob/persona.yaml":        persona("bob", "forgejo-lab-deliver"),
		"personas/garfield/persona.yaml":   persona("garfield", "forgejo-review"),
		"personas/merge-gate/persona.yaml": persona("merge-gate", "forgejo-lab-merge"),
		"personas/howard/persona.yaml":     persona("howard", "forgejo-deliver"),
		"personas/_shared/x.md":            "shared\n",
		"roles/forgejo-research.json": `{"routes": [{"hosts": ["forge.example"], "methods": ["GET"],
			"paths": ["/api/v1/repos/${owner}/${repo}/**"]}]}`,
		"roles/forgejo-review.json": `{"routes": [{"hosts": ["forge.example"], "methods": ["GET"],
			"paths": ["/${owner}/${repo}.git/info/refs"]}]}`,
		"roles/forgejo-lab-deliver.json": `{"routes": [{"hosts": ["forge.example"], "paths": ["/lab/${repo}.git/**"]}]}`,
		"roles/forgejo-lab-pm.json": `{"routes": [{"hosts": ["forge.example"], "methods": ["POST"],
			"paths": ["/lab/*/git-upload-pack"]}, {"hosts": ["elsewhere.example"], "paths": ["/lab/*/info/refs"]}]}`,
	}
	if edit != nil {
		edit(files)
	}
	root := t.TempDir()
	for p, c := range files {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(root, p)), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(root, p), []byte(c), 0o600))
	}
	return root
}

func TestLoad(t *testing.T) {
	p, err := Load(writeRoot(t, labYAML, nil), "lab")
	require.NoError(t, err)
	assert.Equal(t, "https://forge.example/api/v1", p.API())
	assert.Equal(t, "forgejo", p.Kind)
	assert.Equal(t, "forge.example", p.Host)
	assert.Equal(t, "bob", p.Who("implement"))
	assert.Equal(t, "forgejo-lab-pm", p.StageRole("pm"), "the stage's role")
	assert.Equal(t, "forgejo-review", p.StageRole("review"), "the identity's role")
	assert.Equal(t, "guppi", p.Who("merge"), "the merge is the dispatcher's")
	assert.True(t, p.Stages["qa"].HasCheckout(), "a role that GETs …/info/refs gets a checkout")
	assert.True(t, p.Stages["implement"].HasCheckout(), "so does one with every method under a git path")
	assert.False(t, p.Stages["research"].HasCheckout(), "an API read is no fetch")
	assert.False(t, p.Stages["pm"].HasCheckout(), "a POST to upload-pack, or a fetch on another host, is none")
	assert.Equal(t, "howard", p.Accounts["howard"], "every persona on the forge is an account, staged or not")

	p, err = Load(writeRoot(t, strings.Replace(labYAML, "name: lab\n", "", 1), nil), "lab")
	require.NoError(t, err, "name may be left out")
	assert.Equal(t, "lab", p.Name, "the name is the file's")

	p, err = Load(writeRoot(t, labYAML, func(f map[string]string) {
		f["personas/howard/persona.yaml"] = "identity:\n  forgejo: {host: forge.example, role: forgejo-deliver}\n"
	}), "lab")
	require.NoError(t, err)
	assert.Equal(t, "howard", p.Accounts["howard"], "a Forgejo identity's account defaults to the persona's name")
}

func TestLoadProblems(t *testing.T) {
	cases := []struct {
		name string
		lab  string
		edit func(map[string]string)
		want string
	}{
		{"name", strings.Replace(labYAML, "name: lab", "name: other", 1), nil, `name "other" does not match`},
		{"checkout", strings.Replace(labYAML, "{persona: bill}", "{persona: bill, checkout: false}", 1), nil,
			"stage research sets checkout, which is derived from its role now"},
		{"no identities on the forge", strings.Replace(labYAML, "forge: example", "forge: github", 1), nil,
			`persona "khan" has no github identity on github.com`},
		{"no such forge", strings.Replace(labYAML, "forge: example", "forge: nope", 1), nil, `forge "nope"`},
		{"no policy", strings.Replace(labYAML, "policy: {mode: on}\n", "", 1), nil, "needs a policy: block"},
		{"missing stage", strings.Replace(labYAML, "  research:  {persona: bill}\n", "", 1), nil,
			"stage research has no persona"},
		{"unknown stage", labYAML + "  deploy: {persona: bob}\n", nil, `stage "deploy" is not one of guppi's`},
		{"a merge persona", labYAML + "  merge: {persona: merge-gate, checkout: false}\n", nil,
			"the merge is guppi's own"},
		{"no identity", strings.Replace(labYAML, "persona: garfield", "persona: ghost", 1), nil,
			`persona "ghost" has no forgejo identity`},
		{"two personas, one login", labYAML, func(f map[string]string) {
			f["personas/bob/persona.yaml"] = persona("garfield", "forgejo-lab-deliver")
		}, "personas bob and garfield are both garfield on forge.example"},
		{"a login that is another's name", labYAML, func(f map[string]string) {
			f["personas/bob/persona.yaml"] = persona("mulder", "forgejo-lab-deliver")
			f["personas/mulder/persona.yaml"] = persona("fox", "forgejo-review")
		}, "mulder is persona bob's login on forge.example, and a name in the roster"},
		{"the dispatcher's login is a persona's", labYAML + "dispatcher_account: bob\n", nil,
			"the dispatcher's login bob is persona bob's"},
		{"role not held", strings.Replace(labYAML, "role: forgejo-lab-pm", "role: forgejo-deliver", 1), nil,
			"khan's forgejo identity has no role forgejo-deliver"},
		{"checkout disagrees", strings.Replace(labYAML, "{persona: mulder}\n  implement",
			"{persona: mulder, role: forgejo-research}\n  implement", 1),
			func(f map[string]string) {
				f["personas/mulder/persona.yaml"] = persona("mulder", "forgejo-review", "forgejo-research")
			}, "stages qa and repro are both mulder's but disagree on checkout"},
		{"unknown field", labYAML + "polcy: lab\n", nil, "field polcy not found"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Load(writeRoot(t, c.lab, c.edit), "lab")
			require.Error(t, err)
			assert.Contains(t, err.Error(), c.want)
		})
	}
}

func TestProblems(t *testing.T) {
	assert.Empty(t, Problems(t.TempDir()), "no portfolios, no problems")
	root := writeRoot(t, strings.Replace(labYAML, "inbox: ops", "inbox: \"\"", 1), nil)
	got := Problems(root)
	require.Len(t, got, 1)
	assert.Equal(t, `portfolios/lab.yaml: inbox "" must be an account or repository name`, got[0])
}

// A GitHub portfolio: the personas post as Apps, whose logins are not their names.
func TestGitHubLogins(t *testing.T) {
	gh := func(account, role string) string {
		return "name: x\nidentity:\n  github:\n    account: " + account + "\n    host: github.com\n    role: " + role + "\n"
	}
	root := writeRoot(t, strings.Replace(labYAML, "forge: example", "forge: github", 1)+
		"dispatcher_account: guppi-dev[bot]\n", func(f map[string]string) {
		for _, p := range []string{"khan", "bill", "mulder", "bob", "garfield", "merge-gate", "howard"} {
			f["personas/"+p+"/persona.yaml"] = gh(p+"-dev[bot]", "github-x")
		}
		f["portfolios/lab.yaml"] = strings.Replace(f["portfolios/lab.yaml"], "role: forgejo-lab-pm", "role: github-x", 1)
	})
	p, err := Load(root, "lab")
	require.NoError(t, err)
	assert.Equal(t, "github", p.Kind)
	assert.Equal(t, "https://api.github.com", p.API())
	assert.Equal(t, "bob-dev[bot]", p.Accounts["bob"])
	logins := p.Logins()
	assert.Equal(t, "bob", logins["bob-dev[bot]"])
	assert.Equal(t, "guppi", logins["guppi-dev[bot]"])
	assert.NotContains(t, logins, "guppi", "the dispatcher is known by its login")
	assert.Empty(t, p.Apps)
	assert.Equal(t, "guppi-dev[bot]", p.Login("guppi"))
	assert.Equal(t, "bob-dev[bot]", p.Login("bob"))
}

func TestGitHubApps(t *testing.T) {
	gh := func(account, app string) string {
		return "name: x\nidentity:\n  github:\n    account: " + account + "\n    host: github.com\n    role: github-x\n" + app
	}
	portfolioYAML := strings.Replace(labYAML, "forge: example", "forge: github", 1)
	write := func(extra string) string {
		return writeRoot(t, portfolioYAML+extra, func(f map[string]string) {
			for _, p := range []string{"khan", "bill", "mulder", "bob", "garfield", "merge-gate", "howard"} {
				f["personas/"+p+"/persona.yaml"] = gh(p+"-dev[bot]", "")
			}
			f["personas/bob/persona.yaml"] = gh("bob-dev[bot]", "    app: Iv23bob\n")
			f["portfolios/lab.yaml"] = strings.Replace(f["portfolios/lab.yaml"], "role: forgejo-lab-pm", "role: github-x", 1)
		})
	}
	p, err := Load(write("dispatcher_account: guppi-dev[bot]\ndispatcher_app: Iv23guppi\n"), "lab")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"bob": "Iv23bob", "guppi": "Iv23guppi"}, p.Apps)

	_, err = Load(write("dispatcher_app: Iv23guppi\n"), "lab")
	require.ErrorContains(t, err, "dispatcher_app needs dispatcher_account")
}

func TestProjects(t *testing.T) {
	lab := labYAML + `projects:
  billing:
    tracking: meta
    max_write: 2
    repos:
      meta: Tracking issues.
      api: The API.
`
	p, err := Load(writeRoot(t, lab, nil), "lab")
	require.NoError(t, err)
	require.Contains(t, p.Projects, "billing")
	pr := p.Projects["billing"]
	assert.Equal(t, "meta", pr.Tracking)
	assert.Equal(t, 2, pr.MaxWrite)
	assert.Equal(t, Repos{{Name: "meta", About: "Tracking issues."}, {Name: "api", About: "The API."}}, pr.Repos,
		"in the order written")

	_, err = Load(writeRoot(t, labYAML+"projects:\n  billing:\n    repos: [a, b]\n", nil), "lab")
	assert.ErrorContains(t, err, "repos is a mapping")
}

func TestExtends(t *testing.T) {
	base := "forge: example\ndispatcher: guppi\noperator: \"@op\"\nnotify: {}\npolicy:\n  max_in_flight: 2\nstages:\n" +
		labYAML[strings.Index(labYAML, "  pm:"):]
	lab := "name: lab\nextends: shared.yaml\nowner: lab\ninbox: ops\npolicy: {mode: on}\n"
	root := writeRoot(t, lab, func(f map[string]string) { f["portfolios/shared.yaml"] = base })
	p, err := Load(root, "lab")
	require.NoError(t, err)
	assert.Equal(t, "forge.example", p.Host, "the forge comes from the base")
	assert.Equal(t, "bob", p.Stages["implement"].Persona, "so do the stages")
	assert.NotNil(t, p.Notify)
	assert.Equal(t, "@op", p.Operator.Handle, "and the operator")
	names, err := Names(root)
	require.NoError(t, err)
	assert.Equal(t, []string{"lab"}, names, "a file another extends is no portfolio")

	for _, tc := range []struct{ base, lab, want string }{
		{"name: shared\n" + base, lab, "shared.yaml sets name"},
		{strings.Replace(base, "max_in_flight: 2", "mode: off", 1), lab, "shared.yaml sets policy.mode"},
		{strings.Replace(base, "max_in_flight: 2", "paused: true", 1), lab, "shared.yaml sets policy.paused"},
		{strings.Replace(base, "max_in_flight: 2", "mode: on", 1),
			strings.Replace(lab, "{mode: on}", "{max_in_flight: 1}", 1), "policy.mode must be set here"},
		{"polcy: {}\n" + base, lab, "polcy"},
	} {
		root := writeRoot(t, tc.lab, func(f map[string]string) { f["portfolios/shared.yaml"] = tc.base })
		_, err := Load(root, "lab")
		assert.ErrorContains(t, err, tc.want)
	}
}

func TestOperatorHandle(t *testing.T) {
	assert.Equal(t, "@org/maintainers", (&Portfolio{Operator: Operator{Handle: "@org/maintainers"}}).OperatorHandle("alice"))
	assert.Equal(t, "@alice", (&Portfolio{}).OperatorHandle("alice"))
	assert.Equal(t, "the operator", (&Portfolio{}).OperatorHandle(""))
	var none *Portfolio
	assert.Equal(t, "@alice", none.OperatorHandle("alice"))
}

func TestOperator(t *testing.T) {
	t.Run("the string form is a team of one, and human_reviewer still decides first", func(t *testing.T) {
		p := &Portfolio{Operator: Operator{Handle: "@alice"}}
		assert.Equal(t, []string{"alice"}, p.Approvers(""))
		assert.Equal(t, []string{"rev"}, p.Approvers("rev"))
		assert.Equal(t, []string{"alice"}, p.Reviewers(""))
		assert.True(t, p.IsApprover("", "alice"))
		assert.False(t, p.IsApprover("", "mallory"))
		assert.False(t, p.IsApprover("", ""))
	})
	t.Run("a team handle names no approver by itself", func(t *testing.T) {
		p := &Portfolio{Operator: Operator{Handle: "@org/maintainers"}}
		assert.Empty(t, p.Approvers(""))
	})
	t.Run("the mapping form", func(t *testing.T) {
		lab := labYAML + "operator: {name: Platform, handle: \"@org/platform\", approvers: [alice, bob], reviewers: [carol]}\n"
		p, err := Load(writeRoot(t, lab, nil), "lab")
		require.NoError(t, err)
		assert.Equal(t, "Platform", p.Operator.Name)
		assert.Equal(t, "@org/platform", p.OperatorHandle("x"))
		assert.Equal(t, []string{"alice", "bob"}, p.Approvers("ignored"))
		assert.Equal(t, []string{"carol"}, p.Reviewers("ignored"))
		assert.True(t, p.IsApprover("", "bob"))
	})
	t.Run("approvers are logins", func(t *testing.T) {
		lab := labYAML + "operator: {handle: \"@x\", approvers: [\"@alice\"]}\n"
		_, err := Load(writeRoot(t, lab, nil), "lab")
		assert.ErrorContains(t, err, "is not a login")
	})
}

func TestGrants(t *testing.T) {
	lab := labYAML + `repos:
  aws-nuke:
    grants:
      - stages: [implement, qa]
        secrets: {AWS_ACCESS_KEY_ID: aws-static}
        env: {AWS_REGION: us-east-1}
      - stages: [qa]
        env: {AWS_REGION: us-east-1, EXTRA: "1"}
`
	p, err := Load(writeRoot(t, lab, nil), "lab")
	require.NoError(t, err)
	sec, env := p.Grant("aws-nuke", "implement")
	assert.Equal(t, map[string]string{"AWS_ACCESS_KEY_ID": "aws-static"}, sec)
	assert.Equal(t, map[string]string{"AWS_REGION": "us-east-1"}, env)
	_, env = p.Grant("aws-nuke", "qa")
	assert.Equal(t, map[string]string{"AWS_REGION": "us-east-1", "EXTRA": "1"}, env, "grants for a stage add up")
	sec, env = p.Grant("aws-nuke", "review")
	assert.Nil(t, sec, "a stage the grant doesn't name gets nothing")
	assert.Nil(t, env)
	sec, _ = p.Grant("libnuke", "implement")
	assert.Nil(t, sec, "another repository gets nothing")

	cases := []struct{ name, grant, want string }{
		{"no stages", "{secrets: {AWS_ACCESS_KEY_ID: s}}", "names no stages"},
		{"nothing", "{stages: [qa]}", "grants nothing"},
		{"unknown stage", "{stages: [deploy], env: {A: b}}", `stage "deploy" is not one of guppi's`},
		{"merge", "{stages: [merge], env: {A: b}}", "the merge stage has no box"},
		{"bad variable", "{stages: [qa], env: {aws-region: x}}", "must be an environment variable name"},
		{"reserved", "{stages: [qa], env: {ANTHROPIC_MODEL: x}}", "set by every launch"},
		{"forge token", "{stages: [qa], secrets: {FORGEJO_TOKEN: x}}", "set by every launch"},
		{"bad secret", "{stages: [qa], secrets: {A: 'x:y'}}", "must be a discobox secret name"},
		{"both", "{stages: [qa], secrets: {A: s}, env: {A: b}}", "both a secret and env"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Load(writeRoot(t, labYAML+"repos:\n  aws-nuke:\n    grants:\n      - "+c.grant+"\n", nil), "lab")
			require.Error(t, err)
			assert.Contains(t, err.Error(), c.want)
		})
	}
	_, err = Load(writeRoot(t, labYAML+`repos:
  aws-nuke:
    grants:
      - {stages: [qa], env: {AWS_REGION: us-east-1}}
      - {stages: [qa, implement], env: {AWS_REGION: us-west-2}}
`, nil), "lab")
	assert.ErrorContains(t, err, "AWS_REGION for stage qa is env us-west-2 here and env us-east-1 in another grant")
}

func TestLoadNames(t *testing.T) {
	p, err := Load(writeRoot(t, labYAML, func(files map[string]string) {
		files["personas/khan/persona.yaml"] = "display_name: Picard\nfrom: khan\n" + persona("khan", "forgejo-pm", "forgejo-lab-pm")
	}), "lab")
	require.NoError(t, err)
	assert.Equal(t, PersonaName{Display: "Picard", From: "khan"}, p.Names["khan"])
	assert.Equal(t, PersonaName{}, p.Names["bob"])
	_, ok := p.Names["bob"]
	assert.True(t, ok, "every persona is named, set or not")
}
