package dispatch

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/forgeapi"
	"github.com/ekristen/guppi/pkg/policy"
)

// IntakeWindow is how far back intake's max_per_day counts.
const IntakeWindow = 24 * time.Hour

// intakeEntry is one issue the dispatcher let into the pipeline, in
// $STATE/intake.jsonl: the count behind max_per_day.
type intakeEntry struct {
	At   time.Time `json:"at"`
	Ref  string    `json:"ref"`
	Mode string    `json:"mode"`
}

func intakePath() string { return filepath.Join(config.StateDir(), "intake.jsonl") }

// intakeSince is how many issues the dispatcher let in since SINCE.
func intakeSince(since time.Time) (int, error) {
	f, err := os.Open(intakePath())
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer f.Close()
	n := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e intakeEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil && !e.At.Before(since) {
			n++
		}
	}
	return n, sc.Err()
}

func noteIntake(e intakeEntry) error {
	if err := os.MkdirAll(config.StateDir(), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(intakePath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(b, '\n'))
	return err
}

// hasStatus is whether the issue carries any status/ label.
func hasStatus(iss forgeapi.Issue) bool {
	for _, l := range iss.Labels {
		if strings.HasPrefix(l.Name, "status/") {
			return true
		}
	}
	return false
}

// IssueIntake adds status/triage to new issues under the policy's intake mode
// (policy.Intake), so Khan triages them without anyone labeling them. Under `label`
// (the default) it does nothing. It returns the refs it let in.
func (d *Dispatcher) IssueIntake(ctx context.Context, dry bool) ([]string, error) {
	pol, err := policy.Load()
	if err != nil {
		return nil, err
	}
	mode, since, err := pol.Intake.Resolve()
	if err != nil || mode == "label" {
		return nil, err
	}
	trusted := map[string]bool{}
	for _, a := range pol.Authorize.TrustedAuthors {
		trusted[a] = true
	}
	room := -1 // no cap
	if mode == "all" {
		n, err := intakeSince(time.Now().Add(-IntakeWindow))
		if err != nil {
			return nil, err
		}
		if room = pol.Intake.MaxPerDay - n; room <= 0 {
			return nil, nil
		}
	}
	repos, err := d.Repos(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, repo := range repos {
		// `since` on the list is by update time: a coarse cut; opened time decides.
		open, err := d.F.Issues(ctx, d.P.Owner, repo, forgeapi.IssueQuery{Since: since})
		if err != nil {
			return nil, err
		}
		for _, iss := range open {
			if room == 0 {
				return out, nil
			}
			if iss.PullRequest != nil || iss.CreatedAt.Before(since) || hasStatus(iss) || d.Who.Member(iss.User.Login) {
				continue
			}
			if mode == "trusted" && !trusted[iss.User.Login] {
				continue
			}
			it, err := d.Load(ctx, repo, iss.Number)
			if err != nil {
				return nil, err
			}
			tl, err := it.Timeline()
			if err != nil {
				return nil, err
			}
			before := false // someone took it out of the pipeline: it stays out
			for _, e := range tl {
				before = before || (e.Type == "label" && e.Label != nil && strings.HasPrefix(e.Label.Name, "status/"))
			}
			if before {
				continue
			}
			d.sayf("intake (%s): %s by %s: %s", mode, it.Ref, iss.User.Login, trim(iss.Title, 80))
			out = append(out, it.Ref)
			if room > 0 {
				room--
			}
			if dry {
				continue
			}
			if err := it.Add(false, "status/triage"); err != nil {
				return out, err
			}
			if err := noteIntake(intakeEntry{At: time.Now().UTC(), Ref: it.Ref, Mode: mode}); err != nil {
				return out, err
			}
		}
	}
	return out, nil
}
