// Package apply executes a plan against the filesystem.
package apply

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/sfrieds3/belay/internal/plan"
)

// Result reports what happened.
type Result struct {
	Applied   int
	Conflicts int
	Errors    []error
}

// Run applies the non-conflict actions in order and returns the result.
// Conflicts are counted but never touched. roots are the repos the plan
// manages; links into any of them are stored relative, others absolute.
func Run(p *plan.Plan, roots []string) Result {
	var res Result
	var failedDirs []string
	actions := p.Actions
	for len(actions) > 0 {
		a := actions[0]
		actions = actions[1:]
		if a.IsConflict() {
			res.Conflicts++
			continue
		}
		if a.Type == plan.Missing {
			// A missing config link source is reported by the plan and changes
			// nothing here, so it is neither applied nor an error.
			continue
		}
		if withinAny(filepath.Dir(a.Target), failedDirs) {
			continue
		}
		if err := one(a, p, roots); err != nil {
			if a.Type == plan.Render {
				actions = plan.AfterRenderFailure(actions, a.Target)
			}
			// Don't create through a folded (or newly foreign) symlink if its
			// migration failed, or through a parent we couldn't create.
			if createsDirectory(a) {
				failedDirs = append(failedDirs, a.Target)
			}
			res.Errors = append(res.Errors, fmt.Errorf("%s %s: %w", a.Type, a.Target, err))
			continue
		}
		res.Applied++
	}
	return res
}

func createsDirectory(a plan.Action) bool {
	return a.Type == plan.Migrate || a.Type == plan.Create && a.Source == ""
}

func one(a plan.Action, p *plan.Plan, roots []string) error {
	if a.Home != "" && a.Type != plan.UnlinkLink && a.Type != plan.RemoveDir {
		real, err := plan.UnlinkParentIsReal(a)
		if err != nil {
			return err
		}
		if !real {
			return fmt.Errorf("refusing to change link through a missing or non-directory parent")
		}
	}
	switch a.Type {
	case plan.Migrate:
		if err := checkLink(a.Target, a.Previous, p); err != nil {
			return err
		}
		if err := os.Remove(a.Target); err != nil {
			return err
		}
		return makeDir(a.Target, a.Mode)
	case plan.Create:
		// A create with no source is a directory.
		if a.Source == "" {
			return makeDir(a.Target, a.Mode)
		}
		return link(a.Target, a.Source, roots)
	case plan.Relink:
		return relink(a.Target, linkDestination(a.Target, a.Source, roots), a.Previous, p)
	case plan.Replace:
		return replace(a, roots, p)
	case plan.Adopt:
		return adopt(a.Target, a.Source, roots, p)
	case plan.Prune:
		return prune(a.Target, a.Previous, p)
	case plan.UnlinkLink, plan.RemoveDir:
		return unlink(a, p)
	case plan.Render:
		return syncGenerated(a)
	}
	return fmt.Errorf("unknown action %q", a.Type)
}

// link creates target as a symlink to source. Sources inside the repo are
// linked relatively so a moved repo keeps working; sources outside it (explicit
// config links) are linked absolutely.
func link(target, source string, roots []string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	return os.Symlink(linkDestination(target, source, roots), target)
}

func linkDestination(target, source string, roots []string) string {
	if withinAny(source, roots) {
		if rel, err := filepath.Rel(filepath.Dir(target), source); err == nil {
			return rel
		}
	}
	return source
}

