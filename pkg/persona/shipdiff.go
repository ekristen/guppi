package persona

// diff --shipped: how the files a configuration replaces differ from what guppi
// ships today.

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pmezard/go-difflib/difflib"

	"github.com/ekristen/guppi/pkg/config"
)

// personaFile is a persona's settings, which merge rather than replace.
const personaFile = "persona.yaml"

// ShippedDiff is how each file the configuration under ROOT replaces differs
// from the one SHIPPED has at its path: a unified diff from shipped to the
// configuration's, per file, in path order. persona.yaml (merged) and the
// additions are no replacements; an identical file is left out.
func ShippedDiff(root string, shipped fs.FS) (string, error) {
	paths, err := replaced(root, shipped)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, p := range paths {
		ship, err := fs.ReadFile(shipped, p)
		if err != nil {
			return "", err
		}
		mine, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(p)))
		if err != nil {
			return "", err
		}
		if bytes.Equal(ship, mine) {
			continue
		}
		text, err := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{
			A: splitLines(ship), B: splitLines(mine), FromFile: "shipped/" + p, ToFile: p, Context: 3,
		})
		if err != nil {
			return "", err
		}
		b.WriteString(text)
	}
	return b.String(), nil
}

// replaced is every file under ROOT that replaces one SHIPPED has at its path,
// sorted, slash-separated.
func replaced(root string, shipped fs.FS) ([]string, error) {
	var paths []string
	for _, dir := range []string{"personas", skillsDir, rolesDir} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			switch {
			case errors.Is(err, fs.ErrNotExist):
				return nil
			case err != nil:
				return err
			case d.IsDir() && isGenerated(p):
				return filepath.SkipDir
			case d.IsDir():
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			rel = filepath.ToSlash(rel)
			if path.Base(rel) == personaFile || isAddition(rel) {
				return nil
			}
			if _, err := fs.Stat(shipped, rel); err == nil {
				paths = append(paths, rel)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(paths)
	return paths, nil
}

// isGenerated is whether directory P is a configuration's generated roles.
func isGenerated(p string) bool {
	return filepath.ToSlash(p) == config.Generated || strings.HasSuffix(filepath.ToSlash(p), "/"+config.Generated)
}
