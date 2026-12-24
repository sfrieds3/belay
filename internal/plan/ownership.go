package plan

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ownership is the run's source inventory, including unselected packages.
// An external config source confers ownership only at its configured target.
type ownership struct {
	roots, packages, entries, configured map[string]owner
	explicit                             map[string][]configLink
}

func (l *layout) indexRepoRoots() {
	for i, root := range l.repos {
		if path, err := filepath.EvalSymlinks(root); err == nil {
			l.ownership.roots[path] = owner{repo: i}
		}
	}
}

func (l *layout) indexOwnership() {
	for _, pkg := range l.pkgs {
		o := owner{repo: pkg.Repo, name: pkg.Name}
		l.ownership.packages[canonical(pkg.Dir)] = o
		l.ownership.addSource(l.ownership.entries, filepath.Join(pkg.Dir, generatedDir), o)
	}
	for _, cl := range l.config {
		candidates := l.ownership.explicit[cl.target]
		if cl.owner == localLinksOwner {
			// Attribute matching destinations to the local override first.
			l.ownership.explicit[cl.target] = slices.Insert(candidates, 0, cl)
		} else {
			l.ownership.explicit[cl.target] = append(candidates, cl)
		}
		l.ownership.addSource(l.ownership.configured, cl.source, cl.owner)
		l.ownership.addSource(l.ownership.configured, canonical(cl.source), cl.owner)
	}
}

func (i ownership) addSource(sources map[string]owner, source string, o owner) {
	path := entryPath(source)
	if repo, ok := ancestorOwner(path, i.roots); ok {
		if repo.repo != o.repo {
			o = repo
		}
		if _, exists := sources[path]; !exists {
			sources[path] = o
		}
	}
}

func (i ownership) addEntries(dir string, o owner, alts []alternate) {
	for _, a := range alts {
		i.addSource(i.entries, filepath.Join(dir, a.file), o)
	}
}

func (i ownership) owns(target, dest string) bool {
	_, ok := i.linkOwner(target, dest)
	return ok
}

func ancestorOwner(path string, owners map[string]owner) (owner, bool) {
	for {
		if o, ok := owners[path]; ok {
			return o, true
		}
		parent := filepath.Dir(path)
		if parent == path {
			return owner{}, false
		}
		path = parent
	}
}

func (i ownership) linkOwner(target, dest string) (owner, bool) {
	for _, cl := range i.explicit[target] {
		if sameDestination(cl.source, dest) {
			return cl.owner, true
		}
	}
	path := entryPath(dest)
	if o, ok := ancestorOwner(path, i.entries); ok {
		return o, true
	}
	resolved := canonical(dest)
	if o, ok := ancestorOwner(resolved, i.entries); ok {
		return o, true
	}
	// A config link can name a source inside a package without changing who
	// owns other links that use that package's deployable entries.
	if o, ok := ancestorOwner(path, i.configured); ok {
		return o, true
	}
	if o, ok := ancestorOwner(resolved, i.configured); ok {
		return o, true
	}
	if _, err := os.Stat(dest); os.IsNotExist(err) {
		if o, ok := ancestorOwner(resolved, i.roots); ok {
			if pkg, ok := ancestorOwner(resolved, i.packages); ok && pkg.repo == o.repo {
				return pkg, true
			}
			return o, true
		}
	}
	return owner{}, false
}

// OwnsLink reclassifies an observed destination using the same source inventory
// as planning. The caller reads the symlink itself, not its referent.
func (p *Plan) OwnsLink(target, dest string) bool {
	return p.ownership.owns(target, dest)
}

func sameDestination(a, b string) bool {
	return a == b || entryPath(a) == entryPath(b) || canonical(a) == canonical(b)
}

func entryPath(path string) string {
	parent, name := filepath.Split(path)
	if parent == "" {
		return filepath.Clean(path)
	}
	return filepath.Join(canonical(parent), name)
}

// canonical resolves aliases even when a destination's trailing entries have
// been removed. Non-missing errors aren't evidence of an alias.
func canonical(path string) string { return canonicalMissing(path, 255) }

func canonicalMissing(path string, budget int) string {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		return resolved
	}
	if !os.IsNotExist(err) || budget == 0 {
		return filepath.Clean(path)
	}
	path = strings.TrimRight(path, string(filepath.Separator))
	parent, name := filepath.Split(path)
	if parent == "" {
		return filepath.Clean(path)
	}
	parent = canonicalMissing(parent, budget-1)
	if dest, err := os.Readlink(filepath.Join(parent, name)); err == nil {
		if !filepath.IsAbs(dest) {
			dest = parent + string(filepath.Separator) + dest
		}
		return canonicalMissing(dest, budget-1)
	}
	return filepath.Join(parent, name)
}

func underFailedRender(path string, failed map[string]bool) bool {
	for root := range failed {
		if pathWithin(path, root) || pathWithin(entryPath(path), entryPath(root)) {
			return true
		}
	}
	return false
}

func (i ownership) inRepo(dest string) bool {
	if _, ok := ancestorOwner(entryPath(dest), i.roots); ok {
		return true
	}
	_, ok := ancestorOwner(canonical(dest), i.roots)
	return ok
}
