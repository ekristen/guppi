package forge

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeForges(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, Dir), 0o700))
	for name, c := range files {
		require.NoError(t, os.WriteFile(filepath.Join(root, Dir, name), []byte(c), 0o600))
	}
	return root
}

func TestLoad(t *testing.T) {
	root := writeForges(t, map[string]string{
		"github.yaml":  "kind: github\n",
		"myforge.yaml": "kind: forgejo\nhost: myforge.example\n",
		"ghe.yaml":     "name: ghe\nkind: github\nhost: ghe.example\napi_host: ghe.example\n",
	})
	gh, err := Load(root, "github")
	require.NoError(t, err)
	assert.Equal(t, "github", gh.Name, "the name is the file's")
	assert.Equal(t, "github.com", gh.Host, "a github forge's host defaults to github.com")
	assert.Equal(t, "api.github.com", gh.APIHost, "GitHub's API host is api.<host>")
	assert.Equal(t, "https://api.github.com", gh.API())
	assert.Equal(t, "PUT", gh.MergeMethod())
	fj, err := Load(root, "myforge")
	require.NoError(t, err)
	assert.Equal(t, "myforge.example", fj.APIHost, "Forgejo's API is on its host")
	assert.Equal(t, "https://myforge.example/api/v1", fj.API())
	assert.Equal(t, "POST", fj.MergeMethod())
	ghe, err := Load(root, "ghe")
	require.NoError(t, err)
	assert.Equal(t, "ghe.example", ghe.APIHost, "an explicit api_host")
	assert.Equal(t, "https://ghe.example/api/v3", ghe.API(), "GitHub Enterprise Server's API")

	all, problems := All(root)
	assert.Empty(t, problems)
	require.Len(t, all, 3)
	assert.Equal(t, []string{"ghe", "github", "myforge"}, []string{all[0].Name, all[1].Name, all[2].Name})
	assert.Equal(t, fj, ByHost(all, "forgejo", "myforge.example"))
	assert.Nil(t, ByHost(all, "github", "myforge.example"), "the kind must match too")
}

func TestProblems(t *testing.T) {
	root := writeForges(t, map[string]string{
		"a.yaml": "name: b\nkind: gitlab\nhost: https://a.example\n",
		"c.yaml": "name: c\nkind: forgejo\nhost: c.example\n",
		"d.yaml": "name: d\nkind: forgejo\nhost: c.example\n",
		"e.yaml": "name: e\nkind: forgejo\nhost: e.example\nport: 22\n",
		"f.yaml": "kind: forgejo\n",
		"notes":  "not a forge",
	})
	all, problems := All(root)
	require.Len(t, all, 1)
	assert.Equal(t, "c", all[0].Name)
	assert.ElementsMatch(t, []string{
		`forges/a.yaml: name "b" does not match the file name`,
		`forges/a.yaml: kind "gitlab" is not one of github, forgejo`,
		`forges/a.yaml: host "https://a.example" must be a host name`,
		"forges/d.yaml: host c.example is forge c's too",
		"forges/e.yaml: yaml: unmarshal errors:\n  line 4: field port not found in type forge.Forge",
		`forges/f.yaml: host "" must be a host name`,
	}, problems)
	_, problems = All(t.TempDir())
	assert.Empty(t, problems, "no forges/, no problems")
}

func TestIdentityDefaults(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) {
		if err := os.MkdirAll(filepath.Join(root, Dir), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, Dir, name+".yaml"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("github", "name: github\nkind: github\nhost: github.com\n")
	write("myforge", "name: myforge\nkind: forgejo\nhost: forge.example\n")
	if h, err := DefaultHost(root, "forgejo"); err != nil || h != "forge.example" {
		t.Fatalf("DefaultHost forgejo = %q, %v", h, err)
	}
	write("other", "name: other\nkind: forgejo\nhost: other.example\n")
	if _, err := DefaultHost(root, "forgejo"); err == nil {
		t.Fatal("two forgejo forges: want an error")
	}
	if got := DefaultSecret("bob", "github"); got != "bob-github" {
		t.Fatalf("DefaultSecret = %q", got)
	}
	if DefaultTokenEnv("github") != "GH_TOKEN" || DefaultTokenEnv("forgejo") != "FORGEJO_TOKEN" {
		t.Fatal("DefaultTokenEnv")
	}
}
