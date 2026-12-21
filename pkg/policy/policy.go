// Package policy reads the portfolio's autonomy policy (the policy: block of
// portfolios/<portfolio>.yaml, over any file it extends) and the usage
// budget (usage.json). Both are read fresh on every use: the operator edits them while the
// dispatcher runs.
package policy

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/ekristen/guppi/pkg/config"
)

// Merge is the merge gate's section.
type Merge struct {
	Enabled       bool     `yaml:"enabled"`
	Method        string   `yaml:"method"`
	Authors       []string `yaml:"authors"`
	Repos         []string `yaml:"repos"`
	ExcludeRepos  []string `yaml:"exclude_repos"`
	RequireChecks *bool    `yaml:"require_checks"`
}

// Lab is the portfolio's policy (policy/<portfolio>.yaml), the parts the
// dispatcher reads.
type Lab struct {
	Portfolio       string   `yaml:"portfolio"`
	Mode            any      `yaml:"mode"`
	Paused          bool     `yaml:"paused"`
	MaxInFlight     int      `yaml:"max_in_flight"`
	Checkouts       string   `yaml:"checkouts"`
	HumanReviewer   string   `yaml:"human_reviewer"`
	ProtectedPaths  []string `yaml:"protected_paths"`
	DependencyBots  []string `yaml:"dependency_bots"`
	DependencyFiles []string `yaml:"dependency_files"`
	SendBacks       struct {
		MaxRounds int `yaml:"max_rounds"`
	} `yaml:"send_backs"`
	Merge     *Merge     `yaml:"merge"`
	FoundBugs *FoundBugs `yaml:"found_bugs"`
	Intake    *Intake    `yaml:"intake"`
	Community *Community `yaml:"community"`
	// TrustedCode is whose PRs are the team's; unset, the operator's approvers.
	TrustedCode []string `yaml:"trusted_code"`
	Authorize   struct {
		Classes        []string `yaml:"classes"`
		TrustedAuthors []string `yaml:"trusted_authors"`
	} `yaml:"authorize"`
}

// Intake is how new issues enter the pipeline.
//
//	label:   only when a person adds status/triage (the default).
//	trusted: the dispatcher adds status/triage to new issues from trusted_authors.
//	all:     the dispatcher adds it to every new issue, up to max_per_day.
//
// "New" is opened at or after since, and never in a status before: an issue someone
// took out of the pipeline isn't put back.
type Intake struct {
	Mode      string `yaml:"mode"`
	MaxPerDay int    `yaml:"max_per_day"`
	Since     string `yaml:"since"` // RFC 3339, or a date (YYYY-MM-DD, UTC)
}

// Resolve is the intake's mode and start, or why it is unusable. Nil is label.
func (i *Intake) Resolve() (string, time.Time, error) {
	if i == nil || i.Mode == "" || i.Mode == "label" {
		return "label", time.Time{}, nil
	}
	if i.Mode != "trusted" && i.Mode != "all" {
		return "", time.Time{}, fmt.Errorf("intake.mode is %q; want label, trusted or all", i.Mode)
	}
	if i.Mode == "all" && i.MaxPerDay <= 0 {
		return "", time.Time{}, fmt.Errorf("intake.mode all needs max_per_day")
	}
	since, err := time.Parse(time.RFC3339, i.Since)
	if err != nil {
		if since, err = time.Parse("2006-01-02", i.Since); err != nil {
			return "", time.Time{}, fmt.Errorf("intake.mode %s needs since (RFC 3339 or YYYY-MM-DD), not %q", i.Mode, i.Since)
		}
	}
	return i.Mode, since, nil
}

// Community is how a PR from outside the team (no roster account, not in
// trusted_code) comes to be reviewed.
//
//	requested: only when an approver adds review/requested to it (the default).
//	auto:      every outside PR opened at or after since, without the label.
//
// Either way the reviewer gives each head a safety read first, and the PR runs
// (QA) only once an approver has added review/requested. Auto never takes a PR
// by a login in ignore (a bot such as renovate[bot]); an approver's label still
// does.
type Community struct {
	Mode   string   `yaml:"mode"`
	Since  string   `yaml:"since"`  // RFC 3339, or a date (YYYY-MM-DD, UTC)
	Ignore []string `yaml:"ignore"` // logins, matched without case
}

// Ignores is whether auto leaves LOGIN's PRs alone.
func (c *Community) Ignores(login string) bool {
	return c != nil && slices.ContainsFunc(c.Ignore, func(l string) bool { return strings.EqualFold(l, login) })
}

// Resolve is whether outside PRs are tracked without the label, and from when,
// or why the setting is unusable. Nil is requested.
func (c *Community) Resolve() (bool, time.Time, error) {
	if c == nil || c.Mode == "" || c.Mode == "requested" {
		return false, time.Time{}, nil
	}
	if c.Mode != "auto" {
		return false, time.Time{}, fmt.Errorf("community.mode is %q; want requested or auto", c.Mode)
	}
	since, err := time.Parse(time.RFC3339, c.Since)
	if err != nil {
		if since, err = time.Parse("2006-01-02", c.Since); err != nil {
			return false, time.Time{}, fmt.Errorf("community.mode auto needs since (RFC 3339 or YYYY-MM-DD), not %q", c.Since)
		}
	}
	return true, since, nil
}

