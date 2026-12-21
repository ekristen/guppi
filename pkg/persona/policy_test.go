package persona

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPolicyContext(t *testing.T) {
	raw := []byte(`# the policy
portfolio: oss
mode: on
paused: false   # the switch
human_reviewer: someone
max_in_flight: 4
authorize:
  classes:
    - class/bug
  repos: ["o/*"]
trusted_code: [someone]
protected_paths:
  # workflows
  - ".github/**"
  - "go.mod"
merge:
  enabled: true
public_replies:
  enabled: true
  templates: [fixed]
  max_per_day: 20
digest:
  forge: github
  repo: o/ops
`)
	got := policyContext([]autonomyPolicy{
		{Portfolio: "oss", Mode: "on", raw: raw},
		{Portfolio: "private", Mode: "off", raw: []byte("mode: off\nmerge: {enabled: false}\n")},
	})
	assert.Contains(t, got, "### oss (mode: on)\n\n```yaml\npaused: false\nmax_in_flight: 4\nauthorize:\n"+
		"  classes: [class/bug]\n  repos: [\"o/*\"]\nprotected_paths: [\".github/**\", \"go.mod\"]\n"+
		"public_replies:\n  enabled: true\n  templates: [fixed]\ndigest:\n  repo: o/ops\n```\n")
	assert.Contains(t, got, "- `private`: off — authorize nothing.\n")
	for _, gone := range []string{"# the", "# workflows", "human_reviewer", "merge:", "trusted_code", "max_per_day", "forge: github",
		"Erik"} {
		assert.NotContains(t, got, gone)
	}
}
