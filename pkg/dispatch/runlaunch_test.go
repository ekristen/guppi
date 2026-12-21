package dispatch

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/persona"
	"github.com/ekristen/guppi/pkg/portfolio"
)

// launchRunner is discobox for a launch: ls is empty, run returns a box, and every
// call is recorded with the directory it ran in.
type launchRunner struct {
	calls   []string
	dirs    []string
	env     [][]string
	bindErr error
}

func (r *launchRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	return r.RunIn(ctx, "", nil, args...)
}

func (r *launchRunner) RunIn(_ context.Context, dir string, env []string, args ...string) ([]byte, error) {
	if len(args) > 0 && args[0] == "ls" {
		return []byte(`{"sandboxes":[]}`), nil
	}
	if len(args) > 1 && args[0] == "admin" && args[1] == "audit" {
		return []byte(`{"exchanges":[]}`), nil // no reading yet: the gate lets the launch through
	}
	r.calls = append(r.calls, strings.Join(args, " "))
	r.dirs = append(r.dirs, dir)
	r.env = append(r.env, env)
	switch args[0] {
	case "run":
		return []byte(`{"id":"sbx_new0001","name":"x"}`), nil
	case "secret":
		return nil, r.bindErr
	case "rm":
		return nil, nil
	}
	return nil, fmt.Errorf("unexpected discobox %v", args)
}

// writePersona is a compiled persona bob with a signing key and a repo-parameterized
// role: its configuration in the installed build's snapshot, its skills in dist/,
// and the usage budget, which is read live, in the configuration.
func writePersona(t *testing.T) {
	t.Helper()
	files := map[string]string{
		"personas/bob/persona.yaml": `name: bob
harness: claude-code
model: claude-sonnet-5-5
identity:
  forgejo:
    account: bob
    host: forge.example
    secret: bob-forgejo
    env: FORGEJO_TOKEN
    role: forgejo-deliver
    signing_key: bob-ssh-signing
`,
	}
	for p, c := range files {
		delete(files, p)
		files[filepath.Join(config.SnapshotDir(), p)] = c
	}
	files[filepath.Join(config.DistDir(), "bob", "roles", "lab", "forgejo-deliver.json")] = `{"parameters":{"repo":{}},"routes":[]}`
	files[filepath.Join(config.DistDir(), "bob", "portfolios.json")] = `{"lab":{"forge":"forgejo","owner":"lab"}}`
	files[filepath.Join(config.Root(), "usage.json")] = "{}\n"
	files[filepath.Join(config.DistDir(), "bob/skills/persona/SKILL.md")] = "x"
	files[filepath.Join(config.CacheDir(), persona.BuildFile)] = `{"commit":"0123456789abcdef","dirty":true}`
	for full, c := range files {
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o700))
		require.NoError(t, os.WriteFile(full, []byte(c), 0o600))
	}
}

