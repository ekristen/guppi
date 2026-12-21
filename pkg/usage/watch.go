package usage

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ekristen/guppi/pkg/policy"
)

// ResumeText is typed into a box the watch resumes.
const ResumeText = "The Claude usage budget has recovered. Continue where you left off; " +
	"re-read the issue thread first if anything may have changed."

func (s *Service) pause(ctx context.Context, cfg *policy.Usage, b *PersonaBox, dry bool) error {
	method := cfg.Pause.Method
	if method == "" {
		method = "interrupt"
	}
	s.log(fmt.Sprintf("pausing %s (%s) by %s", b.ID, b.Persona, method))
	if dry {
		return nil
	}
	var err error
	if method == "stop" {
		err = s.D.Stop(ctx, b.ID)
	} else {
		err = s.D.SendKey(ctx, b.ID, "Escape")
	}
	if err != nil {
		return err
	}
	return s.D.Tag(ctx, b.ID, PausedTag+"="+strconv.FormatInt(time.Now().Unix(), 10))
}

func (s *Service) resume(ctx context.Context, b *PersonaBox, dry bool) error {
	s.log(fmt.Sprintf("resuming %s (%s)", b.ID, b.Persona))
	if dry {
		return nil
	}
	if !b.Running {
		if err := s.D.Start(ctx, b.ID); err != nil {
			return err
		}
	}
	if err := s.D.Send(ctx, b.ID, ResumeText); err != nil {
		return err
	}
	if err := s.D.SendKey(ctx, b.ID, "Enter"); err != nil {
		return err
	}
	return s.D.Untag(ctx, b.ID, PausedTag)
}

// WatchTick is one look: over a pause limit, every working persona box is
// interrupted, lowest priority first (and again if something sets it working);
// under, paused boxes are resumed one at a time, highest priority first, each only
// while the launch gate would let a new box start. log, if set, replaces s.Log.
func (s *Service) WatchTick(ctx context.Context, cfg *policy.Usage, dry bool, log func(string)) error {
	if log != nil {
		old := s.Log
		s.Log = log
		defer func() { s.Log = old }()
	}
	r, err := s.LatestReading(ctx)
	if err != nil {
		return err
	}
	agent, err := s.PersonaBoxes(ctx)
	if err != nil {
		return err
	}
	// One account today: the portfolio's limits, as of now, for every box.
	portfolio := ""
	if lab, err := policy.Load(); err == nil {
		portfolio = lab.Portfolio
	}
	if cfg, err = cfg.Resolve("", portfolio, time.Now(), r.R5); err != nil {
		return err
	}
	if over := PauseReasons(cfg, r); len(over) > 0 {
		var victims []*PersonaBox
		for i := range agent {
			if agent[i].Working {
				victims = append(victims, &agent[i])
			}
		}
		sort.SliceStable(victims, func(i, j int) bool {
			return cfg.PriorityOf(victims[i].Persona) < cfg.PriorityOf(victims[j].Persona)
		})
		if len(victims) > 0 {
			s.log("over pause limit: " + strings.Join(over, "; ") + limitsNote(cfg))
		}
		for _, b := range victims {
			if err := s.pause(ctx, cfg, b, dry); err != nil {
				return err
			}
		}
		return nil
	}
	var paused []*PersonaBox
	for i := range agent {
		if agent[i].Paused {
			paused = append(paused, &agent[i])
		}
	}
	sort.SliceStable(paused, func(i, j int) bool {
		return cfg.PriorityOf(paused[i].Persona) > cfg.PriorityOf(paused[j].Persona)
	})
	for _, b := range paused {
		if len(GateReasons(cfg, r, agent, "")) > 0 {
			break
		}
		if err := s.resume(ctx, b, dry); err != nil {
			return err
		}
		b.Working, b.Paused = true, false
		if dry {
			break
		}
		if r, err = s.LatestReading(ctx); err != nil {
			return err
		}
	}
	return nil
}
