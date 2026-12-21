package usage

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ekristen/guppi/pkg/discobox"
	"github.com/ekristen/guppi/pkg/policy"
)

const headerPrefix = "Anthropic-Ratelimit-Unified-"

// Service reads usage through the discobox CLI.
type Service struct {
	D *discobox.Client
	// Log receives what the Python script wrote to stderr. Default: stderr.
	Log func(string)
}

// New returns a service on d.
func New(d *discobox.Client) *Service {
	return &Service{D: d, Log: func(s string) { fmt.Fprintln(os.Stderr, "usage: "+s) }}
}

func (s *Service) log(msg string) {
	if s.Log != nil {
		s.Log(msg)
	}
}

// Known is whether the reading has both windows.
func (r *Reading) Known() bool { return !r.At.IsZero() && r.H5 != nil && r.H7 != nil }

// AgeMinutes is how old the reading is, in minutes (0 when there is none).
func (r *Reading) AgeMinutes() float64 {
	if r.At.IsZero() {
		return 0
	}
	return time.Since(r.At).Minutes()
}

// Stale is no reading, or one older than stale_minutes.
func (r *Reading) Stale(cfg *policy.Usage) bool {
	return !r.Known() || r.AgeMinutes() > staleMinutes(cfg)
}

func staleMinutes(cfg *policy.Usage) float64 {
	if cfg == nil {
		return 30
	}
	return cfg.StaleMinutes
}

func num(v string, ok bool) *float64 {
	if !ok || v == "" {
		return nil
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil {
		return nil
	}
	return &f
}

func header(rec *discobox.AuditRecord, name string) (string, bool) {
	return rec.Header(headerPrefix + name)
}

// newReading applies the rule that a window whose reset has passed reads 0.
func newReading(at time.Time, sandbox string, h5, r5, h7, r7 *float64, status string) *Reading {
	now := time.Now()
	r := &Reading{At: at, Sandbox: sandbox, H5: h5, H7: h7, Status: status}
	if r5 != nil && *r5 != 0 {
		r.R5 = timeOf(*r5)
		if !r.R5.After(now) {
			z := 0.0
			r.H5 = &z
		}
	}
	if r7 != nil && *r7 != 0 {
		r.R7 = timeOf(*r7)
		if !r.R7.After(now) {
			z := 0.0
			r.H7 = &z
		}
	}
	return r
}

// exchanges are the proxy's Anthropic message requests, newest first.
func (s *Service) exchanges(ctx context.Context, since string, limit int) ([]discobox.Exchange, error) {
	xs, err := s.D.AuditHTTP(ctx, discobox.AuditQuery{Host: Host, Since: since, Limit: limit})
	if err != nil {
		return nil, err
	}
	out := xs[:0]
	for _, x := range xs {
		if strings.Contains(x.URL, "/v1/messages") && !x.Blocked {
			out = append(out, x)
		}
	}
	return out, nil
}

// LatestReading is the newest of the 20 latest responses that carried utilization.
func (s *Service) LatestReading(ctx context.Context) (*Reading, error) {
	xs, err := s.exchanges(ctx, "", 20)
	if err != nil {
		return nil, err
	}
	for _, x := range xs {
		if x.Status != 200 && x.Status != 429 {
			continue
		}
		rec, err := s.D.AuditGet(ctx, x.SandboxID, x.ID)
		if err != nil {
			s.log(fmt.Sprintf("could not read %s: %v", x.ID, err))
			continue
		}
		h5, h7 := num(header(rec, "5h-Utilization")), num(header(rec, "7d-Utilization"))
		if h5 == nil && h7 == nil {
			continue
		}
		status, _ := header(rec, "Status")
		return newReading(x.CreatedAt.Time, x.SandboxID, h5, num(header(rec, "5h-Reset")),
			h7, num(header(rec, "7d-Reset")), status), nil
	}
	return &Reading{}, nil
}

// ReadingJSON is a reading as `usage status --json` prints it.
type ReadingJSON struct {
	At         *string    `json:"at"`
	AgeMinutes *float64   `json:"age_minutes"`
	Sandbox    *string    `json:"sandbox"`
	Status     *string    `json:"status"`
	FiveHour   WindowJSON `json:"five_hour"`
	SevenDay   WindowJSON `json:"seven_day"`
}

// WindowJSON is one window of a ReadingJSON.
type WindowJSON struct {
	Utilization *float64 `json:"utilization"`
	ResetsAt    *string  `json:"resets_at"`
}

func optTime(t time.Time) *string {
	if t.IsZero() {
		return nil
	}
	s := isoUTC(t)
	return &s
}

func optStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// JSON is the reading as claude-usage's as_dict.
func (r *Reading) JSON() ReadingJSON {
	out := ReadingJSON{At: optTime(r.At), Sandbox: optStr(r.Sandbox), Status: optStr(r.Status),
		FiveHour: WindowJSON{r.H5, optTime(r.R5)}, SevenDay: WindowJSON{r.H7, optTime(r.R7)}}
	if !r.At.IsZero() {
		a := round(r.AgeMinutes(), 1)
		out.AgeMinutes = &a
	}
	return out
}
