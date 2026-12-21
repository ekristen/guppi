package setupgh

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/starter"
)

func TestWriteBack(t *testing.T) {
	root := t.TempDir()
	_, err := starter.Write(root, starter.Starter{Owner: "acme", Operator: "alice"}, "")
	require.NoError(t, err)
	id := Identity{Login: "developer-acme[bot]", ClientID: "Iv23abc", AppID: 42, Name: "developer-acme",
		Email: "7+developer-acme[bot]@users.noreply.github.com"}
	require.NoError(t, WritePersona(root, "developer", id))
	got, _ := os.ReadFile(filepath.Join(root, "personas/developer/persona.yaml"))
	t.Log(string(got))
	assert.Contains(t, string(got), `account: "developer-acme[bot]" # App developer-acme (id 42), made by guppi setup github`)
	assert.Contains(t, string(got), `app: "Iv23abc"`)
	assert.Contains(t, string(got), `email: "7+developer-acme[bot]@users.noreply.github.com"`)
	assert.Contains(t, string(got), "# Written by guppi config init --starter", "comments stay")

	require.NoError(t, WritePersona(root, "newone", id), "a persona without a file gets one")

	d := Identity{Login: "guppi-acme[bot]", ClientID: "Iv23g", AppID: 9, Name: "guppi-acme"}
	require.NoError(t, WriteDispatcher(root, "oss", d))
	require.NoError(t, WriteDispatcher(root, "oss", d), "again: replaced, not repeated")
	pf, _ := os.ReadFile(filepath.Join(root, "portfolios/oss.yaml"))
	t.Log(string(pf))
	assert.Contains(t, string(pf), "dispatcher: guppi\ndispatcher_account: \"guppi-acme[bot]\"")
	assert.NotContains(t, string(pf), "# dispatcher_account")
	assert.Equal(t, 1, countOf(string(pf), "dispatcher_app:"))

	p, err := WriteKey(root, "guppi-acme", "KEY")
	require.NoError(t, err)
	fi, _ := os.Stat(p)
	assert.Equal(t, os.FileMode(0o600), fi.Mode().Perm())
	_, err = WriteKey(root, "guppi-acme", "OTHER")
	assert.Error(t, err, "never replaces a key")
}

func countOf(s, sub string) int {
	n := 0
	for i := 0; ; {
		j := indexFrom(s, sub, i)
		if j < 0 {
			return n
		}
		n++
		i = j + len(sub)
	}
}

func indexFrom(s, sub string, i int) int {
	for k := i; k+len(sub) <= len(s); k++ {
		if s[k:k+len(sub)] == sub {
			return k
		}
	}
	return -1
}
