package usage

import (
	"context"
	"fmt"
	"math"
	"os"
	"time"

	"github.com/ekristen/guppi/pkg/discobox"
	"github.com/ekristen/guppi/pkg/policy"
)

const week = 7 * 24 * time.Hour

// PersonaBoxes are the boxes tagged persona=NAME that discobox lists.
func (s *Service) PersonaBoxes(ctx context.Context) ([]PersonaBox, error) {
	all, err := s.allBoxes(ctx)
	if err != nil {
		return nil, err
	}
	out := []PersonaBox{}
	for _, b := range all {
		if b.Persona != "" {
			out = append(out, b)
		}
	}
	return out, nil
}

// allBoxes is every listed box, persona or not (Persona "" for the others).
func (s *Service) allBoxes(ctx context.Context) ([]PersonaBox, error) {
	boxes, err := s.D.List(ctx, false)
	if err != nil {
		return nil, err
	}
	out := make([]PersonaBox, 0, len(boxes))
	for i := range boxes {
		b := &boxes[i]
		name := b.DisplayName
		if name == "" {
			name = b.ID
		}
		_, paused := b.Tags[PausedTag]
		running := b.State == "running"
		allIdle := len(b.Sessions) > 0
		for _, ss := range b.Sessions {
			if !discobox.Idle[ss.State] {
				allIdle = false
			}
		}
		out = append(out, PersonaBox{ID: b.ID, Name: name, Persona: b.Tags["persona"], Paused: paused,
			Running: running, Working: running && !allIdle})
	}
	return out, nil
}

// PaceLine is how far into the 7d window agents may have pushed it by now: the
// weekly share, spread evenly over the week, one day ahead so a fresh week is
// not closed.
//
// An account's weekly_curve replaces it: the curve's limit at this many days into
// the 7d window (resolved budgets only; see policy.Usage.Resolve).
func PaceLine(cfg *policy.Usage, r *Reading) float64 {
	share := cfg.Launch.WeeklyShare
	var curve []policy.CurvePoint
	if cfg.In != nil {
		curve = cfg.In.WeeklyCurve
	}
	if r.R7.IsZero() {
		if len(curve) > 0 {
			return policy.CurveAt(curve, 0)
		}
		return share
	}
	f := math.Min(math.Max(1-time.Until(r.R7).Seconds()/week.Seconds(), 0), 1)
	if len(curve) > 0 {
		return policy.CurveAt(curve, f*7)
	}
	return math.Min(share, share*(f+1.0/7))
}

// limitsNote is where the limits came from, for a reason line: "" without accounts.
func limitsNote(cfg *policy.Usage) string {
	if cfg.In == nil || cfg.In.Describe() == "" {
		return ""
	}
	return " [" + cfg.In.Describe() + "]"
}

// GateReasons are why a new persona box may not start now; none: it may.
func GateReasons(cfg *policy.Usage, r *Reading, boxes []PersonaBox, _ string) []string {
	lim := cfg.Launch
	working := 0
	for _, b := range boxes {
		if b.Working {
			working++
		}
	}
	var reasons []string
	if r.Stale(cfg) {
		// No fresh reading: allow one box, whose calls produce the next reading.
		if working > 0 {
			reasons = append(reasons, "no fresh usage reading and a persona box is already working "+
				"(the next reading comes from its calls)")
		}
		return reasons
	}
	if r.Status != "" && r.Status != "allowed" {
		reasons = append(reasons, "Anthropic reports the subscription as "+r.Status)
	}
	if *r.H5 >= lim.Max5h {
		reasons = append(reasons, fmt.Sprintf("5h window at %s (launch limit %s, resets %s)",
			percent(*r.H5), percent(lim.Max5h), local(r.R5)))
	}
	if line := PaceLine(cfg, r); *r.H7 >= line {
		reasons = append(reasons, fmt.Sprintf("7d window at %s, ahead of the weekly pace line %s (resets %s)",
			percent(*r.H7), percent(line), local(r.R7)))
	}
	if working >= lim.MaxRunning {
		reasons = append(reasons, fmt.Sprintf("%d persona boxes working (limit %d)", working, lim.MaxRunning))
	}
	return reasons
}

// PauseReasons are why working persona boxes should be interrupted now.
func PauseReasons(cfg *policy.Usage, r *Reading) []string {
	if r.Stale(cfg) {
		return nil
	}
	lim := cfg.Pause
	var reasons []string
	if r.Status == "rejected" {
		reasons = append(reasons, "Anthropic is rejecting requests (limit reached)")
	}
	if *r.H5 >= lim.Max5h {
		reasons = append(reasons, fmt.Sprintf("5h window at %s (pause limit %s)", percent(*r.H5), percent(lim.Max5h)))
	}
	if *r.H7 >= lim.Max7d {
		reasons = append(reasons, fmt.Sprintf("7d window at %s (pause limit %s)", percent(*r.H7), percent(lim.Max7d)))
	}
	return reasons
}

// Gate is the launch gate, in process: the reasons a box for persona may not start
// now (none: it may). USAGE_GATE=off skips it. An error means usage could not be
// read, and the caller must refuse the launch.
func (s *Service) Gate(ctx context.Context, cfg *policy.Usage, persona string) ([]string, error) {
	if os.Getenv("USAGE_GATE") == "off" {
		s.log("gate skipped (USAGE_GATE=off)")
		return nil, nil
	}
	r, err := s.LatestReading(ctx)
	if err != nil {
		return nil, fmt.Errorf("cannot read usage, refusing to launch: %w", err)
	}
	boxes, err := s.PersonaBoxes(ctx)
	if err != nil {
		return nil, fmt.Errorf("cannot read usage, refusing to launch: %w", err)
	}
	portfolio := ""
	if lab, err := policy.Load(); err == nil {
		portfolio = lab.Portfolio
	}
	if cfg, err = cfg.Resolve(persona, portfolio, time.Now(), r.R5); err != nil {
		return nil, fmt.Errorf("cannot resolve the usage limits, refusing to launch: %w", err)
	}
	reasons := GateReasons(cfg, r, boxes, persona)
	if note := limitsNote(cfg); note != "" {
		for i := range reasons {
			reasons[i] += note
		}
	}
	if len(reasons) == 0 && r.Stale(cfg) {
		s.log("no fresh usage reading; allowing one box")
	}
	return reasons, nil
}
