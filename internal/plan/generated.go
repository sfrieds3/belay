package plan

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/sfrieds3/belay/internal/digest"
)

// GeneratedIgnore is the rule that keeps a generated directory out of git. It
// lives beside the directory, not inside it, so a template may still render its
// own .gitignore.
const GeneratedIgnore = "generated/"

// IgnoreRuleMissing reports whether the .gitignore beside genDir has to gain
// the rule. A negation after the rule may undo it, so the rule must follow
// every negation. A symlink is an error: git does not read one, and writing
// through it would change a file elsewhere.
func IgnoreRuleMissing(genDir string) (bool, error) {
	path := filepath.Join(filepath.Dir(genDir), ".gitignore")
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("cannot keep generated output out of git: %s is not a regular file; replace it with one", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	missing := true
	for _, line := range strings.Split(string(data), "\n") {
		switch line = strings.TrimRight(line, " \r"); {
		case strings.HasPrefix(line, "!"):
			missing = true
		case slices.Contains([]string{"generated", "generated/", "/generated", "/generated/"}, line):
			missing = false
		}
	}
	return missing, nil
}

// checkUntracked refuses a generated directory that holds anything git tracks,
// since rendering there would put machine values and secrets into history.
// Having no git, or no repository, is fine.
func checkUntracked(pkgDir, home string) error {
	if !inWorkTree(pkgDir) {
		return nil
	}
	git, err := exec.LookPath("git")
	if err != nil {
		return nil
	}
	cmd := exec.Command(git, "-c", "core.fsmonitor=false", "-C", pkgDir, "ls-files", "-z", "--", generatedDir)
	// Inside a git hook these would point git at another repository.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool {
		name, _, _ := strings.Cut(v, "=")
		return name == "GIT_DIR" || name == "GIT_WORK_TREE" || name == "GIT_INDEX_FILE"
	})
	cmd.Env = append(cmd.Env, "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return fmt.Errorf("run git: %w", err)
		}
		msg := strings.TrimSpace(string(exit.Stderr))
		// The macOS git stub without developer tools is a missing git.
		if strings.Contains(msg, "not a git repository") || strings.Contains(msg, "xcode-select") || strings.Contains(msg, "xcrun:") {
			return nil
		}
		return fmt.Errorf("cannot check whether git tracks generated output: %s", msg)
	}
	if len(out) > 0 {
		return fmt.Errorf("git tracks generated output; run: git -C %s rm -r --cached %s", Abbrev(pkgDir, home), generatedDir)
	}
	return nil
}

func inWorkTree(dir string) bool {
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		if dir == filepath.Dir(dir) {
			return false
		}
		dir = filepath.Dir(dir)
	}
}

// editedFiles lists, relative to genDir, the regular files changed since belay
// wrote them that syncing to files would overwrite or remove.
func editedFiles(genDir string, files map[string]RenderFile, skip []string) ([]string, error) {
	var edited []string
	err := filepath.WalkDir(genDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) && path == genDir {
				return nil
			}
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(genDir, path)
		if err != nil {
			return err
		}
		want, desired := files[rel]
		if !desired && !digest.Recorded(path) {
			// Editor and system litter is not an edit of anything.
			if ignored, err := junk(rel, skip); ignored || err != nil || isScratch(d.Name()) {
				return err
			}
		}
		got, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if desired && bytes.Equal(got, want.Content) {
			return nil
		}
		if digest.Edited(genDir, path, got) {
			edited = append(edited, rel)
		}
		return nil
	})
	sort.Strings(edited)
	return edited, err
}

// isScratch matches editor swap and backup files and our own staging files.
func isScratch(name string) bool {
	ext := filepath.Ext(name)
	return ext == ".swp" || ext == ".swo" || strings.HasSuffix(name, "~") || strings.HasPrefix(name, ".belay-render-")
}

// unrecorded reports whether an in-sync generated directory still needs its
// digests written: it predates them, or an edit now equals the render.
func unrecorded(genDir string, files map[string]RenderFile) bool {
	if len(files) == 0 {
		return false
	}
	if !digest.Tracks(genDir) {
		return true
	}
	for rel, file := range files {
		if !digest.Matches(filepath.Join(genDir, rel), file.Content) {
			return true
		}
	}
	return false
}
