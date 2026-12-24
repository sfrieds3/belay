package plan

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/sfrieds3/belay/internal/render"
)

// Doctor inspects every package and group in the given repos, regardless of
// selection. Roots and home must be absolute, as resolved by the CLI. It
// reports problems, not pending changes, and never applies the plan.
func Doctor(opts Options, report func(error)) *Report {
	l, err := buildLayout(opts, report)
	if err != nil {
		report(err)
		return &Report{}
	}
	l.checkTemplates()
	l.checkOrphanedGenerated()

	selected := make(map[owner]bool, len(l.dirs)+len(l.config))
	for o := range l.dirs {
		selected[o] = true
	}
	for _, cl := range l.config {
		selected[cl.owner] = true
	}
	p, err := plannerFor(l, selected, Options{}, true)
	if err != nil {
		report(err)
		return &Report{}
	}
	actions, err := p.placementActions()
	l.stop(err)
	links, err := l.inventory()
	l.stop(err)
	return &Report{Actions: actions, Links: links}
}

func (l *layout) checkTemplates() {
	needed := map[string]bool{}
	for _, t := range l.templates {
		needed[t.pkg] = true
		_, err := render.Render(t.source, l.data)
		l.stop(err)
	}
	for _, dir := range l.dirs {
		gen := filepath.Join(dir, generatedDir)
		if _, err := os.Lstat(gen); needed[dir] || !os.IsNotExist(err) {
			l.stop(checkGeneratedDir(gen))
		}
	}
}

// Search for package-shaped output even when its optional group was removed
// from config. Do not descend into deployed trees, hidden directories,
// or symlinked directories. A known package's output isn't orphaned.
func (l *layout) checkOrphanedGenerated() {
	known := map[string]bool{}
	include := map[string][]string{}
	for _, pkg := range l.pkgs {
		known[pkg.Dir] = true
		include[pkg.Dir] = l.cfgs[pkg.Repo].Include[pkg.Name]
	}
	for _, root := range l.repos {
		// The repo root itself may have been supplied as a symlink.
		base := root + string(filepath.Separator) + "."
		l.stop(filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				l.report(err)
				return nil
			}
			if !d.IsDir() || path == base {
				return nil
			}
			if strings.HasPrefix(d.Name(), ".") || known[filepath.Dir(path)] && deploys(d.Name(), include[filepath.Dir(path)]) {
				return filepath.SkipDir
			}
			if !known[path] {
				l.checkOrphan(path)
			}
			return nil
		}))
	}
}

func (l *layout) checkOrphan(dir string) {
	// Don't follow a symlink in place of the package's .belay directory.
	meta := filepath.Join(dir, ".belay")
	info, err := os.Lstat(meta)
	if os.IsNotExist(err) || err == nil && !info.IsDir() {
		return
	}
	if err != nil {
		l.report(err)
		return
	}
	gen := filepath.Join(dir, generatedDir)
	info, err = os.Lstat(gen)
	if err == nil && info.IsDir() {
		l.report(fmt.Errorf("stale generated directory (package no longer exists): %s", gen))
	} else if err != nil && !os.IsNotExist(err) {
		l.report(err)
	}
}

func (l *layout) stop(err error) bool { return stopOnError(l.report, err) }

// Regular planning is fail-fast. Doctor can report an error and keep visiting
// independent inputs, retaining the first usable placement on collisions.
func stopOnError(report func(error), err error) bool {
	if err == nil || report == nil {
		return err != nil
	}
	report(err)
	return false
}

func (l *layout) repoReporter(root string) func(error) {
	if l.report == nil {
		return nil
	}
	return func(err error) { l.report(fmt.Errorf("%s: %w", Abbrev(root, l.home), err)) }
}
