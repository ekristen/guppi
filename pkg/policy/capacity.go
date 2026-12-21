package policy

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Capacity: who pays for a box, and how much of it the agents may use when.
//
// policy/usage.json's launch and pause blocks are the global defaults. An account
// (accounts.NAME) overrides them for the boxes that run on it; a time window of the
// account (windows[]) overrides its 5h limits and max_running while the clock is in
// it; the weekly rules (weekly_share or weekly_curve, pause.max_7d) hold in every
// window. Which account a box runs on resolves persona -> portfolio -> default.

// LaunchLimits overrides the launch block; nil fields keep the value under it.
type LaunchLimits struct {
	Max5h       *float64 `json:"max_5h,omitempty"`
	WeeklyShare *float64 `json:"weekly_share,omitempty"`
	MaxRunning  *int     `json:"max_running,omitempty"`
}

// PauseLimits overrides the pause block; nil fields keep the value under it.
type PauseLimits struct {
	Max5h *float64 `json:"max_5h,omitempty"`
	Max7d *float64 `json:"max_7d,omitempty"`
}

// TimeWindow is a stretch of the day, in the account's time zone, with its own 5h
// limits: FROM inclusive, TO exclusive, HH:MM, crossing midnight when TO <= FROM.
type TimeWindow struct {
	Name   string        `json:"name"`
	From   string        `json:"from"`
	To     string        `json:"to"`
	Launch *LaunchLimits `json:"launch,omitempty"` // max_5h and max_running only
	Pause  *PauseLimits  `json:"pause,omitempty"`  // max_5h only
	// ResetBy (HH:MM, optional): the window applies only while the 5h window in
	// progress resets by the next RESET_BY, so night limits never spend a 5h window
	// that runs on into the working day. One not started yet resets 5h from now.
	ResetBy string `json:"reset_by,omitempty"`
}

// CurvePoint is the 7d launch limit at DAY days into the 7d window. Between points
// the limit is interpolated; before the first and after the last it is held.
type CurvePoint struct {
	Day   float64 `json:"day"`
	Max7d float64 `json:"max_7d"`
}

// Account is one way of paying for boxes.
type Account struct {
	// Kind: subscription (5h and 7d utilization, from Anthropic's headers). api and
	// enterprise are reserved: refused until built.
	Kind        string        `json:"kind"`
	Timezone    string        `json:"timezone,omitempty"` // IANA name; the host's when empty
	Launch      *LaunchLimits `json:"launch,omitempty"`
	Pause       *PauseLimits  `json:"pause,omitempty"`
	Windows     []TimeWindow  `json:"windows,omitempty"`
	WeeklyCurve []CurvePoint  `json:"weekly_curve,omitempty"`
}

// Effective is the limits for one box now: the launch and pause blocks after the
// account and its window, and where they came from.
type Effective struct {
	Launch      Launch
	Pause       Pause
	WeeklyCurve []CurvePoint // nil: the straight pace line from weekly_share
	Account     string       // "" when no accounts are declared
	Window      string       // the time window in force, or ""
	Held        string       // a window the clock is in but its reset_by held back, or ""
}

// For is the limits a box for PERSONA in PORTFOLIO runs under at NOW, with the 5h
// window in progress resetting at RESET5H (zero, or past: none in progress).
func (u *Usage) For(persona, portfolio string, now, reset5h time.Time) (*Effective, error) {
	e := &Effective{Launch: u.Launch, Pause: u.Pause}
	name := u.AccountOf(persona, portfolio)
	if name == "" {
		return e, nil
	}
	a, ok := u.Accounts[name]
	if !ok {
		return nil, fmt.Errorf("account %q is not in accounts", name)
	}
	e.Account = name
	e.Launch, e.Pause = overlay(e.Launch, e.Pause, a.Launch, a.Pause)
	e.WeeklyCurve = a.WeeklyCurve
	w, err := a.windowAt(now)
	if err != nil {
		return nil, fmt.Errorf("account %s: %w", name, err)
	}
	if w != nil {
		ok, err := a.resetsInTime(w, now, reset5h)
		if err != nil {
			return nil, fmt.Errorf("account %s: %w", name, err)
		}
		if ok {
			e.Window = w.Name
			e.Launch, e.Pause = overlay(e.Launch, e.Pause, w.Launch, w.Pause)
		} else {
			e.Held = w.Name
		}
	}
	return e, nil
}

