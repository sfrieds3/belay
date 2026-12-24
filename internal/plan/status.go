package plan

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"syscall"

	"github.com/sfrieds3/belay/internal/manageddir"
)

// ObservedLink describes a deployed symlink. Repo is empty for machine-wide
// local or foreign links. Package is empty when a repo-owned link cannot be
// attributed to a known package.
type ObservedLink struct {
	Target, Destination string
	Repo, Package       string
	Local, Dangling     bool
}

// Managed reports whether the link belongs to a repo or local [links].
func (l ObservedLink) Managed() bool { return l.Local || l.Repo != "" }

// Report compares the selected deployment with the current link inventory.
type Report struct {
	Actions []Action
	Links   []ObservedLink
}

// Status inspects the full layout of the supplied repos and computes the plan
// for the selected packages. It never applies actions or proposes adoption
// or backup.
func Status(opts Options) (*Report, error) {
	opts.Adopt, opts.Backup = false, false
	p, actions, err := deployment(opts)
	if err != nil {
		return nil, err
	}
	links, err := p.l.inventory()
	if err != nil {
		return nil, err
	}
	return &Report{Actions: actions, Links: links}, nil
}

// inventory visits the direct entries of layout directories that exist on
// disk, stopping at symlinks. Home is a scan root for repo-owned links, not
// for unrelated links. Outside home, only explicit config targets are checked.
func (l *layout) inventory() ([]ObservedLink, error) {
	s := linkInventory{l: l}
	if err := l.visitInventoryDirs(func(dir string, entries []os.DirEntry) error { return s.scanDir(dir, entries) }); err != nil {
		return nil, err
	}
	if err := s.scanExplicitTargets(); err != nil {
		return nil, err
	}
	sort.Slice(s.links, func(i, j int) bool {
		a, b := s.links[i], s.links[j]
		if a.Repo != b.Repo {
			return a.Repo < b.Repo
		}
		if a.Package != b.Package {
			return a.Package < b.Package
		}
		return a.Target < b.Target
	})
	return s.links, nil
}

func (l *layout) inventoryDirs() map[string]bool {
	parents := map[string]bool{l.home: true}
	for path, n := range l.nodes {
		if !pathWithin(path, l.home) {
			continue
		}
		if !n.isDir || n.config {
			path = filepath.Dir(path)
		}
		for pathWithin(path, l.home) && !parents[path] {
			parents[path] = true
			path = filepath.Dir(path)
		}
	}
	return parents
}

// visitInventoryDirs starts at home and known layout directories. A marker
// lets us recover an old layout through its belay-created directories only.
// Never descend through a symlink or an unrelated, unmarked directory.
func (l *layout) visitInventoryDirs(visit func(string, []os.DirEntry) error) error {
	seen := l.inventoryDirs()
	queue := make([]string, 0, len(seen))
	for dir := range seen {
		queue = append(queue, dir)
	}
	sort.Strings(queue)
	scan := directoryScan{home: l.home, checked: map[string]bool{}}
	for i := 0; i < len(queue); i++ {
		dir := queue[i]
		real, err := scan.real(dir)
		if l.stop(err) {
			return err
		}
		if !real {
			continue
		}
		entries, err := listDir(dir)
		if l.stop(err) {
			return err
		}
		if err != nil {
			continue
		}
		if err := visit(dir, entries); l.stop(err) {
			return err
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			path := filepath.Join(dir, entry.Name())
			if !seen[path] && manageddir.IsMarked(path) {
				seen[path] = true
				queue = append(queue, path)
			}
		}
	}
	return nil
}

type linkInventory struct {
	l     *layout
	links []ObservedLink
}

func (s *linkInventory) scanDir(dir string, entries []os.DirEntry) error {
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink == 0 {
			continue
		}
		target := filepath.Join(dir, entry.Name())
		_, inLayout := s.l.nodes[target]
		if err := s.add(target, dir != s.l.home || inLayout || s.l.real[target]); s.l.stop(err) {
			return err
		}
	}
	return nil
}

func (s *linkInventory) scanExplicitTargets() error {
	for _, target := range slices.Sorted(maps.Keys(s.l.ownership.explicit)) {
		if pathWithin(target, s.l.home) && target != s.l.home {
			continue // covered by the directory scan
		}
		if err := s.scanExplicitTarget(target); s.l.stop(err) {
			return err
		}
	}
	return nil
}

func (s *linkInventory) scanExplicitTarget(target string) error {
	info, err := os.Lstat(target)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return s.add(target, true)
	}
	return nil
}

func (s *linkInventory) add(target string, includeForeign bool) error {
	dest, err := ReadLinkDestination(target)
	if err != nil {
		return err
	}
	link := ObservedLink{Target: target, Destination: dest}
	if o, ok := s.l.ownership.linkOwner(target, dest); ok {
		if o == localLinksOwner {
			link.Local = true
		} else {
			link.Repo, link.Package = s.l.repos[o.repo], o.name
		}
	} else if !includeForeign && !s.l.ownership.inRepo(dest) {
		return nil
	}
	if _, err := os.Stat(target); err != nil {
		if !os.IsNotExist(err) && !errors.Is(err, syscall.ELOOP) && !errors.Is(err, syscall.ENOTDIR) {
			return err
		}
		link.Dangling = true
	}
	s.links = append(s.links, link)
	return nil
}
