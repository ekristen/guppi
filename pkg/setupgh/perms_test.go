package setupgh

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/defaults"
)

// Every shipped GitHub role maps to App permissions, and to these.
func TestShippedRolePerms(t *testing.T) {
	want := map[string]string{
		"github-deliver":  "checks=read contents=write issues=write metadata=read pull_requests=write statuses=read",
		"github-pm":       "checks=read contents=read issues=write metadata=read pull_requests=read statuses=read",
		"github-qa":       "checks=read contents=read issues=write metadata=read pull_requests=read statuses=read",
		"github-reply":    "contents=read issues=write metadata=read pull_requests=read",
		"github-research": "issues=write metadata=read",
		"github-review":   "checks=read contents=read issues=write metadata=read pull_requests=write statuses=read",
	}
	files, err := fs.Glob(defaults.FS(), "roles/github-*.json")
	require.NoError(t, err)
	require.Len(t, files, len(want))
	for _, f := range files {
		data, err := fs.ReadFile(defaults.FS(), f)
		require.NoError(t, err)
		p, err := RolePerms(data)
		require.NoError(t, err, f)
		name := strings.TrimSuffix(strings.TrimPrefix(f, "roles/"), ".json")
		assert.Equal(t, want[name], p.String(), name)
	}
}

func TestRolePermsRefusesUnknown(t *testing.T) {
	_, err := RolePerms([]byte(`{"routes":[{"hosts":["api.github.com"],"paths":["/repos/o/r/actions/runs"],"methods":["POST"]},
		{"hosts":["evil.example"],"paths":["/x"]}]}`))
	assert.ErrorContains(t, err, "POST /repos/o/r/actions/runs")
	assert.ErrorContains(t, err, "evil.example")
}
