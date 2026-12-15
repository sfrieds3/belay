package apply

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sfrieds3/belay/internal/plan"
)

// generatedIgnore keeps a generated directory out of git. It sits beside the
// directory, not inside it, so a template may still render its own .gitignore.
const generatedIgnore = "generated/\n"

// syncGenerated writes a Render action's files and removes anything else in
// the generated directory, then prunes empty directories. It never follows a
// symlink: every component below the package must be a real directory.
func syncGenerated(a plan.Action) error {
	pkgDir := filepath.Dir(filepath.Dir(a.Target))
	if err := ensureDir(pkgDir, a.Target); err != nil {
		return err
	}
	files := make(map[string]plan.RenderFile, len(a.Files))
	for rel, file := range a.Files {
		files[rel] = file
	}
	rels := make([]string, 0, len(files))
	for rel := range files {
		rels = append(rels, rel)
	}
	sort.Strings(rels)
	for _, rel := range rels {
		path := filepath.Join(a.Target, rel)
		if err := ensureDir(a.Target, filepath.Dir(path)); err != nil {
			return err
		}
		if err := writeGenerated(path, files[rel]); err != nil {
			return err
		}
	}
	if len(files) > 0 {
		if err := writeIgnore(a.Target); err != nil {
			return err
		}
	}
	var extra []string
	err := filepath.WalkDir(a.Target, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == a.Target || d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(a.Target, path)
		if err != nil {
			return err
		}
		if _, ok := files[rel]; !ok {
			extra = append(extra, path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, path := range extra {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return pruneEmptyDirs(a.Target)
}

// writeIgnore keeps the generated directory out of git, without overwriting
// an ignore file the user already has beside it.
func writeIgnore(genDir string) error {
	path := filepath.Join(filepath.Dir(genDir), ".gitignore")
	if _, err := os.Lstat(path); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.WriteFile(path, []byte(generatedIgnore), 0o644)
}

// ensureDir makes dir a real directory below root, creating missing levels.
// It never follows a symlink: an existing component that is not a real
// directory is an error. root itself is trusted.
func ensureDir(root, dir string) error {
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		return err
	}
	cur := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		switch {
		case os.IsNotExist(err):
			if err := os.Mkdir(cur, 0o755); err != nil {
				return err
			}
		case err != nil:
			return err
		case info.Mode()&os.ModeSymlink != 0 || !info.IsDir():
			return fmt.Errorf("%s: not a directory", cur)
		}
	}
	return nil
}

// writeGenerated atomically replaces path with file, skipping an identical
// file, and removing anything that is not a regular file first. Its parent
// must already be a real directory.
func writeGenerated(path string, file plan.RenderFile) error {
	info, err := os.Lstat(path)
	switch {
	case err == nil && info.Mode().IsRegular():
		if info.Mode().Perm() == file.Mode {
			if got, err := os.ReadFile(path); err == nil && bytes.Equal(got, file.Content) {
				return nil
			}
		}
	case err == nil:
		if err := os.RemoveAll(path); err != nil {
			return err
		}
	case !os.IsNotExist(err):
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".belay-render-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(file.Content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(file.Mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// pruneEmptyDirs removes dir and every empty directory below it, deepest
// first. Non-empty directories are left alone.
func pruneEmptyDirs(dir string) error {
	var dirs []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) && path == dir {
				return nil
			}
			return err
		}
		if d.IsDir() {
			dirs = append(dirs, path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	sort.Sort(sort.Reverse(sort.StringSlice(dirs)))
	for _, d := range dirs {
		entries, err := os.ReadDir(d)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		if len(entries) > 0 {
			continue
		}
		if err := os.Remove(d); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}