// Resolve is a copy of the budget whose Launch and Pause are the limits a box for
// PERSONA in PORTFOLIO runs under at NOW (the 5h window in progress resetting at
// RESET5H, zero when unknown), with In saying where they came from. The launch gate,
// the pause watch and the status lines all read limits through it.
func (u *Usage) Resolve(persona, portfolio string, now, reset5h time.Time) (*Usage, error) {
	e, err := u.For(persona, portfolio, now, reset5h)
	if err != nil {
		return nil, err
	}
	c := *u
	c.Launch, c.Pause, c.In = e.Launch, e.Pause, e
	return &c, nil
}

// AccountOf is the account a box for PERSONA in PORTFOLIO runs on: the persona's,
// else the portfolio's, else the default. "" when no accounts are declared.
func (u *Usage) AccountOf(persona, portfolio string) string {
	if a := u.PersonaAccounts[persona]; a != "" {
		return a
	}
	if a := u.PortfolioAccounts[portfolio]; a != "" {
		return a
	}
	return u.DefaultAccount
}

func overlay(l Launch, p Pause, lo *LaunchLimits, po *PauseLimits) (Launch, Pause) {
	if lo != nil {
		if lo.Max5h != nil {
			l.Max5h = *lo.Max5h
		}
		if lo.WeeklyShare != nil {
			l.WeeklyShare = *lo.WeeklyShare
		}
		if lo.MaxRunning != nil {
			l.MaxRunning = *lo.MaxRunning
		}
	}
	if po != nil {
		if po.Max5h != nil {
			p.Max5h = *po.Max5h
		}
		if po.Max7d != nil {
			p.Max7d = *po.Max7d
		}
	}
	return l, p
}

func (a *Account) location() (*time.Location, error) {
	if a.Timezone == "" {
		return time.Local, nil
	}
	return time.LoadLocation(a.Timezone)
}

func clock(s string) (int, error) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, fmt.Errorf("%q is not HH:MM", s)
	}
	return t.Hour()*60 + t.Minute(), nil
}

// windowAt is the first of the account's windows NOW falls in, or nil.
func (a *Account) windowAt(now time.Time) (*TimeWindow, error) {
	if len(a.Windows) == 0 {
		return nil, nil
	}
	loc, err := a.location()
	if err != nil {
		return nil, err
	}
	t := now.In(loc)
	m := t.Hour()*60 + t.Minute()
	for i := range a.Windows {
		w := &a.Windows[i]
		from, err := clock(w.From)
		if err != nil {
			return nil, err
		}
		to, err := clock(w.To)
		if err != nil {
			return nil, err
		}
		if (from < to && m >= from && m < to) || (from >= to && (m >= from || m < to)) {
			return w, nil
		}
	}
	return nil, nil
}

// resetsInTime is whether window W's reset_by allows it: the 5h window in progress
// (or one starting now, when none is) resets by the next RESET_BY after NOW.
func (a *Account) resetsInTime(w *TimeWindow, now, reset5h time.Time) (bool, error) {
	if w.ResetBy == "" {
		return true, nil
	}
	by, err := clock(w.ResetBy)
	if err != nil {
		return false, err
	}
	loc, err := a.location()
	if err != nil {
		return false, err
	}
	t := now.In(loc)
	next := time.Date(t.Year(), t.Month(), t.Day(), by/60, by%60, 0, 0, loc)
	if !next.After(t) {
		next = next.AddDate(0, 0, 1)
	}
	if !reset5h.After(now) {
		reset5h = now.Add(5 * time.Hour)
	}
	return !reset5h.After(next), nil
}

// CurveAt is the weekly curve's 7d limit at DAY days into the window.
func CurveAt(curve []CurvePoint, day float64) float64 {
	if day <= curve[0].Day {
		return curve[0].Max7d
	}
	for i := 1; i < len(curve); i++ {
		if day <= curve[i].Day {
			a, b := curve[i-1], curve[i]
			return a.Max7d + (b.Max7d-a.Max7d)*(day-a.Day)/(b.Day-a.Day)
		}
	}
	return curve[len(curve)-1].Max7d
}

