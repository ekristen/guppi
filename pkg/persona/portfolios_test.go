package persona

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPortfolioContext(t *testing.T) {
	fixture(t, nil)
	doc := compiled(t, "bob/AGENTS.md")
	assert.Contains(t, doc, "## Portfolios\n")
	assert.Contains(t, doc, "- `lab`: Forgejo `forge.example`, owner `lab`, self-hosted, not public; mode on; "+
		"operator @op, approvers `op`. Stages: pm khan, research bill, repro mulder, implement bob, review garfield, qa mulder, "+
		"merge guppi (the dispatcher, no box).\n", "the operator is inherited from defaults.yaml")
	assert.Contains(t, doc, "- `oss`: GitHub `github.com`, owner `someone`, public; mode shadow;")
	assert.NotContains(t, doc, "`private`:", "bob holds no stage in private")

	doc = compiled(t, "howard/AGENTS.md")
	assert.Contains(t, doc, "- `private`: Forgejo `forge.example`, owner `initech`, private (commercial")
	assert.NotContains(t, doc, "`lab`:")
}
