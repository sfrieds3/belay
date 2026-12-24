package plan

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// CheckAdoption preflights every collision before planning or performing a move.
// Source paths are resolved through their parent so Git sees the real worktree,
// without following a final symlink that the move would replace.
func CheckAdoption(target, source string, owns func(target, dest string) bool) error {
	parent, err := resolveExistingParents(filepath.Dir(source))
	if err != nil {
		return err
	}
	realSource := filepath.Join(parent, filepath.Base(source))
	if generatedSource(source) || generatedSource(realSource) {
		return fmt.Errorf("refusing to adopt into template output: %s", source)
	}
	info, err := os.Lstat(target)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to adopt a symlink")
	}
	if info.IsDir() {
		realTarget, err := filepath.EvalSymlinks(target)
		if err != nil {
			return err
		}
		if pathWithin(realTarget, realSource) || pathWithin(realSource, realTarget) {
			return fmt.Errorf("refusing to adopt: target and source directories overlap: %s and %s", target, source)
		}
	}
	return checkAdoptEntry(target, realSource, info, owns)
}

func generatedSource(path string) bool {
	return strings.Contains("/"+filepath.ToSlash(path)+"/", "/"+generatedDir+"/")
}

// resolveExistingParents also handles a source that belay add has not made yet.
func resolveExistingParents(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	parent := filepath.Dir(path)
	if !os.IsNotExist(err) || parent == path {
		return real, err
	}
	real, err = resolveExistingParents(parent)
	return filepath.Join(real, filepath.Base(path)), err
}

func checkAdoptEntry(from, to string, fi fs.FileInfo, owns func(target, dest string) bool) error {
	if generatedSource(to) {
		return fmt.Errorf("refusing to adopt into template output: %s", to)
	}
	ti, err := os.Lstat(to)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if fi.IsDir() != ti.IsDir() {
		return fmt.Errorf("refusing to adopt: directory/file mismatch between %s and %s", from, to)
	}
	if fi.IsDir() {
		return checkAdoptMerge(from, to, owns)
	}
	return checkRecoverable(from, to, fi.Mode(), ti.Mode())
}

func checkAdoptMerge(from, to string, owns func(target, dest string) bool) error {
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, e := range entries {
		src := filepath.Join(from, e.Name())
		if e.Type()&os.ModeSymlink != 0 {
			dest, err := ReadLinkDestination(src)
			if err != nil {
				return err
			}
			if owns(src, dest) {
				continue // Apply drops managed links rather than merging them.
			}
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		if err := checkAdoptEntry(src, filepath.Join(to, e.Name()), info, owns); err != nil {
			return err
		}
	}
	return nil
}

func checkRecoverable(from, to string, fromMode, toMode fs.FileMode) error {
	mode, data, err := adoptBlob(to, toMode)
	if err == nil {
		if otherMode, other, err := adoptBlob(from, fromMode); err == nil && otherMode == mode && bytes.Equal(other, data) {
			return nil // Identical entries do not need Git.
		}
		if committedBlob(to, mode, data) {
			return nil
		}
	}
	return fmt.Errorf("refusing to adopt over %s: repo copy differs and is not clean and committed in Git", to)
}

func adoptBlob(path string, mode fs.FileMode) (string, []byte, error) {
	switch {
	case mode.IsRegular():
		gitMode := "100644"
		if mode&0o100 != 0 {
			gitMode = "100755"
		}
		data, err := os.ReadFile(path)
		return gitMode, data, err
	case mode&os.ModeSymlink != 0:
		dest, err := os.Readlink(path)
		return "120000", []byte(dest), err
	default:
		return "", nil, fmt.Errorf("not a regular file or symlink: %s", path)
	}
}

// Compare both the index entry and the actual bytes to HEAD. git status alone
// can miss changes (e.g. skip-worktree) or call filtered bytes clean even
// though the exact content being replaced is not committed.
func committedBlob(path, mode string, data []byte) bool {
	dir, name := filepath.Split(path)
	head, err := adoptGit(dir, "ls-tree", "-z", "HEAD", "--", name)
	meta, entry, _ := strings.Cut(string(head), "\t")
	fields := strings.Fields(meta)
	if err != nil || entry != name+"\x00" || len(fields) != 3 || fields[0] != mode || fields[1] != "blob" {
		return false
	}
	oid := fields[2]
	index, err := adoptGit(dir, "ls-files", "--stage", "-z", "--", name)
	if err != nil || string(index) != mode+" "+oid+" 0\t"+entry {
		return false
	}
	blob, err := adoptGit(dir, "cat-file", "blob", oid)
	return err == nil && bytes.Equal(blob, data)
}

func adoptGit(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"--no-replace-objects", "--literal-pathspecs"}, args...)...)
	cmd.Dir = dir
	cmd.Env = []string{}
	// A caller's Git environment must not redirect discovery or the index.
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "GIT_") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	return cmd.Output()
}
