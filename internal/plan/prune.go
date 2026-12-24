package plan

import (
	"os"
	"path/filepath"
	"sort"
)

func (p *planner) prune(failed map[string]bool) ([]Action, error) {
	var actions []Action
	consider := func(path string) {
		if a := p.pruneLink(path, failed); a != nil {
			actions = append(actions, *a)
		}
	}
	err := p.l.visitInventoryDirs(func(dir string, entries []os.DirEntry) error {
		if p.underMigrating(dir) || underAny(dir, p.replacing) || underAny(dir, p.adopting) {
			return nil
		}
		for _, d := range entries {
			if d.Type()&os.ModeSymlink != 0 {
				consider(filepath.Join(dir, d.Name()))
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Outside home the only candidates are exact configured targets. Use the
	// same real-parent check as unlink before reading or removing one.
	scan := directoryScan{home: p.home, checked: map[string]bool{}}
	seen := map[string]bool{}
	for _, cl := range p.l.config {
		path := cl.target
		if pathWithin(path, p.home) || seen[path] {
			continue
		}
		seen[path] = true
		real, err := scan.real(filepath.Dir(path))
		if err != nil {
			return nil, err
		}
		if real {
			consider(path)
		}
	}
	sort.Slice(actions, func(i, j int) bool { return actions[i].Target < actions[j].Target })
	return actions, nil
}

func (p *planner) pruneLink(path string, failed map[string]bool) *Action {
	// Keep paths the selection still intends to place. This includes contested
	// targets that will be relinked, missing config sources, and failed renders.
	if p.skipPrune[path] || p.selectedPlacement(path) {
		return nil
	}
	dest, err := ReadLinkDestination(path)
	if err != nil {
		return nil
	}
	o, ok := p.l.ownership.linkOwner(path, dest)
	if !ok || !p.mayPrune(o) || holdPrune(dest, failed) {
		return nil
	}
	return &Action{Type: Prune, Target: path, Previous: dest, Home: p.home, Detail: "not in the current selection"}
}

// A selected folded directory owns its whole destination tree. Don't clean
// underneath it, even if a conflict kept us from folding it on this run.
func (p *planner) selectedPlacement(path string) bool {
	for d := path; ; d = filepath.Dir(d) {
		if link, ok := p.planned[d]; ok && p.selected[link.pkg] && (d == path || link.isDir) {
			return true
		}
		if d == p.home || d == filepath.Dir(d) {
			return false
		}
	}
}

// If the requested templates aren't ready, don't strip working links from
// the previous selection. Dangling links outside failed output can go.
func holdPrune(dest string, failed map[string]bool) bool {
	if len(failed) == 0 {
		return false
	}
	if underFailedRender(dest, failed) {
		return true
	}
	_, err := os.Stat(dest)
	return !os.IsNotExist(err)
}
