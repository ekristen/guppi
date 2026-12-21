package usage

import (
	"encoding/json"
	"fmt"
)

// Windows' names, as the headers and the ledger have them.
var windowNames = []string{"5h", "7d"}

// WindowReading is one window's (utilization, reset) from one response; either
// may be missing. It is a JSON pair, [util, reset].
type WindowReading struct {
	Util  *float64
	Reset *float64
}

// MarshalJSON writes [util, reset].
func (w WindowReading) MarshalJSON() ([]byte, error) {
	return json.Marshal([2]*float64{w.Util, w.Reset})
}

// UnmarshalJSON reads [util, reset].
func (w *WindowReading) UnmarshalJSON(b []byte) error {
	var p []*float64
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	if len(p) > 0 {
		w.Util = p[0]
	}
	if len(p) > 1 {
		w.Reset = p[1]
	}
	return nil
}

// TimedReading is one response's window readings and when it came: a JSON pair,
// [unix_seconds, {"5h": [util, reset], "7d": [util, reset]}], as the box log keeps it.
type TimedReading struct {
	At      float64
	Windows map[string]WindowReading
}

// MarshalJSON writes [at, windows].
func (t TimedReading) MarshalJSON() ([]byte, error) { return json.Marshal([]any{t.At, t.Windows}) }

// UnmarshalJSON reads [at, windows].
func (t *TimedReading) UnmarshalJSON(b []byte) error {
	var p []json.RawMessage
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	if len(p) != 2 {
		return fmt.Errorf("a reading is [time, windows], not %d values", len(p))
	}
	if err := json.Unmarshal(p[0], &t.At); err != nil {
		return err
	}
	return json.Unmarshal(p[1], &t.Windows)
}
