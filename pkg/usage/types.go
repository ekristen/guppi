// Package usage tracks and caps how much of the Claude subscription persona boxes
// use: scripts/claude-usage, ported. Every box reaches Claude through the discobox
// proxy, which records each request with its response headers and body. Anthropic
// answers a subscription request with account-wide utilization of the 5-hour and
// 7-day windows (Anthropic-Ratelimit-Unified-* headers, undocumented: when missing
// the reading is unknown, and unknown never counts as headroom), and each response
// body carries that request's token usage.
//
// The ledger ($STATE/usage.jsonl) and the box log's usage entries are shared with
// the Python script, so every JSON shape here matches its output field for field.
package usage

import (
	"encoding/json"
	"time"
)

// Host is the API host whose requests are counted.
const Host = "api.anthropic.com"

// PausedTag marks a box the usage watch interrupted.
const PausedTag = "usage-paused"

// ExitRefused is the gate's exit code for "not now".
const ExitRefused = 3

// Totals are token counts over some requests.
type Totals struct {
	Requests   int `json:"requests"`
	Input      int `json:"input"`
	Output     int `json:"output"`
	CacheRead  int `json:"cache_read"`
	CacheWrite int `json:"cache_write"`
}

// Add adds o to t.
func (t *Totals) Add(o Totals) {
	t.Requests += o.Requests
	t.Input += o.Input
	t.Output += o.Output
	t.CacheRead += o.CacheRead
	t.CacheWrite += o.CacheWrite
}

// Reading is account-wide utilization from the newest response that carried it.
// A window whose reset has passed has started over and reads 0.
type Reading struct {
	At      time.Time // zero: no reading
	Sandbox string
	H5, H7  *float64  // utilization 0..1, nil when the header was missing
	R5, R7  time.Time // when each window resets
	Status  string    // Anthropic-Ratelimit-Unified-Status
}

// PersonaBox is a box tagged persona=NAME, as the gate and the watch see it.
type PersonaBox struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Persona string `json:"persona"`
	Paused  bool   `json:"paused"`
	Running bool   `json:"running"`
	Working bool   `json:"working"`
}

// WindowCost is how far one window moved over a run.
type WindowCost struct {
	From     float64 `json:"from"`
	To       float64 `json:"to"`
	Delta    float64 `json:"delta"`
	Resets   int     `json:"resets"`
	Baseline string  `json:"baseline"` // "before" or "first"
	ResetsAt string  `json:"resets_at"`
}

// Windows is how far a run moved the 5h and 7d windows.
type Windows struct {
	Start        string      `json:"start,omitempty"`
	End          string      `json:"end,omitempty"`
	SharedWith   []string    `json:"shared_with,omitempty"`
	OverlapKnown bool        `json:"overlap_known,omitempty"`
	FiveHour     *WindowCost `json:"5h,omitempty"`
	SevenDay     *WindowCost `json:"7d,omitempty"`
	Summary      string      `json:"summary"`
}

// RunBox is one box of a run, with its usage.
type RunBox struct {
	ID      string            `json:"id"`
	Persona string            `json:"persona"`
	Stage   string            `json:"stage"`
	Name    string            `json:"name"`
	Created *string           `json:"created"`
	Found   bool              `json:"found"`
	Totals                    // requests, input, output, cache_read, cache_write
	Models  map[string]Totals `json:"models"`
}

// RunReport is one item's usage over every box that worked on it: a ledger line.
type RunReport struct {
	Item       string            `json:"item"`
	RecordedAt string            `json:"recorded_at"`
	Boxes      []RunBox          `json:"boxes"`
	ByStage    map[string]Totals `json:"by_stage"`
	ByPersona  map[string]Totals `json:"by_persona"`
	ByModel    map[string]Totals `json:"by_model"`
	Total      Totals            `json:"total"`
	Windows    Windows           `json:"windows"`
}

// MarshalJSON writes the windows as claude-usage does: only the summary when the
// run carried no readings; otherwise every key, with shared_with as a list (empty,
// not null), overlap_known as a boolean, and a window the run didn't move as null.
func (w Windows) MarshalJSON() ([]byte, error) {
	if w.Start == "" && w.End == "" {
		return json.Marshal(struct {
			Summary string `json:"summary"`
		}{w.Summary})
	}
	shared := w.SharedWith
	if shared == nil {
		shared = []string{}
	}
	return json.Marshal(struct {
		Start        string      `json:"start"`
		End          string      `json:"end"`
		SharedWith   []string    `json:"shared_with"`
		OverlapKnown bool        `json:"overlap_known"`
		FiveHour     *WindowCost `json:"5h"`
		SevenDay     *WindowCost `json:"7d"`
		Summary      string      `json:"summary"`
	}{w.Start, w.End, shared, w.OverlapKnown, w.FiveHour, w.SevenDay, w.Summary})
}
