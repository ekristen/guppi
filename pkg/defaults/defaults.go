// Package defaults is what guppi ships: the role personas and the named
// characters (personas/), the shared fragments (personas/_shared/), the skills
// and the role policies with the label set (roles/). A configuration layers over
// them (pkg/persona's Materialize): a file at the same path replaces the shipped
// one, personas/<name>/local.md and personas/_shared/<fragment>.local.md add to
// what they follow, and a persona.yaml is merged over the shipped one.
package defaults

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"sync"
)

//go:embed all:files
var files embed.FS

// FS is the shipped tree, rooted where a configuration is: personas/, skills/,
// roles/.
func FS() fs.FS {
	sub, err := fs.Sub(files, "files")
	if err != nil {
		panic(err)
	}
	return sub
}

// Layered are the configuration's directories that the shipped tree fills: a
// file there replaces or adds to the shipped one.
var Layered = []string{"personas", "skills", "roles"}

var (
	hashOnce sync.Once
	hash     string
)

// Hash is a hash of the whole shipped tree: names and contents. It changes when
// an upgrade of guppi changes anything a compile reads from it.
func Hash() string {
	hashOnce.Do(func() {
		h := sha256.New()
		err := fs.WalkDir(FS(), ".", func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := fs.ReadFile(FS(), path)
			if err != nil {
				return err
			}
			fmt.Fprintf(h, "%s\x00%d\x00", path, len(b))
			h.Write(b)
			return nil
		})
		if err != nil {
			panic(err)
		}
		hash = hex.EncodeToString(h.Sum(nil))
	})
	return hash
}

// FileHash is the sha256 of one shipped file, hex; "" when there is none.
func FileHash(path string) string { return FileHashIn(FS(), path) }

// FileHashIn is the sha256 of the file at PATH in FSYS, hex; "" when there is none.
func FileHashIn(fsys fs.FS, path string) string {
	b, err := fs.ReadFile(fsys, path)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
