package persona

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/ekristen/guppi/pkg/common"
	"github.com/ekristen/guppi/pkg/config"
	"github.com/ekristen/guppi/pkg/defaults"
)

// BuildFile is the record, under the cache, of the build installed there.
const BuildFile = "build.json"

// BuildInfo says what an installed build was built from: the configuration's
// commit, whether its inputs had uncommitted changes, their hash
// (config.InputsHash, which covers the shipped tree too), and the guppi whose
// shipped personas, skills and roles it layered over.
type BuildInfo struct {
	Commit string `json:"commit,omitempty"`
	Dirty  bool   `json:"dirty,omitempty"`
	Inputs string `json:"inputs"`
	Guppi  string `json:"guppi,omitempty"`
}

// Tag is the box tag value for the build: the commit's first 12 characters, with
// -dirty when the inputs had uncommitted changes; empty without a commit.
func (b BuildInfo) Tag() string {
	if b.Commit == "" {
		return ""
	}
	t := b.Commit
	if len(t) > 12 {
		t = t[:12]
	}
	if b.Dirty {
		t += "-dirty"
	}
	return t
}

// ReadBuildInfo is the record of the build installed under CACHE; a cache with
// none (built before the record existed) gives an empty one.
func ReadBuildInfo(cache string) (BuildInfo, error) {
	var b BuildInfo
	data, err := os.ReadFile(filepath.Join(cache, BuildFile))
	if errors.Is(err, fs.ErrNotExist) {
		return b, nil
	}
	if err != nil {
		return b, err
	}
	return b, json.Unmarshal(data, &b)
}

// WriteBuildInfo records B as the build installed under CACHE.
func WriteBuildInfo(cache string, b BuildInfo) error {
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(cache, BuildFile+".new")
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(cache, BuildFile))
}

// Build compiles the configuration under ROOT in a scratch copy and checks it
// there; ROOT is only read. With install, a build that passes the check replaces
// dist/ (and roles/projects/, the generated project roles) under CACHE, the
// checked inputs replace config/ there (the snapshot launches read), and
// build.json records the commit it came from; one that fails changes nothing.
// Compile output goes to out. The report is the check's, run even when the
// compile fails; a compile error the checks miss is added.
func Build(root, cache string, install bool, out io.Writer) (*Report, error) {
	// The version is read before the copy: an edit in between is a change of
	// inputs, which the next recompile builds and records.
	commit, dirty, err := config.Version(root)
	if err != nil {
		return nil, err
	}
	info := BuildInfo{Commit: commit, Dirty: dirty}
	return build(root, cache, install, out, &info)
}

// BuildAt compiles and checks the configuration as commit REF of ROOT's
// repository has it, installing a clean build under CACHE (a scratch cache: the
// one launches read is the working tree's). ROOT is only read.
func BuildAt(root, ref, cache string) (*Report, BuildInfo, error) {
	commit, err := config.ResolveRef(root, ref)
	if err != nil {
		return nil, BuildInfo{}, err
	}
	src, err := os.MkdirTemp("", "guppi-at-")
	if err != nil {
		return nil, BuildInfo{}, err
	}
	defer os.RemoveAll(src)
	if err := config.Export(root, commit, src); err != nil {
		return nil, BuildInfo{}, err
	}
	info := BuildInfo{Commit: commit}
	rep, err := build(src, cache, true, io.Discard, &info)
	return rep, info, err
}

func build(root, cache string, install bool, out io.Writer, info *BuildInfo) (*Report, error) {
	h, err := config.InputsHash(root)
	if err != nil {
		return nil, err
	}
	info.Inputs = h
	info.Guppi = common.SUMMARY
	tmp, err := os.MkdirTemp("", "guppi-build-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	// The configuration over what guppi ships, as one tree: what is compiled and
	// checked, and what the snapshot keeps.
	warnings, err := Materialize(root, tmp, defaults.FS())
	if err != nil {
		return &Report{Errors: []string{err.Error()}}, nil
	}
	wd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	// The compiler and the checks read and write paths relative to the
	// configuration.
	if err := os.Chdir(tmp); err != nil {
		return nil, err
	}
	defer func() { _ = os.Chdir(wd) }()
	compileErr := Compile(out, nil)
	// The checks run whether or not the compile did: they say what's wrong in more
	// detail than the compile's first error.
	rep := Validate()
	rep.Warnings = append(warnings, rep.Warnings...)
	if compileErr != nil && len(rep.Errors) == 0 {
		rep.Errors = append(rep.Errors, "compile: "+compileErr.Error())
	}
	if !install || compileErr != nil || len(rep.Errors) > 0 {
		return rep, nil
	}
	if err := os.MkdirAll(cache, 0o700); err != nil {
		return nil, err
	}
	for _, p := range []string{"dist", config.Generated} {
		if err := replaceDir(filepath.Join(tmp, p), filepath.Join(cache, p)); err != nil {
			return nil, fmt.Errorf("installing %s: %w", p, err)
		}
	}
	// What's left in the scratch copy is the inputs, as checked: the snapshot.
	snap := filepath.Join(cache, "config.new")
	if err := os.RemoveAll(snap); err != nil {
		return nil, err
	}
	if err := config.CopyInputs(tmp, snap); err != nil {
		return nil, fmt.Errorf("installing the snapshot: %w", err)
	}
	if err := replaceDir(snap, filepath.Join(cache, "config")); err != nil {
		return nil, fmt.Errorf("installing the snapshot: %w", err)
	}
	if err := WriteBuildInfo(cache, *info); err != nil {
		return nil, fmt.Errorf("recording the build: %w", err)
	}
	return rep, nil
}

// replaceDir moves SRC to DST, replacing DST, with the old one out of the way
// first; a missing SRC removes DST.
func replaceDir(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	old := dst + ".old"
	if err := os.RemoveAll(old); err != nil {
		return err
	}
	if err := os.Rename(dst, old); err != nil && !os.IsNotExist(err) {
		return err
	}
	if _, err := os.Stat(src); os.IsNotExist(err) {
		return os.RemoveAll(old)
	}
	// The scratch copy may be on another filesystem than the cache.
	if err := os.Rename(src, dst); err != nil {
		if err := copyDir(src, dst); err != nil {
			_ = os.RemoveAll(dst)
			_ = os.Rename(old, dst)
			return err
		}
	}
	return os.RemoveAll(old)
}
