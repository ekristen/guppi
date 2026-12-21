package dispatch

import (
	"context"
	"time"

	"github.com/ekristen/guppi/pkg/discobox"
)

// AgentState is (box state, agent state, when the agent reported it).
func (d *Dispatcher) AgentState(ctx context.Context, box string) (string, string, time.Time, error) {
	st, ag, at, err := d.D.AgentState(ctx, box)
	return st, ag, utcSecond(at), err
}

// WaitBox polls until the box's agent reports a state that spends nothing (done,
// blocked, ...) at or after since (the launch time, so a state left from before
// the turn doesn't count). It returns that state, the box state if the box
// stopped, or "" after limit. `discobox wait` isn't used: it errors while a box is
// still starting, and misses a finish that happened before it was called.
func (d *Dispatcher) WaitBox(ctx context.Context, box string, since time.Time, limit time.Duration) (string, error) {
	every := d.pollEvery
	if every <= 0 {
		every = 10 * time.Second
	}
	end := time.Now().Add(limit)
	for time.Now().Before(end) {
		boxSt, st, at, err := d.AgentState(ctx, box)
		if err != nil {
			return "", err
		}
		if boxSt != "running" && boxSt != "starting" && boxSt != "creating" && boxSt != "?" {
			return boxSt, nil
		}
		if discobox.Idle[st] && !at.Before(since) {
			return st, nil
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(every):
		}
	}
	return "", nil
}

// WorkingBoxes counts persona boxes that are starting or whose agent is working.
func (d *Dispatcher) WorkingBoxes(ctx context.Context) (int, error) {
	boxes, err := d.D.List(ctx, false)
	if err != nil {
		return 0, err
	}
	n := 0
	for i := range boxes {
		b := &boxes[i]
		if _, ok := b.Tags["persona"]; !ok {
			continue
		}
		if b.Working() {
			n++
		}
	}
	return n, nil
}
