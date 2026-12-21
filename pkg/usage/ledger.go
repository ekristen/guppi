package usage

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/ekristen/guppi/pkg/config"
)

// AppendLedger appends a run report to the ledger.
func AppendLedger(rep *RunReport) error {
	path := config.LedgerPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(rep)
	if err != nil {
		return err
	}
	b = asciiJSON(b)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(b, '\n'))
	return err
}

// LedgerEntries are the recorded runs, the newest record per item, oldest first;
// since and until (ISO strings, compared as strings) keep only those recorded in
// [since, until).
func LedgerEntries(since, until string) ([]RunReport, error) {
	f, err := os.Open(config.LedgerPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	latest := map[string]RunReport{}
	var order []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 64*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var e RunReport
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			return nil, err
		}
		if _, ok := latest[e.Item]; !ok {
			order = append(order, e.Item)
		}
		latest[e.Item] = e
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	out := []RunReport{}
	for _, item := range order {
		e := latest[item]
		if since != "" && e.RecordedAt < since {
			continue
		}
		if until != "" && e.RecordedAt >= until {
			continue
		}
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].RecordedAt < out[j].RecordedAt })
	return out, nil
}

// asciiJSON escapes every non-ASCII character as \uXXXX, as Python's json.dumps
// does, so a line guppi appends reads the same as one claude-usage appends. In
// JSON text a non-ASCII character can only be inside a string.
func asciiJSON(b []byte) []byte {
	if utf8.Valid(b) && !hasNonASCII(b) {
		return b
	}
	var out bytes.Buffer
	for _, r := range string(b) {
		switch {
		case r < utf8.RuneSelf:
			out.WriteRune(r)
		case r > 0xFFFF:
			r1, r2 := utf16.EncodeRune(r)
			fmt.Fprintf(&out, "\\u%04x\\u%04x", r1, r2)
		default:
			fmt.Fprintf(&out, "\\u%04x", r)
		}
	}
	return out.Bytes()
}

func hasNonASCII(b []byte) bool {
	for _, c := range b {
		if c >= utf8.RuneSelf {
			return true
		}
	}
	return false
}