// FoundBugs limits how far bugs found along the way are authorized on their own.
// Absent: no limit. Zero in a field: that limit is off.
type FoundBugs struct {
	// MaxDepth: a found bug deeper than this (found while fixing a found bug, at
	// depth 2) waits for the operator with needs/decision.
	MaxDepth int `yaml:"max_depth"`
	// MaxPerDay: found bugs authorized in the portfolio in the last 24 hours.
	MaxPerDay int `yaml:"max_per_day"`
}

// ModeOn is whether mode is on (`on` or true).
func (l *Lab) ModeOn() bool {
	switch v := l.Mode.(type) {
	case bool:
		return v
	case string:
		return v == "on"
	}
	return false
}

// ModeString is mode as written.
func (l *Lab) ModeString() string {
	switch v := l.Mode.(type) {
	case bool:
		if v {
			return "on"
		}
		return "off"
	case string:
		return v
	}
	return "?"
}

// MaxRounds is the send-back cap (3 when unset).
func (l *Lab) MaxRounds() int {
	if l.SendBacks.MaxRounds > 0 {
		return l.SendBacks.MaxRounds
	}
	return 3
}

// MergeMethod is the merge method (squash when unset).
func (l *Lab) MergeMethod() string {
	if l.Merge != nil && l.Merge.Method != "" {
		return l.Merge.Method
	}
	return "squash"
}

// CheckoutMode is checkouts (pool when unset).
func (l *Lab) CheckoutMode() string {
	if l.Checkouts == "" {
		return "pool"
	}
	return l.Checkouts
}

// Load reads the portfolio's policy (ReadEffective).
func Load() (*Lab, error) {
	b, err := ReadEffective(config.Root(), config.Portfolio())
	if err != nil {
		return nil, err
	}
	var l Lab
	if err := yaml.Unmarshal(b, &l); err != nil {
		return nil, fmt.Errorf("%s policy: %w", config.PolicyFile(), err)
	}
	l.HumanReviewer = strings.Trim(l.HumanReviewer, `"'`)
	return &l, nil
}

var pausedLine = regexp.MustCompile(`(?m)^([ \t]+)paused:[ \t]*\S+`)

// SetPaused rewrites the `paused:` line of the portfolio's policy block in place,
// keeping every comment. It is the TUI's one write: the operator's own switch.
func SetPaused(paused bool) error {
	path := config.PolicyFile()
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if n := len(pausedLine.FindAll(b, -1)); n != 1 {
		return fmt.Errorf("%s has %d paused: lines in its policy block; want 1", path, n)
	}
	out := pausedLine.ReplaceAll(b, []byte(fmt.Sprintf("${1}paused: %t", paused)))
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	tmp := path + ".guppi.tmp"
	if err := os.WriteFile(tmp, out, st.Mode().Perm()); err != nil { //nolint:gosec // the path is the configured root's policy file
		return err
	}
	return os.Rename(tmp, path)
}

// Launch is the usage budget's launch limits.
type Launch struct {
	Max5h       float64 `json:"max_5h"`
	WeeklyShare float64 `json:"weekly_share"`
	MaxRunning  int     `json:"max_running"`
}

// Pause is the usage budget's pause limits.
type Pause struct {
	Max5h  float64 `json:"max_5h"`
	Max7d  float64 `json:"max_7d"`
	Method string  `json:"method"`
}

// Usage is policy/usage.json.
type Usage struct {
	Launch       Launch         `json:"launch"`
	Pause        Pause          `json:"pause"`
	StaleMinutes float64        `json:"stale_minutes"`
	Priority     map[string]int `json:"priority"`

	// Capacity (capacity.go): accounts, and which one a box runs on.
	Accounts          map[string]*Account `json:"accounts,omitempty"`
	DefaultAccount    string              `json:"default_account,omitempty"`
	PortfolioAccounts map[string]string   `json:"portfolio_accounts,omitempty"`
	PersonaAccounts   map[string]string   `json:"persona_accounts,omitempty"`

	// In is set on a resolved copy (Resolve): the account, window and weekly curve
	// its Launch and Pause came from. Nil on the file as read.
	In *Effective `json:"-"`
}

// LoadUsage reads policy/usage.json, filling claude-usage's defaults.
func LoadUsage() (*Usage, error) {
	b, err := os.ReadFile(config.UsageConfigPath())
	if err != nil {
		return nil, err
	}
	u, err := LoadUsageFrom(b)
	if err != nil {
		return nil, err
	}
	// A broken capacity setting refuses every launch (the gate reads this), rather
	// than letting boxes start under limits nobody meant.
	if errs := u.CheckCapacity(); len(errs) > 0 {
		return nil, fmt.Errorf("%s: %s", config.UsageConfigPath(), strings.Join(errs, "; "))
	}
	return u, nil
}

// LoadUsageFrom is the budget in B with claude-usage's defaults filled, unchecked.
func LoadUsageFrom(b []byte) (*Usage, error) {
	u := Usage{
		Launch:       Launch{Max5h: 0.6, WeeklyShare: 0.5, MaxRunning: 3},
		Pause:        Pause{Max5h: 0.85, Max7d: 0.8, Method: "interrupt"},
		StaleMinutes: 30,
	}
	if err := json.Unmarshal(b, &u); err != nil {
		return nil, fmt.Errorf("%s: %w", config.UsageConfigPath(), err)
	}
	if u.Priority == nil {
		u.Priority = map[string]int{}
	}
	return &u, nil
}

// PriorityOf is a persona's pause priority (lower is paused first).
func (u *Usage) PriorityOf(persona string) int {
	if p, ok := u.Priority[persona]; ok {
		return p
	}
	if p, ok := u.Priority["default"]; ok {
		return p
	}
	return 5
}
