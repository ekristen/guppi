package dispatch

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// A status that waits on the operator must be one the watch looks at, or the
// operator's answer is never seen: alice/aws-nuke#972 sat in status/drafted
// after "approve" because the watch didn't list drafted items once Khan's claim
// came off. status/idea is the exception: held by the operator, nothing runs.
func TestWaitingStatusesAreActive(t *testing.T) {
	for _, l := range waitingLabels {
		if !strings.HasPrefix(l, "status/") || l == "status/idea" {
			continue
		}
		assert.True(t, Active[l], "%s waits on the operator but the watch never lists it", l)
	}
}
