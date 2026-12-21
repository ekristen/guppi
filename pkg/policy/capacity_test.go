package policy

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const capacityJSON = `{
  "launch": {"max_5h": 0.60, "weekly_share": 0.50, "max_running": 3},
  "pause": {"max_5h": 0.85, "max_7d": 0.80, "method": "interrupt"},
  "accounts": {
    "max": {
      "kind": "subscription",
      "timezone": "America/Denver",
      "windows": [
        {"name": "night", "from": "01:00", "to": "05:00",
         "launch": {"max_5h": 0.90, "max_running": 4}, "pause": {"max_5h": 0.95}},
        {"name": "late", "from": "22:00", "to": "01:00", "launch": {"max_5h": 0.75}}
      ],
      "weekly_curve": [{"day": 0, "max_7d": 0.10}, {"day": 3, "max_7d": 0.40}, {"day": 7, "max_7d": 0.70}]
    },
    "other": {"kind": "subscription", "launch": {"max_running": 1}}
  },
  "default_account": "max",
  "portfolio_accounts": {"initech": "other"},
  "persona_accounts": {"bill": "other"}
}`

func loadCap(t *testing.T, s string) *Usage {
	t.Helper()
	u := Usage{Launch: Launch{Max5h: 0.6, WeeklyShare: 0.5, MaxRunning: 3}, Pause: Pause{Max5h: 0.85, Max7d: 0.8}}
	require.NoError(t, json.Unmarshal([]byte(s), &u))
	return &u
}

func denver(t *testing.T, hhmm string) time.Time {
	t.Helper()
	loc, err := time.LoadLocation("America/Denver")
	require.NoError(t, err)
	at, err := time.ParseInLocation("2006-01-02 15:04", "2026-12-14 "+hhmm, loc)
	require.NoError(t, err)
	return at
}

func TestCapacityResolve(t *testing.T) {
	u := loadCap(t, capacityJSON)
	require.Empty(t, u.CheckCapacity())

	cases := []struct {
		persona, portfolio, at string
		account, window        string
		max5h, pause5h         float64
		running                int
	}{
		{"bob", "lab", "12:00", "max", "", 0.60, 0.85, 3},
		{"bob", "lab", "01:00", "max", "night", 0.90, 0.95, 4},
		{"bob", "lab", "04:59", "max", "night", 0.90, 0.95, 4},
		{"bob", "lab", "05:00", "max", "", 0.60, 0.85, 3},
		{"bob", "lab", "23:30", "max", "late", 0.75, 0.85, 3}, // crosses midnight
		{"bob", "lab", "00:30", "max", "late", 0.75, 0.85, 3},
		{"bob", "initech", "02:00", "other", "", 0.60, 0.85, 1}, // portfolio's account
		{"bill", "lab", "02:00", "other", "", 0.60, 0.85, 1},    // persona beats portfolio
	}
	for _, c := range cases {
		r, err := u.Resolve(c.persona, c.portfolio, denver(t, c.at), time.Time{})
		require.NoError(t, err)
		name := c.persona + "/" + c.portfolio + "@" + c.at
		assert.Equal(t, c.account, r.In.Account, name)
		assert.Equal(t, c.window, r.In.Window, name)
		assert.InDelta(t, c.max5h, r.Launch.Max5h, 1e-9, name)
		assert.InDelta(t, c.pause5h, r.Pause.Max5h, 1e-9, name)
		assert.Equal(t, c.running, r.Launch.MaxRunning, name)
		assert.InDelta(t, 0.80, r.Pause.Max7d, 1e-9, "the weekly pause holds in every window: "+name)
	}
	// The file itself is untouched by resolving.
	assert.InDelta(t, 0.60, u.Launch.Max5h, 1e-9)
}

func TestCapacityNoAccounts(t *testing.T) {
	u := loadCap(t, `{}`)
	require.Empty(t, u.CheckCapacity())
	r, err := u.Resolve("bob", "lab", time.Now(), time.Time{})
	require.NoError(t, err)
	assert.Empty(t, r.In.Account)
	assert.Empty(t, r.In.Describe())
	assert.Nil(t, r.In.WeeklyCurve)
	assert.InDelta(t, 0.60, r.Launch.Max5h, 1e-9)
}

func TestCurveAt(t *testing.T) {
	c := []CurvePoint{{0, 0.10}, {3, 0.40}, {7, 0.70}}
	for day, want := range map[float64]float64{-1: 0.10, 0: 0.10, 1.5: 0.25, 3: 0.40, 5: 0.55, 7: 0.70, 9: 0.70} {
		assert.InDelta(t, want, CurveAt(c, day), 1e-9, "day %g", day)
	}
}

