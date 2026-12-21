package persona

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCheckLogins(t *testing.T) {
	fixture(t, map[string]string{
		"personas/bob/soul.md": "# Soul\n\nA lab notebook.\nWork in `lab` only.\nSee lab/aws-nuke.\n" +
			"Ask @op, or OP.\nFailure mode to watch: none.\n",
		"personas/_shared/pipeline.md": "# Pipeline\n\ninitech/x is private.\n\n### Found, not caused by this change\n",
		"personas/_shared/operator.md": "# User\n\nThe operator is @op.\n",
		"personas/bob/local.md":        "Erik is op.\n",
	})
	rep := Validate()
	assert.Equal(t, []string{
		"personas/_shared/pipeline.md:3: names initech, a login of this installation's; put it in local.md or a .local.md",
		"personas/bob/soul.md:4: names lab, a login of this installation's; put it in local.md or a .local.md",
		"personas/bob/soul.md:5: names lab, a login of this installation's; put it in local.md or a .local.md",
		"personas/bob/soul.md:6: names op, a login of this installation's; put it in local.md or a .local.md",
	}, rep.Warnings, "an owner as a word is no login; operator.md and the additions are the installation's own")
	assert.Empty(t, rep.Errors)
}
