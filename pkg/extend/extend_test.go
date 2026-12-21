package extend

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func write(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for p, c := range files {
		require.NoError(t, os.MkdirAll(filepath.Join(dir, filepath.Dir(p)), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, p), []byte(c), 0o600))
	}
	return dir
}

func decode(t *testing.T, n *yaml.Node) map[string]any {
	t.Helper()
	var m map[string]any
	require.NoError(t, n.Decode(&m))
	return m
}

func TestRead(t *testing.T) {
	dir := write(t, map[string]string{
		"base.yaml":       "notify: {matrix: {room: '#ops'}}\npolicy:\n  send_backs: {max_rounds: 3}\n  paths: [a, b]\n",
		"shared/mid.yaml": "extends: ../base.yaml\npolicy:\n  found_bugs: {max_depth: 1}\n",
		"oss.yaml":        "# mine\nname: oss\nextends: shared/mid.yaml\npolicy:\n  send_backs: {max_rounds: 2, extra: 1}\n  paths: [c]\n",
	})
	n, chain, err := Read(dir, filepath.Join(dir, "oss.yaml"))
	require.NoError(t, err)
	assert.Len(t, chain, 3)
	got := decode(t, n)
	assert.NotContains(t, got, "extends")
	assert.Equal(t, "oss", got["name"])
	assert.Equal(t, map[string]any{"matrix": map[string]any{"room": "#ops"}}, got["notify"], "a key only a base has")
	pol := got["policy"].(map[string]any)
	assert.Equal(t, map[string]any{"max_rounds": 2, "extra": 1}, pol["send_backs"], "mappings merge")
	assert.Equal(t, []any{"c"}, pol["paths"], "lists replace")
	assert.Equal(t, map[string]any{"max_depth": 1}, pol["found_bugs"], "through two bases")
	assert.Equal(t, "name", n.Content[0].Value, "own keys first")
	// Each File keeps its own node, unmerged.
	assert.NotContains(t, decode(t, chain[0].Node)["policy"], "found_bugs")

	bases, err := Bases(dir, []string{"oss.yaml"})
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"base.yaml": true, filepath.Join("shared", "mid.yaml"): true}, bases)
}

func TestReadRefuses(t *testing.T) {
	dir := write(t, map[string]string{
		"a.yaml":    "extends: b.yaml\n",
		"b.yaml":    "extends: a.yaml\n",
		"out.yaml":  "extends: ../elsewhere.yaml\n",
		"list.yaml": "extends: [a.yaml]\n",
	})
	_, _, err := Read(dir, filepath.Join(dir, "a.yaml"))
	assert.ErrorContains(t, err, "loops")
	_, _, err = Read(dir, filepath.Join(dir, "out.yaml"))
	assert.ErrorContains(t, err, "outside")
	_, _, err = Read(dir, filepath.Join(dir, "list.yaml"))
	assert.ErrorContains(t, err, "one file")
	_, _, err = Read(dir, filepath.Join(dir, "missing.yaml"))
	assert.Error(t, err)
}

func TestReadAppend(t *testing.T) {
	dir := write(t, map[string]string{
		"base.yaml": "policy:\n  protected_paths: [a, b]\n  bots: [x]\n  n: 1\n",
		"mid.yaml":  "extends: base.yaml\npolicy:\n  protected_paths+: [c]\n",
		"oss.yaml": "extends: mid.yaml\npolicy:\n  protected_paths+: [d]\n  bots: [y]\n  new+: [z]\n" +
			"  deeper:\n    list+: [q]\n",
	})
	n, _, err := Read(dir, filepath.Join(dir, "oss.yaml"))
	require.NoError(t, err)
	pol := decode(t, n)["policy"].(map[string]any)
	assert.Equal(t, []any{"a", "b", "c", "d"}, pol["protected_paths"], "appended through two files, in order")
	assert.Equal(t, []any{"y"}, pol["bots"], "a list without + still replaces")
	assert.Equal(t, []any{"z"}, pol["new"], "no base list: just this one")
	assert.Equal(t, map[string]any{"list": []any{"q"}}, pol["deeper"], "a mapping only this file has")
	assert.NotContains(t, pol, "protected_paths+")
	assert.Equal(t, 1, pol["n"])

	// The base itself may use +: over nothing, it is the whole list.
	n, _, err = Read(dir, filepath.Join(dir, "mid.yaml"))
	require.NoError(t, err)
	assert.Equal(t, []any{"a", "b", "c"}, decode(t, n)["policy"].(map[string]any)["protected_paths"])

	bad := write(t, map[string]string{
		"base.yaml":    "policy:\n  n: 1\n  l: [a]\n",
		"notlist.yaml": "extends: base.yaml\npolicy:\n  l+: b\n",
		"basenot.yaml": "extends: base.yaml\npolicy:\n  n+: [b]\n",
		"twice.yaml":   "extends: base.yaml\npolicy:\n  l: [b]\n  l+: [c]\n",
	})
	_, _, err = Read(bad, filepath.Join(bad, "notlist.yaml"))
	assert.ErrorContains(t, err, "its value is no list")
	assert.ErrorContains(t, err, "notlist.yaml")
	_, _, err = Read(bad, filepath.Join(bad, "basenot.yaml"))
	assert.ErrorContains(t, err, "which the base sets to no list")
	_, _, err = Read(bad, filepath.Join(bad, "twice.yaml"))
	assert.ErrorContains(t, err, "set twice")
}
