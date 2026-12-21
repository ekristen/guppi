package persona

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/pmezard/go-difflib/difflib"

	"github.com/ekristen/guppi/pkg/config"
)

// Place is one compiled file: Unit is the persona (dist/<persona>/) or
// roles/projects, Path is the file under it.
type Place struct {
	Unit, Path string
}

// Change is one difference between two builds, with every file it is the
// difference of: the compiler writes the same text to several files (AGENTS.md,
// CLAUDE.md and the persona skill's PERSONA.md), the same skill into several
// personas, and the same policy into several prompts, so one edit to the
// configuration is one Change in many Places. Files whose diffs match but for
// line numbers are one Change; Hunks are the first place's. Old is nil for a
// file added, New for one removed.
type Change struct {
	Old, New []byte
	Places   []Place
	Hunks    string // the unified diff's hunks, without its file header

	merged bool // places with different texts joined: line numbers are the first's
}

// DiffBuilds is the differences between the builds installed under the caches
// A and B (dist/ and roles/projects/), each change once, in the order of its
// first place (unit, then path).
func DiffBuilds(a, b string) ([]Change, error) {
	fa, err := buildFiles(a)
	if err != nil {
		return nil, err
	}
	fb, err := buildFiles(b)
	if err != nil {
		return nil, err
	}
	places := make([]Place, 0, len(fa)+len(fb))
	for p := range fa {
		places = append(places, p)
	}
	for p := range fb {
		if _, ok := fa[p]; !ok {
			places = append(places, p)
		}
	}
	slices.SortFunc(places, func(x, y Place) int {
		if c := strings.Compare(x.Unit, y.Unit); c != 0 {
			return c
		}
		return strings.Compare(x.Path, y.Path)
	})
	var out []Change
	index := map[string]int{}
	for _, p := range places {
		oldB, okA := fa[p]
		newB, okB := fb[p]
		if okA && okB && bytes.Equal(oldB, newB) {
			continue
		}
		key := contentKey(oldB, okA) + contentKey(newB, okB)
		if i, ok := index[key]; ok {
			out[i].Places = append(out[i].Places, p)
			continue
		}
		c := Change{Places: []Place{p}}
		if okA {
			c.Old = oldB
		}
		if okB {
			c.New = newB
		}
		index[key] = len(out)
		out = append(out, c)
	}
	return mergeSameDiff(out)
}

var hunkHeader = regexp.MustCompile(`(?m)^@@ -[0-9,]+ \+[0-9,]+ @@`)

// mergeSameDiff computes each change's hunks and joins the changes whose hunks
// are the same edit at different lines.
func mergeSameDiff(in []Change) ([]Change, error) {
	var out []Change
	index := map[string]int{}
	for _, c := range in {
		h, err := hunks(c.Old, c.New)
		if err != nil {
			return nil, err
		}
		c.Hunks = h
		key := fmt.Sprint(c.Old == nil, c.New == nil, hunkHeader.ReplaceAllString(h, "@@"))
		if i, ok := index[key]; ok {
			out[i].Places = append(out[i].Places, c.Places...)
			out[i].merged = true
			continue
		}
		index[key] = len(out)
		out = append(out, c)
	}
	return out, nil
}

// hunks is the unified diff from OLD to NEW without its ---/+++ header.
func hunks(oldB, newB []byte) (string, error) {
	if isBinary(oldB) || isBinary(newB) {
		return fmt.Sprintf("binary files differ (%x)\n", sha256.Sum256(newB)), nil
	}
	text, err := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{
		A: splitLines(oldB), B: splitLines(newB),
		FromFile: "a", ToFile: "b", Context: 3,
	})
	if err != nil {
		return "", err
	}
	if text == "" { // the same lines but for a final newline
		return "(differs only in its final newline)\n", nil
	}
	_, text, _ = strings.Cut(text, "\n+++ b\n")
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return text, nil
}

func contentKey(b []byte, ok bool) string {
	if !ok {
		return "-"
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

// buildFiles is every file of the build under CACHE, by place. A file that exists
// is never nil, so an empty one differs from a missing one.
func buildFiles(cache string) (map[Place][]byte, error) {
	files := map[Place][]byte{}
	add := func(base string, unit func(rel string) (Place, bool)) error {
		err := filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			rel, _ := filepath.Rel(base, path)
			p, ok := unit(filepath.ToSlash(rel))
			if !ok {
				return nil
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if b == nil {
				b = []byte{}
			}
			files[p] = b
			return nil
		})
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	err := add(filepath.Join(cache, "dist"), func(rel string) (Place, bool) {
		unit, path, ok := strings.Cut(rel, "/")
		return Place{Unit: unit, Path: path}, ok
	})
	if err != nil {
		return nil, err
	}
	err = add(filepath.Join(cache, config.Generated), func(rel string) (Place, bool) {
		return Place{Unit: config.Generated, Path: rel}, true
	})
	return files, err
}

// PrintStat writes, per unit, the files that changed.
func PrintStat(w io.Writer, changes []Change) {
	byUnit := map[string][]string{}
	var units []string
	for _, c := range changes {
		for _, p := range c.Places {
			if _, ok := byUnit[p.Unit]; !ok {
				units = append(units, p.Unit)
			}
			byUnit[p.Unit] = append(byUnit[p.Unit], p.Path+mark(c))
		}
	}
	slices.Sort(units)
	width := 0
	for _, u := range units {
		width = max(width, len(u))
	}
	for _, u := range units {
		paths := byUnit[u]
		slices.Sort(paths)
		fmt.Fprintf(w, "  %-*s  %s\n", width, u, strings.Join(paths, " "))
	}
}

// mark is how a stat line shows a file added or removed.
func mark(c Change) string {
	switch {
	case c.Old == nil:
		return " (new)"
	case c.New == nil:
		return " (gone)"
	}
	return ""
}

// PrintChanges writes each change once: the places it is in, then a unified diff
// from FROM to TO.
func PrintChanges(w io.Writer, changes []Change, from, to string) {
	for i, c := range changes {
		fmt.Fprintf(w, "\n=== change %d of %d, in %s\n", i+1, len(changes), placesLine(c.Places))
		if c.merged && hunkHeader.MatchString(c.Hunks) {
			fmt.Fprintf(w, "(line numbers are %s's)\n", c.Places[0].Unit+": "+c.Places[0].Path)
		}
		fromName, toName := from, to
		if c.Old == nil {
			fromName = "/dev/null"
		}
		if c.New == nil {
			toName = "/dev/null"
		}
		fmt.Fprintf(w, "--- %s\n+++ %s\n%s", fromName, toName, c.Hunks)
	}
}

// placesLine is "bob: AGENTS.md CLAUDE.md; khan: AGENTS.md", units in order.
func placesLine(places []Place) string {
	var parts []string
	for i := 0; i < len(places); {
		j := i
		var paths []string
		for j < len(places) && places[j].Unit == places[i].Unit {
			paths = append(paths, places[j].Path)
			j++
		}
		parts = append(parts, places[i].Unit+": "+strings.Join(paths, " "))
		i = j
	}
	return strings.Join(parts, "; ")
}

// splitLines is B's lines, each ending in a newline (difflib.SplitLines adds an
// empty last line, which shows in every diff and makes an empty file one line).
func splitLines(b []byte) []string {
	if len(b) == 0 {
		return nil
	}
	lines := strings.SplitAfter(string(b), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	} else {
		lines[len(lines)-1] += "\n"
	}
	return lines
}

func isBinary(b []byte) bool { return bytes.IndexByte(b, 0) >= 0 }