// CheckCapacity is what is wrong with the accounts, their windows and curves, and
// the limits they resolve to: an empty list when nothing is.
func (u *Usage) CheckCapacity() []string {
	var errs []string
	bad := func(format string, a ...any) { errs = append(errs, fmt.Sprintf(format, a...)) }
	if len(u.Accounts) == 0 {
		if u.DefaultAccount != "" || len(u.PortfolioAccounts) > 0 || len(u.PersonaAccounts) > 0 {
			bad("default_account, portfolio_accounts and persona_accounts need accounts")
		}
		return errs
	}
	if u.DefaultAccount == "" {
		bad("accounts need default_account")
	}
	for _, ref := range refs(u) {
		if _, ok := u.Accounts[ref]; !ok {
			bad("account %q is named but not in accounts", ref)
		}
	}
	names := make([]string, 0, len(u.Accounts))
	for n := range u.Accounts {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		a := u.Accounts[n]
		if a == nil {
			bad("accounts.%s is empty", n)
			continue
		}
		switch a.Kind {
		case "subscription":
		case "api", "enterprise":
			bad("accounts.%s: kind %s is not built yet (budgets by spend, not windows)", n, a.Kind)
		default:
			bad("accounts.%s: kind %q; want subscription", n, a.Kind)
		}
		if _, err := a.location(); err != nil {
			bad("accounts.%s: timezone: %v", n, err)
		}
		l, p := overlay(u.Launch, u.Pause, a.Launch, a.Pause)
		checkLimits(bad, "accounts."+n, l, p)
		for i, w := range a.Windows {
			at := fmt.Sprintf("accounts.%s.windows[%d] (%s)", n, i, w.Name)
			if w.Name == "" {
				bad("%s: needs a name", at)
			}
			if _, err := clock(w.From); err != nil {
				bad("%s: from: %v", at, err)
			}
			if _, err := clock(w.To); err != nil {
				bad("%s: to: %v", at, err)
			}
			if w.ResetBy != "" {
				if _, err := clock(w.ResetBy); err != nil {
					bad("%s: reset_by: %v", at, err)
				}
			}
			// The weekly rules hold in every window.
			if w.Launch != nil && w.Launch.WeeklyShare != nil {
				bad("%s: weekly_share is the account's, not a window's", at)
			}
			if w.Pause != nil && w.Pause.Max7d != nil {
				bad("%s: pause.max_7d is the account's, not a window's", at)
			}
			wl, wp := overlay(l, p, w.Launch, w.Pause)
			checkLimits(bad, at, wl, wp)
		}
		for i, c := range a.WeeklyCurve {
			if c.Day < 0 || c.Day > 7 {
				bad("accounts.%s.weekly_curve[%d]: day %g is outside 0..7", n, i, c.Day)
			}
			if c.Max7d <= 0 || c.Max7d > 1 {
				bad("accounts.%s.weekly_curve[%d]: max_7d must be a fraction in (0, 1]", n, i)
			}
			if i > 0 && c.Day <= a.WeeklyCurve[i-1].Day {
				bad("accounts.%s.weekly_curve: days must rise", n)
			}
			if c.Max7d >= p.Max7d {
				bad("accounts.%s.weekly_curve[%d]: max_7d %g must be below pause.max_7d %g", n, i, c.Max7d, p.Max7d)
			}
		}
	}
	return errs
}

func refs(u *Usage) []string {
	var out []string
	if u.DefaultAccount != "" {
		out = append(out, u.DefaultAccount)
	}
	for _, m := range []map[string]string{u.PortfolioAccounts, u.PersonaAccounts} {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			out = append(out, m[k])
		}
	}
	return out
}

func checkLimits(bad func(string, ...any), at string, l Launch, p Pause) {
	for _, f := range []struct {
		k string
		v float64
	}{{"launch.max_5h", l.Max5h}, {"launch.weekly_share", l.WeeklyShare}, {"pause.max_5h", p.Max5h},
		{"pause.max_7d", p.Max7d}} {
		if f.v <= 0 || f.v > 1 {
			bad("%s: %s must be a fraction in (0, 1]", at, f.k)
		}
	}
	// Pausing below the launch limit would stop boxes the gate just let start.
	if p.Max5h <= l.Max5h {
		bad("%s: pause.max_5h %g must be above launch.max_5h %g", at, p.Max5h, l.Max5h)
	}
	if p.Max7d <= l.WeeklyShare {
		bad("%s: pause.max_7d %g must be above launch.weekly_share %g", at, p.Max7d, l.WeeklyShare)
	}
	if l.MaxRunning < 0 {
		bad("%s: launch.max_running must not be negative", at)
	}
}

// Describe is the account and window, for status lines: "" without accounts.
func (e *Effective) Describe() string {
	if e.Account == "" {
		return ""
	}
	parts := []string{"account " + e.Account}
	if e.Window != "" {
		parts = append(parts, "window "+e.Window)
	}
	if e.Held != "" {
		parts = append(parts, "window "+e.Held+" held: the 5h window resets past its reset_by")
	}
	return strings.Join(parts, ", ")
}
