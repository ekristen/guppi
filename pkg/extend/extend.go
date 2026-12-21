// Package extend reads a YAML file that may extend another: a top-level
// `extends: <file>` names a file (relative to this one) whose mapping this one is
// read over. Mappings merge key by key at any depth; anything else this file sets
// (a value, a list) replaces the base's whole, except under a key ending in `+`:
// `protected_paths+: [x]` appends its list to the base's protected_paths (or is the
// whole list when the base has none). A base may extend another in turn.
//
// A base must stay inside the directory guppi was asked to read from (DIR, for a
// portfolio portfolios/): what guppi snapshots and watches for changes is the
// configuration's own directories, so a base elsewhere would be read but not seen
// to change.
package extend

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Key is the top-level key that names a base file.
const Key = "extends"

// File is one file read: its path and its own mapping, before any merge.
type File struct {
	Path string
	Node *yaml.Node
}

// Read is the file at PATH merged over the files it extends, with the extends key
// removed, and the files read: PATH first, then its base, then that one's. Every
// base must be under DIR.
func Read(dir, path string) (*yaml.Node, []File, error) {
	var chain []File
	seen := map[string]bool{}
	for p := path; p != ""; {
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, nil, err
		}
		if seen[abs] {
			return nil, nil, fmt.Errorf("%s: extends loops back to %s", path, p)
		}
		seen[abs] = true
		n, err := readMapping(p)
		if err != nil {
			return nil, nil, err
		}
		next := ""
		if i := keyIndex(n, Key); i >= 0 {
			v := n.Content[i+1]
			if v.Kind != yaml.ScalarNode || v.Value == "" {
				return nil, nil, fmt.Errorf("%s: extends names one file", p)
			}
			next = filepath.Join(filepath.Dir(p), v.Value)
			if !inside(dir, next) {
				return nil, nil, fmt.Errorf("%s: extends %s, outside %s", p, v.Value, dir)
			}
		}
		chain = append(chain, File{Path: p, Node: n})
		p = next
	}
	// Merge from the deepest base up, on copies, so each File keeps its own node.
	// The deepest is merged over nothing, which resolves its own `+` keys.
	merged := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for i := len(chain) - 1; i >= 0; i-- {
		if err := Merge(merged, without(clone(chain[i].Node), Key)); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", chain[i].Path, err)
		}
	}
	return merged, chain, nil
}

// Bases is every file under DIR that another file there extends, directly or
// through another base, by path relative to DIR.
func Bases(dir string, files []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, f := range files {
		_, chain, err := Read(dir, filepath.Join(dir, f))
		if err != nil {
			return nil, err
		}
		for _, b := range chain[1:] {
			rel, err := filepath.Rel(dir, b.Path)
			if err != nil {
				return nil, err
			}
			out[rel] = true
		}
	}
	return out, nil
}

// Append is the suffix of a key whose list is appended to the base's list for the
// key without it, rather than replacing it.
const Append = "+"

// Merge sets OVER's keys in BASE, in place. OVER's keys come first, in its order,
// then the keys only BASE has: a file reads as its own, then what it takes from
// its base. A key's comments are OVER's, else BASE's. A key ending in Append sets
// the key without it to BASE's list followed by its own; it is an error when
// either is no list, or when OVER sets the key both ways.
func Merge(base, over *yaml.Node) error {
	var out []*yaml.Node
	taken := map[int]bool{}
	seen := map[string]bool{}
	for i := 0; i+1 < len(over.Content); i += 2 {
		ok := over.Content[i]
		name := strings.TrimSuffix(ok.Value, Append)
		if seen[name] {
			return fmt.Errorf("line %d: %s is set twice (as %s and %s%s)", ok.Line, name, name, name, Append)
		}
		seen[name] = true
		j := keyIndex(base, name)
		var bk, bv *yaml.Node
		if j >= 0 {
			taken[j] = true
			bk, bv = base.Content[j], base.Content[j+1]
		}
		k, v, err := mergeKey(ok, over.Content[i+1], bk, bv)
		if err != nil {
			return err
		}
		out = append(out, k, v)
	}
	for j := 0; j+1 < len(base.Content); j += 2 {
		if !taken[j] {
			out = append(out, base.Content[j], base.Content[j+1])
		}
	}
	base.Content = out
	return nil
}

// mergeKey is key OK with value OV set over the base's key BK and value BV (both
// nil when the base has none): the key and value the merge keeps.
func mergeKey(ok, ov, bk, bv *yaml.Node) (key, val *yaml.Node, err error) {
	name, plus := strings.CutSuffix(ok.Value, Append)
	switch {
	case plus:
		if ok, ov, err = appended(ok, ov, bv, name); err != nil {
			return nil, nil, err
		}
	case bv != nil && bv.Kind == yaml.MappingNode && ov.Kind == yaml.MappingNode:
		if err := Merge(bv, ov); err != nil {
			return nil, nil, err
		}
		ov = bv
	case ov.Kind == yaml.MappingNode:
		// Nothing to merge into: its own `+` keys are resolved over nothing.
		if err := resolve(ov); err != nil {
			return nil, nil, err
		}
	}
	if bk != nil {
		inheritComments(ok, bk)
	}
	return ok, ov, nil
}

// resolve resolves mapping M's own `+` keys, as if merged over nothing.
func resolve(m *yaml.Node) error {
	resolved := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	if err := Merge(resolved, m); err != nil {
		return err
	}
	m.Content = resolved.Content
	return nil
}

// inheritComments gives key K the base key B's comments it has none of its own for.
func inheritComments(k, b *yaml.Node) {
	if k.HeadComment == "" {
		k.HeadComment = b.HeadComment
	}
	if k.LineComment == "" {
		k.LineComment = b.LineComment
	}
}

// appended is key K+ (OK) with list OV appended to BV, the base's list for K (nil
// when the base has none), as the key K.
func appended(ok, ov, bv *yaml.Node, k string) (key, val *yaml.Node, err error) {
	if ov.Kind != yaml.SequenceNode {
		return nil, nil, fmt.Errorf("line %d: %s appends a list to %s, and its value is no list", ok.Line, ok.Value, k)
	}
	if bv != nil && bv.Kind != yaml.SequenceNode {
		return nil, nil, fmt.Errorf("line %d: %s appends to %s, which the base sets to no list", ok.Line, ok.Value, k)
	}
	nk := *ok
	nk.Value = k
	if bv == nil {
		return &nk, ov, nil
	}
	nv := *ov
	nv.Content = append(append([]*yaml.Node{}, bv.Content...), ov.Content...)
	return &nk, &nv, nil
}

func readMapping(path string) (*yaml.Node, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%s: not a mapping", path)
	}
	return doc.Content[0], nil
}

func inside(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func keyIndex(m *yaml.Node, key string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i
		}
	}
	return -1
}

func without(m *yaml.Node, key string) *yaml.Node {
	if i := keyIndex(m, key); i >= 0 {
		m.Content = append(m.Content[:i:i], m.Content[i+2:]...)
	}
	return m
}

func clone(n *yaml.Node) *yaml.Node {
	if n == nil {
		return nil
	}
	c := *n
	c.Content = make([]*yaml.Node, len(n.Content))
	for i, k := range n.Content {
		c.Content[i] = clone(k)
	}
	return &c
}
