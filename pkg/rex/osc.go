// Package rex speaks the Program Status Protocol (OSC 7501): a terminal escape
// sequence by which a program tells its terminal what it is doing (idle, working,
// blocked on the user, done, error) and why. Rex shows it as tab spinners and
// session-picker markers; other terminals ignore an OSC they don't know, so it is
// always safe to send.
//
// Spec: https://www.superlogical.com/rex/docs/build/program-status (revision 0.4).
package rex

import (
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// States.
const (
	Idle    = "idle"
	Working = "working"
	Done    = "done"
	Blocked = "blocked"
	Error   = "error"
)

// Kinds, with Blocked only.
const (
	Permission = "permission"
	Question   = "question"
	Auth       = "auth"
)

// Limits from the spec, in bytes.
const (
	MaxSequence = 4096
	MaxMsg      = 2048 // decoded
	MaxTitle    = 192  // decoded
	MaxID       = 128
	MaxRecords  = 64 // what a terminal must support; we never emit more
)

const (
	osc = "\x1b]7501;"
	st  = "\x1b\\"
)

// Query asks the terminal whether it supports the protocol.
const Query = osc + "?" + st

// ClearAll removes every record this terminal holds.
const ClearAll = osc + "state=clear" + st

var (
	segment = regexp.MustCompile(`^[A-Za-z0-9_.+-]{1,32}$`)
	appRe   = segment
)

// Record is one record's report. ID "" is the root record.
type Record struct {
	ID    string
	State string
	Kind  string
	App   string
	Title string
	Msg   string
	// Progress is a percentage, sent only when HasProgress is set (absent means
	// indeterminate).
	Progress    int
	HasProgress bool
}

// ValidID reports whether id fits the spec's grammar.
func ValidID(id string) bool {
	if id == "" {
		return true
	}
	if len(id) > MaxID {
		return false
	}
	parts := strings.Split(id, "/")
	if len(parts) > 8 {
		return false
	}
	for _, p := range parts {
		if !segment.MatchString(p) {
			return false
		}
	}
	return true
}

var badSegChar = regexp.MustCompile(`[^A-Za-z0-9_.+-]`)

// Segment turns any string into a valid id segment.
func Segment(s string) string {
	s = badSegChar.ReplaceAllString(s, "_")
	if len(s) > 32 {
		s = s[:32]
	}
	if s == "" {
		s = "_"
	}
	return s
}

// Clean removes what the spec refuses in text (control characters) and what it
// says to disarm (bidi overrides, invisible formatting), and cuts it to max bytes
// on a rune boundary.
func Clean(s string, maxBytes int) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(' ')
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
		case unicode.Is(unicode.Cf, r): // bidi overrides, zero-width and other format chars
		case r == utf8.RuneError:
		default:
			b.WriteRune(r)
		}
	}
	out := strings.TrimSpace(b.String())
	if len(out) <= maxBytes {
		return out
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(out[cut]) {
		cut--
	}
	return out[:cut]
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

// Encode is the record's report sequence.
func (r Record) Encode() (string, error) {
	switch r.State {
	case Idle, Working, Done, Blocked, Error:
	default:
		return "", fmt.Errorf("rex: unknown state %q", r.State)
	}
	if !ValidID(r.ID) {
		return "", fmt.Errorf("rex: bad id %q", r.ID)
	}
	pairs := []string{"state=" + r.State}
	if r.ID != "" {
		pairs = append(pairs, "id="+r.ID)
	}
	if r.State == Blocked && r.Kind != "" {
		pairs = append(pairs, "kind="+r.Kind)
	}
	if (r.State == Working || r.State == Blocked) && r.HasProgress && r.Progress >= 0 && r.Progress <= 100 {
		pairs = append(pairs, "progress="+strconv.Itoa(r.Progress))
	}
	if r.App != "" {
		if !appRe.MatchString(r.App) {
			return "", fmt.Errorf("rex: bad app %q", r.App)
		}
		pairs = append(pairs, "app="+r.App)
	}
	if t := Clean(r.Title, MaxTitle); t != "" {
		pairs = append(pairs, "title="+b64(t))
	}
	if m := Clean(r.Msg, MaxMsg); m != "" {
		pairs = append(pairs, "msg="+b64(m))
	}
	seq := osc + strings.Join(pairs, ":") + st
	if len(seq) > MaxSequence {
		return "", errors.New("rex: sequence over 4096 bytes")
	}
	return seq, nil
}

// ClearID removes one record and every record beneath it.
func ClearID(id string) string {
	if id == "" || !ValidID(id) {
		return ""
	}
	return osc + "state=clear:id=" + id + st
}
