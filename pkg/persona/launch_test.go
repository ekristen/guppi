package persona

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLaunchCommandMatchesLaunchSh runs each compiled dist/<persona>/launch.sh with
// a fake discobox that records its arguments and directory, and compares them with
// LaunchCommand's. It needs a compiled configuration: GUPPI_PARITY_ROOT=<checkout>.
func TestLaunchCommandMatchesLaunchSh(t *testing.T) {
	root := os.Getenv("GUPPI_PARITY_ROOT")
	if root == "" {
		t.Skip("set GUPPI_PARITY_ROOT to a compiled configuration directory")
	}
	bin, rec := fakeDiscobox(t)

	cases := []struct {
		name    string
		persona string
		in      LaunchInput
		env     map[string]string
	}{
		{"bob implement", "bob", LaunchInput{Forge: "forgejo", Owner: "lab", Repo: "aws-nuke", Ref: "abc123",
			Prompt: "Event: implement it.", Item: "lab/aws-nuke#5", Stage: "implement"}, nil},
		{"garfield review", "garfield", LaunchInput{Forge: "forgejo", Owner: "lab", Repo: "aws-nuke", Ref: "abc123",
			Prompt: "Review it.", Item: "lab/aws-nuke#5", Stage: "review"}, nil},
		{"mulder qa", "mulder", LaunchInput{Forge: "forgejo", Owner: "lab", Repo: "aws-nuke", Ref: "abc123",
			Prompt: "Verify it.", Item: "lab/aws-nuke#5", Stage: "qa"}, nil},
		{"khan pm on opus", "khan", LaunchInput{Forge: "forgejo", Owner: "lab", Repo: "aws-nuke", Ref: "abc123",
			Prompt: "Plan it.", Item: "lab/aws-nuke#5", Stage: "pm", Event: "requested", Portfolio: "lab",
			Model: "claude-opus-5-5"}, nil},
		{"khan pm default model", "khan", LaunchInput{Forge: "forgejo", Owner: "lab", Repo: "aws-nuke", Ref: "abc123",
			Prompt: "Triage it.", Item: "lab/aws-nuke#5", Stage: "pm", Event: "triage", Portfolio: "lab"}, nil},
		{"bill research, no source", "bill", LaunchInput{Forge: "forgejo", Owner: "lab", Repo: "aws-nuke", Ref: "main",
			Prompt: "Research it.", Item: "lab/aws-nuke#5", Stage: "research", Issue: "5", NoSource: true,
			GitCredentials: "ask"}, nil},
		{"bob github default", "bob", LaunchInput{Owner: "ekristen", Repo: "aws-nuke"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { assertParity(t, root, bin, rec, c.persona, &c.in) })
	}
}

// fakeDiscobox is a directory with a discobox that records its arguments and
// directory in the file REC.
func fakeDiscobox(t *testing.T) (bin, rec string) {
	t.Helper()
	bin = t.TempDir()
	rec = filepath.Join(t.TempDir(), "args")
	fake := `#!/usr/bin/env bash
if [[ $1 == secret ]]; then printf 'BIND' >>"$REC.bind"; printf '\0%s' "$@" >>"$REC.bind"; exit 0; fi
{ printf '%s' "$PWD"; printf '\0%s' "$@"; printf '\0GIT_TERMINAL_PROMPT=%s' "${GIT_TERMINAL_PROMPT:-}"; } >"$REC"
echo '{"id":"sbx_fake0001"}'
`
	require.NoError(t, os.WriteFile(filepath.Join(bin, "discobox"), []byte(fake), 0o755)) //nolint:gosec // a script
	return bin, rec
}

// assertParity says ROOT's compiled launch.sh and LaunchCommand make the same
// discobox command for persona NAME's launch IN.
func assertParity(t *testing.T, root, bin, rec, name string, in *LaunchInput) {
	t.Helper()
	want := runScript(t, root, bin, rec, name, *in)
	got, err := LaunchCommand(root, filepath.Join(root, "dist"), name, *in)
	require.NoError(t, err)
	gotGTP := ""
	for _, e := range got.Env {
		if v, ok := strings.CutPrefix(e, "GIT_TERMINAL_PROMPT="); ok {
			gotGTP = v
		}
	}
	assert.Equal(t, want.dir, got.Dir, "directory")
	assert.Equal(t, want.args, got.Args, "arguments")
	assert.Equal(t, want.gtp, gotGTP, "GIT_TERMINAL_PROMPT")
	assert.Equal(t, want.signing, got.Signing, "signing key bound after")
}

// TestLaunchParityFixture is the parity test on the fixture configuration.
func TestLaunchParityFixture(t *testing.T) {
	fixture(t, nil)
	require.NoError(t, Compile(io.Discard, nil))
	root, err := filepath.Abs(".")
	require.NoError(t, err)
	bin, rec := fakeDiscobox(t)
	for name, c := range map[string]struct {
		persona string
		in      LaunchInput
	}{
		"bob lab, the default portfolio": {"bob", LaunchInput{Forge: "forgejo", Owner: "lab", Repo: "r", Ref: "abc",
			Prompt: "Do it.", Item: "lab/r#5", Stage: "implement"}},
		"khan private": {"khan", LaunchInput{Forge: "forgejo", Portfolio: "private", Owner: "initech", Repo: "r",
			Ref: "main", Prompt: "Triage.", Stage: "pm", Event: "triage"}},
		"khan lab": {"khan", LaunchInput{Forge: "forgejo", Portfolio: "lab", Owner: "lab", Repo: "r"}},
		"bill research": {"bill", LaunchInput{Forge: "forgejo", Portfolio: "lab", Owner: "lab", Repo: "r", Issue: "5",
			NoSource:       true,
			GitCredentials: "ask"}},
		"khan reply": {"khan", LaunchInput{Forge: "github", Owner: "someone", Repo: "r", Role: "github-reply",
			Issue: "7"}},
	} {
		t.Run(name, func(t *testing.T) { assertParity(t, root, bin, rec, c.persona, &c.in) })
	}
}

type scriptRun struct {
	dir     string
	args    []string
	gtp     string
	signing string
}

func runScript(t *testing.T, root, bin, rec, persona string, in LaunchInput) scriptRun {
	t.Helper()
	_ = os.Remove(rec)
	_ = os.Remove(rec + ".bind")
	args := []string{in.Owner, in.Repo}
	if in.Ref != "" {
		args = append(args, in.Ref)
	}
	if in.Prompt != "" {
		args = append(args, in.Prompt)
	}
	cmd := exec.Command(filepath.Join(root, "dist", persona, "launch.sh"), args...)
	env := []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "REC=" + rec,
		"USAGE_GATE=off", "CLAUDE_USAGE=/nonexistent"}
	set := func(k, v string) {
		if v != "" {
			env = append(env, k+"="+v)
		}
	}
	set("FORGE", in.Forge)
	set("ITEM", in.Item)
	set("STAGE", in.Stage)
	set("EVENT", in.Event)
	set("MODEL", in.Model)
	set("ROLE", in.Role)
	set("PORTFOLIO", in.Portfolio)
	set("ISSUE", in.Issue)
	set("GIT_CREDENTIALS", in.GitCredentials)
	if in.NoSource {
		env = append(env, "NO_SOURCE=1")
	}
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	b, err := os.ReadFile(rec)
	require.NoError(t, err)
	parts := strings.Split(string(b), "\x00")
	r := scriptRun{dir: parts[0], args: parts[1 : len(parts)-1]}
	r.gtp = strings.TrimPrefix(parts[len(parts)-1], "GIT_TERMINAL_PROMPT=")
	if bind, err := os.ReadFile(rec + ".bind"); err == nil {
		bp := strings.Split(string(bind), "\x00")
		// BIND secret bind SECRET BOX --as GIT_SIGNING_KEY --raw file
		if len(bp) > 3 {
			r.signing = bp[3]
		}
	}
	return r
}