// relink stages the new link on the same filesystem, then replaces the old
// link in one rename. dest is already relative to the final link's location
// when needed; it doesn't need to resolve in the staging directory.
func relink(target, dest, expected string, p *plan.Plan) error {
	dir, err := os.MkdirTemp(filepath.Dir(target), ".belay-relink-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	tmp := filepath.Join(dir, "link")
	if err := os.Symlink(dest, tmp); err != nil {
		return err
	}
	if err := checkLink(target, expected, p); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

// withinAny reports whether path is inside any root, lexically.
func withinAny(path string, roots []string) bool {
	path = filepath.Clean(path)
	for _, root := range roots {
		root = filepath.Clean(root)
		if path == root || strings.HasPrefix(path, root+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// replace swaps a real directory for one link after checking that it holds
// only directories and repo-owned symlinks, including dangling ones.
func replace(a plan.Action, roots []string, p *plan.Plan) error {
	target, source := a.Target, a.Source
	var dirs []string
	type oldLink struct{ path, dest string }
	var links []oldLink
	err := filepath.WalkDir(target, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			dirs = append(dirs, path)
			return nil
		}
		if path == target || d.Type()&os.ModeSymlink == 0 {
			return fmt.Errorf("refusing to replace directory: unexpected entry %s", path)
		}
		dest, err := plan.ReadLinkDestination(path)
		if err != nil {
			return err
		}
		if expected, ok := a.ReplaceLinks[path]; !ok || dest != expected || !p.OwnsLink(path, dest) {
			return fmt.Errorf("refusing to replace directory: unexpected link %s", path)
		}
		links = append(links, oldLink{path, dest})
		return nil
	})
	if err != nil {
		return err
	}
	// Only remove validated links, and re-check ownership before unlinking.
	for _, l := range links {
		if err := prune(l.path, l.dest, p); err != nil {
			return err
		}
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := os.Remove(dirs[i]); err != nil {
			return err
		}
	}
	return link(target, source, roots)
}

// adopt moves a real target into its source, then links the target to it. A
// missing source is created by moving the target there whole. A file target replaces the source file; a directory target is merged into the
// source directory, where the target's version wins on a name collision (the
// repo copy is versioned and recoverable, the home copy is not). Symlinks are
// never adopted, and our own links inside a directory target are dropped
// rather than merged: moving them into the repo would overwrite the very files
// they point at.
func adopt(target, source string, roots []string, p *plan.Plan) error {
	info, err := os.Lstat(target)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to adopt a symlink")
	}
	sourceInfo, err := os.Lstat(source)
	if os.IsNotExist(err) {
		// Nothing in the repo yet (belay add): the target moves in whole.
		if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
			return err
		}
		if err := os.Rename(target, source); err != nil {
			return err
		}
		return link(target, source, roots)
	}
	if err != nil {
		return err
	}
	if info.IsDir() {
		if err := p.CheckAdopt(target); err != nil {
			return err
		}
		if !sourceInfo.IsDir() || sourceInfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to adopt directory into non-directory %s", source)
		}
		if err := checkMerge(target, source, p); err != nil {
			return err
		}
		if err := merge(target, source, p); err != nil {
			return err
		}
		if err := os.RemoveAll(target); err != nil {
			return err
		}
	} else {
		if sourceInfo.IsDir() {
			return fmt.Errorf("refusing to adopt file into directory %s", source)
		}
		if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
			return err
		}
		if err := os.Rename(target, source); err != nil {
			return err
		}
	}
	return link(target, source, roots)
}

// checkMerge validates that adopting from into to would not mix a file and a
// directory at the same path, before anything is moved. Our own links are
// skipped, as merge drops them.
func checkMerge(from, to string, p *plan.Plan) error {
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, e := range entries {
		src, dst := filepath.Join(from, e.Name()), filepath.Join(to, e.Name())
		if own, err := ownLink(src, p); err != nil {
			return err
		} else if own {
			continue
		}
		si, err := os.Lstat(src)
		if err != nil {
			return err
		}
		di, err := os.Lstat(dst)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		if si.IsDir() != di.IsDir() {
			return fmt.Errorf("refusing to adopt: %s is a %s but %s is a %s", src, entryKind(si), dst, entryKind(di))
		}
		if si.IsDir() && si.Mode()&os.ModeSymlink == 0 {
			if err := checkMerge(src, dst, p); err != nil {
				return err
			}
		}
	}
	return nil
}

// merge moves every entry of from into to, recursing where both are real
// directories and replacing the destination otherwise. Our own links (symlinks
// into one of the repos) are left behind: they only mirror repo content, and
// the caller removes from afterwards.
func merge(from, to string, p *plan.Plan) error {
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, e := range entries {
		src, dst := filepath.Join(from, e.Name()), filepath.Join(to, e.Name())
		if own, err := ownLink(src, p); err != nil {
			return err
		} else if own {
			continue
		}
		di, err := os.Lstat(dst)
		if err == nil && di.IsDir() && di.Mode()&os.ModeSymlink == 0 {
			if err := merge(src, dst, p); err != nil {
				return err
			}
			continue
		}
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := os.Rename(src, dst); err != nil {
			return err
		}
	}
	return nil
}

func ownLink(path string, p *plan.Plan) (bool, error) {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		return false, err
	}
	dest, err := plan.ReadLinkDestination(path)
	return err == nil && p.OwnsLink(path, dest), err
}

// entryKind names a file type for error messages.
func entryKind(info fs.FileInfo) string {
	switch {
	case info.IsDir():
		return "directory"
	case info.Mode()&os.ModeSymlink != 0:
		return "symlink"
	default:
		return "file"
	}
}

// checkLink checks ownership again before replacing or removing a link.
func checkLink(target, expected string, p *plan.Plan) error {
	dest, err := plan.ReadLinkDestination(target)
	if err != nil {
		return err
	}
	if expected != "" && dest != expected {
		return fmt.Errorf("refusing to change symlink with new destination %s", dest)
	}
	if !p.OwnsLink(target, dest) {
		return fmt.Errorf("refusing to change foreign symlink %s", dest)
	}
	return nil
}

func prune(target, expected string, p *plan.Plan) error {
	if err := checkLink(target, expected, p); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return os.Remove(target)
}
