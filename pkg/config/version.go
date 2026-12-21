package config

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Version is the commit the configuration under ROOT is at, and whether its
// inputs (Seeded) differ from it: uncommitted edits or untracked files that are
// not ignored. A ROOT outside git has no version (empty commit, no error).
func Version(root string) (commit string, dirty bool, err error) {
	out, err := git(root, "rev-parse", "--verify", "--quiet", "HEAD")
	if err != nil {
		return "", false, nil // not a repository, or one with no commit yet
	}
	commit = strings.TrimSpace(string(out))
	args := append([]string{"status", "--porcelain", "--untracked-files=all", "--"}, Seeded...)
	st, err := git(root, args...)
	if err != nil {
		return "", false, err
	}
	return commit, len(bytes.TrimSpace(st)) > 0, nil
}

// ResolveRef is the full commit REF names in the repository holding ROOT.
func ResolveRef(root, ref string) (string, error) {
	out, err := git(root, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("%s is not a commit in %s", ref, root)
	}
	return strings.TrimSpace(string(out)), nil
}

// Export writes the configuration as commit COMMIT has it (ROOT's directory in
// that commit, when ROOT is below the repository's top) into DIR.
func Export(root, commit, dir string) error {
	prefix, err := git(root, "rev-parse", "--show-prefix")
	if err != nil {
		return err
	}
	top, err := git(root, "rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	tree := commit
	if p := strings.TrimSuffix(strings.TrimSpace(string(prefix)), "/"); p != "" {
		tree += ":" + p
	}
	// From the top: in a subdirectory, git archive keeps only that subdirectory of
	// the tree it's given.
	cmd := exec.Command("git", "-C", strings.TrimSpace(string(top)), "archive", "--format=tar", tree)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	xerr := untar(out, dir)
	_, _ = io.Copy(io.Discard, out)
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("git archive %s: %w: %s", tree, err, strings.TrimSpace(stderr.String()))
	}
	return xerr
}

func untar(r io.Reader, dir string) error {
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(h.Name)
		if filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") {
			return fmt.Errorf("archive entry %q leaves the directory", h.Name)
		}
		dst := filepath.Join(dir, name)
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(dst, 0o755); err != nil { //nolint:gosec // configuration
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil { //nolint:gosec // configuration
				return err
			}
			perm := os.FileMode(0o644)
			if h.Mode&0o111 != 0 {
				perm = 0o755
			}
			f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, tr) //nolint:gosec // our own repository's files
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil { //nolint:gosec // configuration
				return err
			}
			if err := os.Symlink(h.Linkname, dst); err != nil {
				return err
			}
		}
	}
}

func git(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	return cmd.Output()
}
