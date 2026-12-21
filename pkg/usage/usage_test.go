package usage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ekristen/guppi/pkg/policy"
)

func f(x float64) *float64 { return &x }

func cfg() *policy.Usage {
	return &policy.Usage{
		Launch:       policy.Launch{Max5h: 0.6, WeeklyShare: 0.5, MaxRunning: 3},
		Pause:        policy.Pause{Max5h: 0.85, Max7d: 0.8, Method: "interrupt"},
		StaleMinutes: 30,
	}
}

func TestWindowCost(t *testing.T) {
	cases := []struct {
		name   string
		points []point
		before *point
		want   *WindowCost
	}{
		{"empty", nil, nil, nil},
		{"first baseline", []point{{10, 0.10, 1000}, {20, 0.15, 1000}, {30, 0.13, 1000}}, nil,
			&WindowCost{From: 0.10, To: 0.15, Delta: 0.05, Baseline: "first", ResetsAt: "1970-01-01T00:16:40+00:00"}},
		{"before baseline, same window", []point{{10, 0.10, 1000}, {20, 0.15, 1100}}, &point{5, 0.08, 1500},
			&WindowCost{From: 0.08, To: 0.15, Delta: 0.07, Baseline: "before", ResetsAt: "1970-01-01T00:16:40+00:00"}},
		{"before from another window", []point{{10, 0.10, 1000}}, &point{5, 0.5, 5000},
			&WindowCost{From: 0.10, To: 0.10, Delta: 0, Baseline: "first", ResetsAt: "1970-01-01T00:16:40+00:00"}},
		{"a reset mid run", []point{{10, 0.50, 1000}, {20, 0.60, 1000}, {30, 0.02, 20000}, {40, 0.04, 20000}}, nil,
			&WindowCost{From: 0.50, To: 0.04, Delta: 0.14, Resets: 1, Baseline: "first", ResetsAt: "1970-01-01T05:33:20+00:00"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := windowCost(c.points, c.before)
			if c.want == nil {
				assert.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			assert.InDelta(t, c.want.From, got.From, 1e-9)
			assert.InDelta(t, c.want.To, got.To, 1e-9)
			assert.InDelta(t, c.want.Delta, got.Delta, 1e-9)
			assert.Equal(t, c.want.Resets, got.Resets)
			assert.Equal(t, c.want.Baseline, got.Baseline)
			assert.Equal(t, c.want.ResetsAt, got.ResetsAt)
		})
	}
}

func TestPaceLineCurve(t *testing.T) {
	c := cfg()
	c.In = &policy.Effective{WeeklyCurve: []policy.CurvePoint{{Day: 0, Max7d: 0.1}, {Day: 7, Max7d: 0.7}}}
	assert.InDelta(t, 0.1, PaceLine(c, &Reading{}), 1e-9)
	// Half way through the week: half way up the curve.
	assert.InDelta(t, 0.4, PaceLine(c, &Reading{R7: time.Now().Add(week / 2)}), 1e-3)
	assert.InDelta(t, 0.7, PaceLine(c, &Reading{R7: time.Now().Add(time.Second)}), 1e-3)
}

func TestPaceLine(t *testing.T) {
	c := cfg()
	assert.InDelta(t, 0.5, PaceLine(c, &Reading{}), 1e-9)
	// A fresh week (reset 7 days out): one day ahead, share/7.
	r := &Reading{R7: time.Now().Add(week)}
	assert.InDelta(t, 0.5/7, PaceLine(c, r), 1e-3)
	// Half way through: share*(0.5+1/7).
	r = &Reading{R7: time.Now().Add(week / 2)}
	assert.InDelta(t, 0.5*(0.5+1.0/7), PaceLine(c, r), 1e-3)
	// Near the end: capped at the share.
	r = &Reading{R7: time.Now().Add(time.Hour)}
	assert.InDelta(t, 0.5, PaceLine(c, r), 1e-9)
}

func TestGateAndPauseReasons(t *testing.T) {
	c := cfg()
	reset := time.Now().Add(2 * time.Hour)
	fresh := func(h5, h7 float64, status string) *Reading {
		return &Reading{At: time.Now(), H5: f(h5), H7: f(h7), R5: reset, R7: time.Now().Add(time.Hour), Status: status}
	}
	working := []PersonaBox{{ID: "a", Working: true}}

	assert.Empty(t, GateReasons(c, &Reading{}, nil, ""), "stale and nothing working: one box may start")
	assert.Equal(t, []string{"no fresh usage reading and a persona box is already working " +
		"(the next reading comes from its calls)"}, GateReasons(c, &Reading{}, working, ""))
	assert.Empty(t, GateReasons(c, fresh(0.1, 0.1, "allowed"), working, ""))

	got := GateReasons(c, fresh(0.6, 0.1, "allowed_warning"), working, "")
	require.Len(t, got, 2)
	assert.Equal(t, "Anthropic reports the subscription as allowed_warning", got[0])
	assert.True(t, strings.HasPrefix(got[1], "5h window at 60% (launch limit 60%, resets "), got[1])

	got = GateReasons(c, fresh(0.1, 0.5, ""), working, "")
	require.Len(t, got, 1)
	assert.True(t, strings.HasPrefix(got[0], "7d window at 50%, ahead of the weekly pace line 50% (resets "), got[0])

	three := []PersonaBox{{Working: true}, {Working: true}, {Working: true}, {Working: false}}
	assert.Equal(t, []string{"3 persona boxes working (limit 3)"}, GateReasons(c, fresh(0.1, 0.1, ""), three, ""))

	assert.Empty(t, PauseReasons(c, &Reading{}))
	assert.Equal(t, []string{"Anthropic is rejecting requests (limit reached)", "5h window at 90% (pause limit 85%)",
		"7d window at 80% (pause limit 80%)"}, PauseReasons(c, fresh(0.9, 0.8, "rejected")))
}

func TestResetPassedReadsZero(t *testing.T) {
	past := float64(time.Now().Add(-time.Minute).Unix())
	r := newReading(time.Now(), "sbx", f(0.9), &past, f(0.3), nil, "allowed")
	assert.Equal(t, 0.0, *r.H5)
	assert.Equal(t, 0.3, *r.H7)
}

func TestBodyUsage(t *testing.T) {
	sse := strings.Join([]string{
		"event: message_start",
		`data: {"type":"message_start","message":{"model":"claude-opus-5-5","usage":{"input_tokens":12,"cache_read_input_tokens":3000,"cache_creation_input_tokens":40,"output_tokens":1}}}`,
		"",
		"event: content_block_delta",
		`data: {"type":"content_block_delta","delta":{"text":"hi"}}`,
		`data: {"type":"message_delta","usage":{"output_tokens":250}}`,
		"data: [DONE]",
		"garbage {",
	}, "\n")
	u := bodyUsage(sse)
	assert.Equal(t, Totals{Requests: 1, Input: 12, Output: 250, CacheRead: 3000, CacheWrite: 40}, totalsOf(u))
	assert.Equal(t, "claude-opus-5-5", modelOf(u))

	plain := `{"id":"msg","model":"claude-haiku-5-5","usage":{"input_tokens":5,"output_tokens":7}}`
	u = bodyUsage(plain)
	assert.Equal(t, Totals{Requests: 1, Input: 5, Output: 7}, totalsOf(u))
	assert.Equal(t, "claude-haiku-5-5", modelOf(u))

	assert.Equal(t, "?", modelOf(bodyUsage("")))
	assert.Equal(t, Totals{Requests: 1}, totalsOf(bodyUsage("")))
}

const pythonLedgerLine = `{"item":"lab/aws-nuke#991","recorded_at":"2026-12-05T17:36:21+00:00","boxes":[{"id":"sbx_0jhjfxp5z8dd4pjm","persona":"khan","stage":"pm","name":"n","created":"2026-12-05T10:13:50-07:00","found":true,"requests":12,"input":1298,"output":3157,"cache_read":619791,"cache_write":50977,"models":{"claude-sonnet-5-5":{"requests":9,"input":22,"output":2815,"cache_read":619791,"cache_write":50977}}}],"by_stage":{"pm (khan)":{"requests":12,"input":1298,"output":3157,"cache_read":619791,"cache_write":50977}},"by_persona":{},"by_model":{},"total":{"requests":12,"input":1298,"output":3157,"cache_read":619791,"cache_write":50977},"windows":{"start":"2026-12-05T17:13:50+00:00","end":"2026-12-05T17:30:00+00:00","shared_with":[],"overlap_known":true,"5h":{"from":0.1,"to":0.15,"delta":0.05,"resets":0,"baseline":"before","resets_at":"2026-12-05T20:00:00+00:00"},"7d":null,"summary":"Windows: 5h +5% (10%→15%)."}}`

func TestLedgerRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "usage.jsonl")
	t.Setenv("CLAUDE_USAGE_LEDGER", path)
	older := strings.Replace(pythonLedgerLine, "2026-12-05T17:36:21", "2026-12-05T10:00:00", 1)
	require.NoError(t, os.WriteFile(path, []byte(older+"\n"+pythonLedgerLine+"\n"), 0o600))

	ents, err := LedgerEntries("", "")
	require.NoError(t, err)
	require.Len(t, ents, 1, "newest record per item")
	e := ents[0]
	assert.Equal(t, "2026-12-05T17:36:21+00:00", e.RecordedAt)
	assert.Equal(t, 3157, e.Boxes[0].Output)
	assert.Equal(t, 2815, e.Boxes[0].Models["claude-sonnet-5-5"].Output)
	require.NotNil(t, e.Windows.FiveHour)
	assert.Nil(t, e.Windows.SevenDay)
	assert.Equal(t, "before", e.Windows.FiveHour.Baseline)

	rep := e
	rep.Item = "lab/aws-nuke#2"
	rep.RecordedAt = "2026-12-06T00:00:00+00:00"
	require.NoError(t, AppendLedger(&rep))
	ents, err = LedgerEntries("2026-12-06", "")
	require.NoError(t, err)
	require.Len(t, ents, 1)
	assert.Equal(t, "lab/aws-nuke#2", ents[0].Item)

	// The line Go wrote has the keys Python's readers use.
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	var m map[string]any
	require.NoError(t, json.Unmarshal([]byte(lines[len(lines)-1]), &m))
	for _, k := range []string{"item", "recorded_at", "boxes", "by_stage", "by_persona", "by_model", "total", "windows"} {
		assert.Contains(t, m, k)
	}
	box := m["boxes"].([]any)[0].(map[string]any)
	for _, k := range []string{"id", "persona", "stage", "name", "created", "found", "requests", "input", "output",
		"cache_read", "cache_write", "models"} {
		assert.Contains(t, box, k)
	}
	assert.Contains(t, m["windows"].(map[string]any), "5h")
}

