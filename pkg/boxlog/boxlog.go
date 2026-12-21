// Package boxlog is the lab's own record of its persona boxes, shared with
// scripts/boxlog.py: one JSON object per line in $STATE/boxes.jsonl.
//
// Discobox purges an archived box once the project's archive retention runs out,
// and the proxy's record of its requests goes with it. The dispatcher reads its
// history from box tags and the usage report reads each box's requests, so both
// would forget a run that outlives the retention. This file keeps what they need:
//
//	{"kind": "box", "id", "persona", "stage", "event", "item", "at"}
//	{"kind": "usage", "id", "at", "total", "models", "readings"}
package boxlog

import (
	"bufio"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/ekristen/guppi/pkg/config"
)

// Tags are the box tags the log keeps.
var Tags = []string{"persona", "stage", "event", "item"}

// Entry is one line of the log. Box entries use the tag fields; usage entries
// Total, Models and Readings (kept raw: the usage package reads them).
type Entry struct {
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	At      string `json:"at"`
	Persona string `json:"persona,omitempty"`
	Stage   string `json:"stage,omitempty"`
	Event   string `json:"event,omitempty"`
	Item    string `json:"item,omitempty"`

	Total    json.RawMessage `json:"total,omitempty"`
	Models   json.RawMessage `json:"models,omitempty"`
	Readings json.RawMessage `json:"readings,omitempty"`
}

// boxLine keeps every tag key on a box line, empty or not, as boxlog.py writes it.
type boxLine struct {
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	At      string `json:"at"`
	Persona string `json:"persona"`
	Stage   string `json:"stage"`
	Event   string `json:"event"`
	Item    string `json:"item"`
}

var mu sync.Mutex

// Path is the log's file.
func Path() string { return filepath.Join(config.StateDir(), "boxes.jsonl") }

// Entries is every entry of kind (or all, for ""), oldest first; a line that
// doesn't parse is skipped.
func Entries(kind string) ([]Entry, error) {
	f, err := os.Open(Path())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Entry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 64*1024*1024)
	for sc.Scan() {
		var e Entry
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		if kind == "" || e.Kind == kind {
			out = append(out, e)
		}
	}
	return out, sc.Err()
}

// Append writes one entry.
func Append(v any) error {
	mu.Lock()
	defer mu.Unlock()
	if err := os.MkdirAll(config.StateDir(), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(Path(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(b, '\n'))
	return err
}

// Launches is every box entry by id.
func Launches() (map[string]Entry, error) {
	es, err := Entries("box")
	if err != nil {
		return nil, err
	}
	out := make(map[string]Entry, len(es))
	for _, e := range es {
		if e.ID != "" {
			out[e.ID] = e
		}
	}
	return out, nil
}

// NoteBox logs a box once. It reports whether the box was new.
func NoteBox(id, at string, tags map[string]string) (bool, error) {
	if id == "" {
		return false, nil
	}
	known, err := Launches()
	if err != nil {
		return false, err
	}
	if _, ok := known[id]; ok {
		return false, nil
	}
	return true, Append(boxLine{Kind: "box", ID: id, At: at, Persona: tags["persona"], Stage: tags["stage"],
		Event: tags["event"], Item: tags["item"]})
}

// Usage is the box's newest captured usage entry, or nil.
func Usage(id string) (*Entry, error) {
	es, err := Entries("usage")
	if err != nil {
		return nil, err
	}
	var found *Entry
	for i := range es {
		if es[i].ID == id {
			found = &es[i]
		}
	}
	return found, nil
}
