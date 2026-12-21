// Package opskill is what guppi ships for the operator's own Claude Code, not for
// boxes: the guppi-setup skill, installed with `guppi setup skill`.
package opskill

import (
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

//go:embed guppi-setup
var files embed.FS

// Name is the skill's directory name.
const Name = "guppi-setup"

// DefaultDir is where Claude Code reads a user's skills.
func DefaultDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "skills")
}

// Install writes the skill into DIR/guppi-setup. A file there that differs is
// replaced only with FORCE. It returns what it did, by path.
func Install(dir string, force bool) ([]string, error) {

	var did []string
	err := fs.WalkDir(files, Name, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := files.ReadFile(p)
		if err != nil {
			return err
		}
		dst := filepath.Join(dir, filepath.FromSlash(p))
		old, err := os.ReadFile(dst) //nolint:gosec // our own path
		switch {
		case err == nil && bytes.Equal(old, data):
			did = append(did, "unchanged "+dst)
			return nil
		case err == nil && !force:
			return fmt.Errorf("%s differs from the one guppi ships (edited, or another version): --force replaces it", dst)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil { //nolint:gosec // a skill
			return err
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil { //nolint:gosec // a skill, no secrets
			return err
		}
		did = append(did, "wrote "+dst)
		return nil
	})
	if err != nil {
		return did, err
	}
	return did, nil
}
