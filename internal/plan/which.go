package plan

import (
	"os"
	"path/filepath"
)

// Placement says what places a path: the link at or above it and the source
// the path resolves to. Repo and Package are empty for a machine-wide local
// [links] entry and for a link belay did not make.
type Placement struct {
	Target  string
	Source  string
	Repo    string
	Package string
	Local   bool // a machine-wide local [links] entry
	Foreign bool // a link belay did not make
}

// Which reports what places path. It answers from the full layout, so every
// package of every repo in the run owns its paths whether it is selected or
// not. It returns nil when nothing places the path.
func Which(opts Options, path string) (*Placement, error) {
	p, err := newPlanner(opts, true)
	if err != nil {
		return nil, err
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if e, ok := p.l.placedAt(path); ok {
		return p.l.placementOf(e, path), nil
	}
	pl, ok, err := p.l.foreignAt(path)
	if !ok {
		return nil, err
	}
	return pl, err
}

// placedAt returns the placement at path or at its nearest ancestor.
func (l *layout) placedAt(path string) (linkEntry, bool) {
	for target := path; ; target = filepath.Dir(target) {
		if e, ok := l.links[target]; ok {
			return e, true
		}
		if parent := filepath.Dir(target); parent == target {
			return linkEntry{}, false
		}
	}
}

func (l *layout) placementOf(e linkEntry, path string) *Placement {
	pl := &Placement{Target: e.target, Source: resolveBelow(e.target, e.source, path)}
	if e.pkg == localLinksOwner {
		pl.Local = true
	} else if e.pkg.repo >= 0 && e.pkg.repo < len(l.repos) {
		pl.Repo, pl.Package = l.repos[e.pkg.repo], e.pkg.name
	}
	return pl
}

// foreignAt reports a symlink at or above path that the layout does not place.
func (l *layout) foreignAt(path string) (*Placement, bool, error) {
	for target := path; ; target = filepath.Dir(target) {
		if info, err := os.Lstat(target); err == nil && info.Mode()&os.ModeSymlink != 0 {
			dest, err := ReadLinkDestination(target)
			if err != nil {
				return nil, false, err
			}
			return &Placement{Target: target, Source: resolveBelow(target, dest, path), Foreign: true}, true, nil
		}
		if parent := filepath.Dir(target); parent == target {
			return nil, false, nil
		}
	}
}

// resolveBelow maps path, which is at or below target, to the source it
// resolves to.
func resolveBelow(target, source, path string) string {
	rel, err := filepath.Rel(target, path)
	if err != nil || rel == "." {
		return source
	}
	return canonical(filepath.Join(source, rel))
}