func TestRunLaunch(t *testing.T) {
	ctx := context.Background()
	in := persona.LaunchInput{Forge: "forgejo", Owner: "lab", Repo: "aws-nuke", Ref: "abc", Prompt: "Do it.",
		Item: "lab/aws-nuke#5", Stage: "implement"}

	t.Run("runs discobox from the persona's dist and binds the signing key", func(t *testing.T) {
		d := setupFound(t, &foundForge{})
		r := &launchRunner{}
		d.D.R = r
		writePersona(t)
		box, err := d.runLaunch(ctx, "bob", in)
		require.NoError(t, err)
		assert.Equal(t, "sbx_new0001", box)
		require.Len(t, r.calls, 2)
		assert.Contains(t, r.calls[0], "--bind bob-forgejo:FORGEJO_TOKEN,policy=roles/lab/forgejo-deliver.json,repo=aws-nuke")
		assert.Contains(t, r.calls[0], "--tag item=lab/aws-nuke#5")
		assert.Contains(t, r.calls[0], "--tag config=0123456789ab-dirty", "tagged with the build it runs")
		assert.Contains(t, r.calls[0], "https://forge.example/lab/aws-nuke.git@abc")
		assert.Equal(t, filepath.Join(config.DistDir(), "bob"), r.dirs[0])
		assert.Equal(t, []string{"GIT_TERMINAL_PROMPT=0"}, r.env[0])
		assert.Equal(t, "secret bind bob-ssh-signing sbx_new0001 --as GIT_SIGNING_KEY --raw file", r.calls[1])
	})

	t.Run("the repository's grant for the stage is bound, and no other stage's", func(t *testing.T) {
		d := setupFound(t, &foundForge{})
		r := &launchRunner{}
		d.D.R = r
		writePersona(t)
		d.P.Repos = map[string]portfolio.RepoSettings{"aws-nuke": {Grants: []portfolio.Grant{{
			Stages:  []string{"implement"},
			Secrets: map[string]string{"AWS_ACCESS_KEY_ID": "aws-static"},
			Env:     map[string]string{"AWS_REGION": "us-east-1"},
		}}}}
		_, err := d.runLaunch(ctx, "bob", in)
		require.NoError(t, err)
		assert.Contains(t, r.calls[0], "--bind aws-static:AWS_ACCESS_KEY_ID")
		assert.Contains(t, r.calls[0], "-e AWS_REGION=us-east-1")
		assert.Contains(t, r.calls[0], "This box holds the repository's grants for this stage: AWS_ACCESS_KEY_ID")

		review := in
		review.Stage = "review"
		_, err = d.runLaunch(ctx, "bob", review)
		require.NoError(t, err)
		assert.NotContains(t, r.calls[len(r.calls)-2], "aws-static")
		assert.NotContains(t, r.calls[len(r.calls)-2], "grants for this stage")
	})

	t.Run("a failed signing bind archives the box", func(t *testing.T) {
		d := setupFound(t, &foundForge{})
		r := &launchRunner{bindErr: fmt.Errorf("no raw")}
		d.D.R = r
		writePersona(t)
		_, err := d.runLaunch(ctx, "bob", in)
		require.Error(t, err)
		assert.Equal(t, "rm sbx_new0001", r.calls[len(r.calls)-1])
	})

	t.Run("a cache without a build record launches untagged", func(t *testing.T) {
		d := setupFound(t, &foundForge{})
		r := &launchRunner{}
		d.D.R = r
		writePersona(t)
		require.NoError(t, os.Remove(filepath.Join(config.CacheDir(), persona.BuildFile)))
		_, err := d.runLaunch(ctx, "bob", in)
		require.NoError(t, err)
		assert.NotContains(t, r.calls[0], "config=")
	})

	t.Run("a bad input launches nothing", func(t *testing.T) {
		d := setupFound(t, &foundForge{})
		r := &launchRunner{}
		d.D.R = r
		writePersona(t)
		bad := in
		bad.Model = "claude-opus-5-5" // bob has no event_models
		_, err := d.runLaunch(ctx, "bob", bad)
		require.Error(t, err)
		assert.Empty(t, r.calls)
	})
}

// With private notes on, the item's first launch opens its run record in the
// inbox as the notes, binds it to the role, and names it in the prompt; the next
// launch on the item reuses it.
func TestRunLaunchPrivateNotes(t *testing.T) {
	ctx := context.Background()
	f := &foundForge{}
	d := setupFound(t, f)
	d.P.PrivateNotes = true
	r := &launchRunner{}
	d.D.R = r
	writePersona(t)
	role := filepath.Join(config.DistDir(), "bob", "roles", "lab", "forgejo-deliver.json")
	require.NoError(t, os.WriteFile(role, []byte(`{"parameters":{"repo":{},"inbox":{},"notes":{}},"routes":[]}`), 0o600))
	in := persona.LaunchInput{Forge: "forgejo", Owner: "lab", Repo: "aws-nuke", Ref: "abc", Prompt: "Do it.",
		Item: "lab/aws-nuke#5", Stage: "implement"}

	_, err := d.runLaunch(ctx, "bob", in)
	require.NoError(t, err)
	assert.Equal(t, []string{"create Run record: lab/aws-nuke#5"}, f.writes)
	require.Len(t, f.inbox, 1)
	assert.True(t, isNotes(&f.inbox[0]))
	assert.Contains(t, r.calls[0], "policy=roles/lab/forgejo-deliver.json,inbox=ops,notes=900,repo=aws-nuke")
	assert.Contains(t, r.calls[0], "Private notes for this item: lab/ops#900, only for something broken or sensitive")

	_, err = d.runLaunch(ctx, "bob", in)
	require.NoError(t, err)
	assert.Len(t, f.inbox, 1, "one notes issue per item")
}

// Khan's launches open no notes: he triages and parks most items.
func TestRunLaunchNoNotesForKhan(t *testing.T) {
	f := &foundForge{}
	d := setupFound(t, f)
	d.P.PrivateNotes = true
	d.D.R = &launchRunner{}
	writePersona(t)
	d.Who.PM = "bob" // the persona writePersona compiles, standing in as the PM
	_, err := d.runLaunch(context.Background(), "bob", persona.LaunchInput{Forge: "forgejo", Owner: "lab",
		Repo: "aws-nuke", Ref: "abc", Prompt: "Triage it.", Item: "lab/aws-nuke#5", Stage: "pm"})
	require.NoError(t, err)
	assert.Empty(t, f.inbox)
	assert.Empty(t, f.writes)
}
