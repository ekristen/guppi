package persona

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLaunchCommandConfigTag(t *testing.T) {
	root := writeCache(t, map[string]string{
		"personas/bob/persona.yaml": "name: bob\n",
	})
	dist := writeCache(t, map[string]string{"bob/skills/persona/SKILL.md": "x"})
	in := LaunchInput{Forge: "none", Owner: "lab", Repo: "aws-nuke", Config: "0123456789ab-dirty"}
	l, err := LaunchCommand(root, dist, "bob", in)
	require.NoError(t, err)
	assert.Contains(t, l.Args, "config=0123456789ab-dirty")

	in.Config = "abc,policy=x"
	_, err = LaunchCommand(root, dist, "bob", in)
	assert.Error(t, err)
}

func TestLaunchCommandGrants(t *testing.T) {
	root := writeCache(t, map[string]string{
		"personas.yaml":             "roles_dir: roles\n",
		"personas/bob/persona.yaml": "name: bob\n",
	})
	dist := writeCache(t, map[string]string{"bob/skills/persona/SKILL.md": "x"})
	in := LaunchInput{Forge: "none", Owner: "lab", Repo: "aws-nuke",
		Secrets: map[string]string{"AWS_ACCESS_KEY_ID": "aws-static"},
		Env:     map[string]string{"AWS_REGION": "us-east-1"}}
	l, err := LaunchCommand(root, dist, "bob", in)
	require.NoError(t, err)
	args := strings.Join(l.Args, " ")
	assert.Contains(t, args, "--bind aws-static:AWS_ACCESS_KEY_ID")
	assert.Contains(t, args, "-e AWS_REGION=us-east-1")

	in.Secrets = map[string]string{"AWS_ACCESS_KEY_ID": "x,policy=y"}
	_, err = LaunchCommand(root, dist, "bob", in)
	assert.Error(t, err, "a secret name can't carry binding options")
}