func TestTimedReadingJSON(t *testing.T) {
	in := `[1796696858.0,{"5h":[0.03,1796712600.0],"7d":[null,1796904000.0]}]`
	var r TimedReading
	require.NoError(t, json.Unmarshal([]byte(in), &r))
	assert.Equal(t, 1796696858.0, r.At)
	assert.Equal(t, 0.03, *r.Windows["5h"].Util)
	assert.Nil(t, r.Windows["7d"].Util)
	out, err := json.Marshal(r)
	require.NoError(t, err)
	assert.JSONEq(t, in, string(out))
}

func TestWindowsSummary(t *testing.T) {
	assert.Equal(t, "Windows: no utilization reading in the run's responses.", WindowsSummary(nil))
	w := &Windows{OverlapKnown: true, SharedWith: []string{"sbx_x"},
		FiveHour: &WindowCost{From: 0.10, To: 0.155, Delta: 0.055, Baseline: "first"},
		SevenDay: &WindowCost{From: 0.2, To: 0.21, Delta: 0.01, Resets: 1, Baseline: "before"}}
	assert.Equal(t, "Windows: 5h +6% (10%→16%), 7d +1% (20%→21%, 1 reset). Counted from the run's first response, "+
		"so its first request's share is left out; includes 1 other box(es) that made requests meanwhile; "+
		"account-wide, whole percent; the subscription owner's own sessions aren't seen.", WindowsSummary(w))
}

func TestFmtK(t *testing.T) {
	assert.Equal(t, "812", FmtK(812))
	assert.Equal(t, "4.5k", FmtK(4500))
	assert.Equal(t, "1.23M", FmtK(1234567))
	assert.Equal(t, "3.0", fmtKFloat(3))
	assert.Equal(t, "512.5", fmtKFloat(512.5))
}