func TestCheckCapacity(t *testing.T) {
	bad := map[string]string{
		"no default":            `{"accounts": {"a": {"kind": "subscription"}}}`,
		"unknown account":       `{"accounts": {"a": {"kind": "subscription"}}, "default_account": "a", "persona_accounts": {"bob": "b"}}`,
		"api not built":         `{"accounts": {"a": {"kind": "api"}}, "default_account": "a"}`,
		"bad kind":              `{"accounts": {"a": {"kind": "free"}}, "default_account": "a"}`,
		"bad timezone":          `{"accounts": {"a": {"kind": "subscription", "timezone": "Mars/Base"}}, "default_account": "a"}`,
		"bad clock":             `{"accounts": {"a": {"kind": "subscription", "windows": [{"name": "n", "from": "25:00", "to": "05:00"}]}}, "default_account": "a"}`,
		"window weekly":         `{"accounts": {"a": {"kind": "subscription", "windows": [{"name": "n", "from": "01:00", "to": "05:00", "launch": {"weekly_share": 0.9}}]}}, "default_account": "a"}`,
		"window pause 7d":       `{"accounts": {"a": {"kind": "subscription", "windows": [{"name": "n", "from": "01:00", "to": "05:00", "pause": {"max_7d": 0.9}}]}}, "default_account": "a"}`,
		"window pause < launch": `{"accounts": {"a": {"kind": "subscription", "windows": [{"name": "n", "from": "01:00", "to": "05:00", "launch": {"max_5h": 0.9}}]}}, "default_account": "a"}`,
		"curve falls back":      `{"accounts": {"a": {"kind": "subscription", "weekly_curve": [{"day": 3, "max_7d": 0.3}, {"day": 2, "max_7d": 0.4}]}}, "default_account": "a"}`,
		"curve over pause":      `{"accounts": {"a": {"kind": "subscription", "weekly_curve": [{"day": 7, "max_7d": 0.85}]}}, "default_account": "a"}`,
		"mapping, no accounts":  `{"default_account": "a"}`,
	}
	for name, s := range bad {
		errs := loadCap(t, s).CheckCapacity()
		assert.NotEmpty(t, errs, name)
		t.Logf("%s: %s", name, strings.Join(errs, "; "))
	}
}

func TestResetBy(t *testing.T) {
	u := loadCap(t, `{
  "launch": {"max_5h": 0.40, "weekly_share": 0.50, "max_running": 3},
  "accounts": {"max": {"kind": "subscription", "timezone": "America/Denver",
    "windows": [{"name": "night", "from": "23:00", "to": "06:00", "reset_by": "08:00",
      "launch": {"max_5h": 0.70, "max_running": 5}, "pause": {"max_5h": 0.75}}]}},
  "default_account": "max"}`)
	require.Empty(t, u.CheckCapacity())
	night := func(at string, reset time.Time) *Usage {
		r, err := u.Resolve("bob", "lab", denver(t, at), reset)
		require.NoError(t, err)
		return r
	}
	// 23:30, a 5h window in progress resetting 02:00: night.
	r := night("23:30", denver(t, "23:30").Add(150*time.Minute))
	assert.Equal(t, "night", r.In.Window)
	assert.InDelta(t, 0.70, r.Launch.Max5h, 1e-9)
	assert.Equal(t, 5, r.Launch.MaxRunning)
	// 02:00, none in progress: one starting now resets 07:00, by 08:00: night.
	r = night("02:00", time.Time{})
	assert.Equal(t, "night", r.In.Window)
	// 04:00, none in progress: one starting now would reset 09:00: day limits.
	r = night("04:00", time.Time{})
	assert.Empty(t, r.In.Window)
	assert.Equal(t, "night", r.In.Held)
	assert.InDelta(t, 0.40, r.Launch.Max5h, 1e-9)
	assert.Equal(t, 3, r.Launch.MaxRunning)
	assert.Contains(t, r.In.Describe(), "held")
	// 04:00, one in progress resetting 07:30: night still.
	r = night("04:00", denver(t, "07:30"))
	assert.Equal(t, "night", r.In.Window)
	// 05:30, one in progress resetting 10:00: day.
	r = night("05:30", denver(t, "10:00"))
	assert.Empty(t, r.In.Window)
	// 12:00: day, nothing held.
	r = night("12:00", time.Time{})
	assert.Empty(t, r.In.Window)
	assert.Empty(t, r.In.Held)
}
