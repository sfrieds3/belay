package apply

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/sfrieds3/belay/internal/plan"
)

// generatedIgnore keeps a generated directory out of git. It sits beside the
// directory, not inside it, so a template may still render its own .gitignore.
const generatedIgnore = "generated/\n"

// syncGenerated writes a Render action's files and removes anything else in
// the generated directory, then prunes empty directories. It never follows a
// symlink: a symlinked generated path is refused, not written through.
func syncGenerated(a plan.Action) error {
	info, err := os.Lstat(a.Target)
	switch {
	case err == nil && (info.Mode()&os.ModeSymlink != 0 || !info.IsDir()):
		return fmt.Errorf("generated path is not a directory")
	case err == nil:
	case os.IsNotExist(err):
		if err := os.MkdirAll(a.Target, 0o755); err != nil {
			return err
		}
	default:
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
		if err := writeGenerated(filepath.Join(a.Target, rel), files[rel]); err != nil {
			return err
		}
	}
	if len(files) > 0 {
		if err := writeIgnore(a.Target); err != nil {
			return err
		}
	}
	var extra []string
	err = filepath.WalkDir(a.Target, func(path string, d os.DirEntry, err error) error {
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

// writeGenerated atomically replaces path with file, skipping an identical
// file, and removing anything that is not a regular file first.
func writeGenerated(path string, file plan.RenderFile) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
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
