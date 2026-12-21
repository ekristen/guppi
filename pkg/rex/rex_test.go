package rex

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/state"
)

// decode parses the reports in out: id -> key -> value (title/msg decoded).
func decode(t *testing.T, out string) []map[string]string {
	t.Helper()
	var recs []map[string]string
	for _, seq := range strings.Split(out, osc)[1:] {
		require.True(t, strings.HasSuffix(seq, st), seq)
		body := strings.TrimSuffix(seq, st)
		m := map[string]string{}
		for _, p := range strings.Split(body, ":") {
			k, v, ok := strings.Cut(p, "=")
			require.True(t, ok, p)
			if k == "title" || k == "msg" {
				b, err := base64.StdEncoding.DecodeString(v)
				require.NoError(t, err)
				v = string(b)
			}
			m[k] = v
		}
		recs = append(recs, m)
	}
	return recs
}

func TestEncode(t *testing.T) {
	seq, err := Record{ID: "item/aws-nuke-1", State: Blocked, Kind: Permission, App: "guppi",
		Title: "#1 merge", Msg: "merge PR #2?"}.Encode()
	require.NoError(t, err)
	assert.Equal(t, "\x1b]7501;state=blocked:id=item/aws-nuke-1:kind=permission:app=guppi:title="+
		base64.StdEncoding.EncodeToString([]byte("#1 merge"))+":msg="+
		base64.StdEncoding.EncodeToString([]byte("merge PR #2?"))+"\x1b\\", seq)

	// kind only with blocked; progress only when set.
	seq, err = Record{State: Working, Kind: Permission}.Encode()
	require.NoError(t, err)
	assert.Equal(t, "\x1b]7501;state=working\x1b\\", seq)
	seq, err = Record{State: Working, Progress: 0, HasProgress: true}.Encode()
	require.NoError(t, err)
	assert.Contains(t, seq, "progress=0")

	_, err = Record{State: "sleeping"}.Encode()
	assert.Error(t, err)
	_, err = Record{State: Idle, ID: "bad id"}.Encode()
	assert.Error(t, err)
	_, err = Record{State: Idle, App: "no spaces"}.Encode()
	assert.Error(t, err)
}

func TestLimitsAndCleaning(t *testing.T) {
	assert.Equal(t, "a bc", Clean("a\nb\x07c\x9b", 100))
	assert.Equal(t, "ab", Clean("a\u202eb\u200b", 100))
	long := strings.Repeat("é", 2000) // 4000 bytes
	got := Clean(long, MaxMsg)
	assert.LessOrEqual(t, len(got), MaxMsg)
	assert.True(t, strings.HasPrefix(long, got))

	seq, err := Record{State: Idle, Title: strings.Repeat("x", 500), Msg: long}.Encode()
	require.NoError(t, err)
	assert.LessOrEqual(t, len(seq), MaxSequence)
	r := decode(t, seq)[0]
	assert.Len(t, r["title"], MaxTitle)

	assert.True(t, ValidID("item/aws-nuke-1108"))
	assert.False(t, ValidID(strings.Repeat("a", 33)))
	assert.False(t, ValidID("a//b"))
	assert.False(t, ValidID(strings.Repeat("a/", 8)+"a"))
	assert.True(t, ValidID(Segment("we ird/repo#1")))
	assert.Equal(t, "", ClearID("bad id"))
}

func snap(items ...state.Item) *state.Snapshot {
	return &state.Snapshot{Portfolio: "lab", Items: items}
}

func TestReporterDiff(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	r := NewReporter()
	r.Now = func() time.Time { return now }
	working := state.Item{Repo: "aws-nuke", Number: 1108, Status: "status/review", IssueOpen: true, Kind: "working",
		Box: "sbx_1", Persona: "garfield", BoxSince: now.Add(-6 * time.Minute)}
	waiting := state.Item{Repo: "aws-nuke", Number: 1109, Status: "status/merge", IssueOpen: true, Kind: state.KindOperator,
		Waiting: "merge PR #1110?"}
	idle := state.Item{Repo: "aws-nuke", Number: 7, Status: "status/backlog", IssueOpen: true, Kind: "idle"}

	recs := decode(t, r.Report(snap(working, waiting, idle)))
	byID := map[string]map[string]string{}
	for _, m := range recs {
		byID[m["id"]] = m
	}
	require.Len(t, byID, 3) // root, two items; idle has none
	assert.Equal(t, "blocked", byID[""]["state"])
	assert.Equal(t, "permission", byID[""]["kind"])
	assert.Equal(t, "1 item waits on the operator", byID[""]["msg"])
	assert.Equal(t, "working", byID["item/aws-nuke-1108"]["state"])
	assert.Equal(t, "#1108 review", byID["item/aws-nuke-1108"]["title"])
	assert.Equal(t, "garfield in sbx_1 6m", byID["item/aws-nuke-1108"]["msg"])
	assert.Equal(t, "merge PR #1110?", byID["item/aws-nuke-1109"]["msg"])

	// Same snapshot: nothing to send.
	assert.Equal(t, "", r.Report(snap(working, waiting, idle)))

	// 1109 merged and closed; 1108 goes stale.
	waiting.Kind, waiting.Waiting, waiting.IssueOpen, waiting.Detail = "closed", "", false, "closed in status/merge"
	working.Kind, working.Detail = "stale", "claimed by sbx_1, which is gone"
	recs = decode(t, r.Report(snap(working, waiting)))
	byID = map[string]map[string]string{}
	for _, m := range recs {
		byID[m["id"]] = m
	}
	assert.Equal(t, "done", byID["item/aws-nuke-1109"]["state"])
	assert.Equal(t, "error", byID["item/aws-nuke-1108"]["state"])
	assert.Equal(t, "idle", byID[""]["state"], "a stale item's box isn't running")

	// 1108 leaves the snapshot: cleared. The done record stays.
	out := r.Report(snap(waiting))
	assert.Contains(t, out, ClearID("item/aws-nuke-1108"))
	assert.NotContains(t, out, "id=item/aws-nuke-1109")

	assert.Equal(t, ClearAll, r.Reset())
}

func TestReporterClosedOnlyIfSeenOpen(t *testing.T) {
	r := NewReporter()
	out := r.Report(snap(state.Item{Repo: "x", Number: 1, Kind: "closed"}))
	assert.NotContains(t, out, "state=done")
}

func TestReporterErrorAndCap(t *testing.T) {
	r := NewReporter()
	var items []state.Item
	for i := range 100 {
		items = append(items, state.Item{Repo: "r", Number: i, IssueOpen: true, Waiting: "x"})
	}
	s := snap(items...)
	s.Error = "forge unreachable"
	want := r.Desired(s)
	assert.Len(t, want, MaxRecords)
	assert.Equal(t, Error, want[""].State)
}
