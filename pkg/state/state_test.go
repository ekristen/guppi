package state

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A snapshot from a daemon that still names the operator kind "erik" reads as
// KindOperator, in its items, its done items and its events, and in a streamed
// change; other kinds are left alone.
func TestOldOperatorKindReads(t *testing.T) {
	old := `{"items":[{"ref":"lab/x#1","kind":"erik","waiting":"needs/decision"},{"ref":"lab/x#2","kind":"moved"}],
		"done":[{"ref":"lab/x#3","kind":"erik"}],
		"events":[{"ref":"lab/x#1","kind":"erik","text":"lab/x#1: erik: needs/decision"}]}`
	var s Snapshot
	require.NoError(t, json.Unmarshal([]byte(old), &s))
	assert.Equal(t, KindOperator, s.Items[0].Kind)
	assert.Equal(t, "needs/decision", s.Items[0].Waiting, "the rest of the item is read as before")
	assert.Equal(t, "moved", s.Items[1].Kind)
	assert.Equal(t, KindOperator, s.Done[0].Kind)
	assert.Equal(t, KindOperator, s.Events[0].Kind)

	var ch Change
	require.NoError(t, json.Unmarshal([]byte(`{"event":{"kind":"erik","text":"t"}}`), &ch))
	assert.Equal(t, KindOperator, ch.Event.Kind)

	// Written again, it says operator.
	b, err := json.Marshal(s.Items[0])
	require.NoError(t, err)
	assert.Contains(t, string(b), `"kind":"operator"`)

	// The shift counts an old event as handed to the operator.
	var sh Shift
	sh.count(s.Events[0])
	assert.Equal(t, []string{"lab/x#1"}, sh.Handed)
}
