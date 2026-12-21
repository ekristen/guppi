package usage

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// FmtK is a token count, short: 1.23M, 4.5k, 812.
func FmtK(n float64) string {
	switch {
	case n >= 1e6:
		return fmt.Sprintf("%.2fM", n/1e6)
	case n >= 1e3:
		return fmt.Sprintf("%.1fk", n/1e3)
	case n == math.Trunc(n):
		return strconv.FormatInt(int64(n), 10)
	}
	return strconv.FormatFloat(n, 'f', -1, 64)
}

// fmtKFloat is FmtK of a quotient, as Python prints a float under 1000 ("3.0").
func fmtKFloat(n float64) string {
	if n >= 1e3 {
		return FmtK(n)
	}
	s := strconv.FormatFloat(n, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}

// percent is Python's {:.0%}.
func percent(u float64) string { return fmt.Sprintf("%.0f%%", u*100) }

// pct is Python's f"{round(u * 100)}%" (round half to even).
func pct(u float64) string { return fmt.Sprintf("%d%%", int64(math.RoundToEven(u*100))) }

// local is a reset time as the reasons print it: "Mon 15:04", or "?".
func local(t time.Time) string {
	if t.IsZero() {
		return "?"
	}
	return t.Local().Format("Mon 15:04")
}

// isoUTC is Python's datetime.fromtimestamp(t, timezone.utc).isoformat().
func isoUTC(t time.Time) string {
	t = t.UTC()
	if us := t.Nanosecond() / 1000; us != 0 {
		return t.Format("2006-01-02T15:04:05") + fmt.Sprintf(".%06d", us) + "+00:00"
	}
	return t.Format("2006-01-02T15:04:05") + "+00:00"
}

// isoUnix is isoUTC of unix seconds.
func isoUnix(sec float64) string {
	whole, frac := math.Modf(sec)
	return isoUTC(time.Unix(int64(whole), int64(math.Round(frac*1e6))*1000))
}

func unixOf(t time.Time) float64 { return float64(t.UnixNano()) / 1e9 }

func timeOf(sec float64) time.Time {
	whole, frac := math.Modf(sec)
	return time.Unix(int64(whole), int64(frac*1e9))
}

// nowISO is the current UTC time to the second, as Python's isoformat(timespec="seconds").
func nowISO() string { return time.Now().UTC().Format("2006-01-02T15:04:05") + "+00:00" }

func round(x float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.RoundToEven(x*p) / p
}
