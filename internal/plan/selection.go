package plan

import (
	"fmt"
	"os"
	"path/filepath"
)

// selectionPolicy distinguishes an explicit narrowing from a full selection.
// Profile packages narrow only their repo; CLI names and --with narrow all.
type selectionPolicy struct {
	selected map[owner]bool
	additive bool
	narrow   map[int]bool
}

func (s selectionPolicy) protects(o owner) bool {
	return o.name != "" && !s.selected[o] && (s.additive || s.narrow[o.repo])
}

func (p *planner) adoptDirectory(target, source string) (*Action, error) {
	path, err := p.selectionPolicy.protectedLink(p.l.ownership, target)
	if err != nil {
		return nil, err
	}
	if path != "" {
		return &Action{Type: Conflict, Target: target, Detail: "directory holds a link to an unselected package or group: " + Abbrev(path, p.home)}, nil
	}
	return &Action{Type: Adopt, Target: target, Source: source, Detail: "merge target contents into source"}, nil
}

// CheckAdopt checks that a directory still doesn't hold links to packages
// protected by this run's selection before any of its contents can move.
func (p *Plan) CheckAdopt(target string) error {
	path, err := p.selection.protectedLink(p.ownership, target)
	if err != nil {
		return err
	}
	if path != "" {
		return fmt.Errorf("directory holds a link to an unselected package or group: %s", path)
	}
	return nil
}

func (s selectionPolicy) protectedLink(i ownership, target string) (string, error) {
	if !s.additive && len(s.narrow) == 0 {
		return "", nil
	}
	found := ""
	err := filepath.WalkDir(target, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.Type()&os.ModeSymlink == 0 {
			return err
		}
		dest, err := ReadLinkDestination(path)
		if err != nil {
			return err
		}
		if o, ok := i.linkOwner(path, dest); ok && s.protects(o) {
			found = path
			return filepath.SkipAll
		}
		return nil
	})
	return found, err
}
