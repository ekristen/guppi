package discobox

import (
	"bytes"
	"encoding/json"
	"time"
)

// LooseTime is a timestamp from discobox's JSON that never fails the decode: an
// empty, null or unparseable value is the zero time. One odd box must not stop
// the listing, since the usage gate refuses every launch when it can't list.
type LooseTime struct{ time.Time }

// UnmarshalJSON reads an RFC 3339 string, and anything else as zero.
func (t *LooseTime) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) != nil {
		t.Time = time.Time{}
		return nil
	}
	p, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		p = time.Time{}
	}
	t.Time = p
	return nil
}

// LooseTags are a box's tags; a value that isn't a string is kept as its JSON text.
type LooseTags map[string]string

// UnmarshalJSON reads an object of tags, and anything else as no tags.
func (t *LooseTags) UnmarshalJSON(b []byte) error {
	var raw map[string]json.RawMessage
	if json.Unmarshal(b, &raw) != nil {
		*t = nil
		return nil
	}
	out := LooseTags{}
	for k, v := range raw {
		var s string
		switch {
		case bytes.Equal(bytes.TrimSpace(v), []byte("null")):
		case json.Unmarshal(v, &s) == nil:
			out[k] = s
		default:
			out[k] = string(v)
		}
	}
	*t = out
	return nil
}
