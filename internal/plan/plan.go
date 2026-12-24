package plan

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/sfrieds3/belay/internal/manifest"
)

// ActionType is what a plan wants to do with one path.
type ActionType string

const (
	// Create makes a new symlink (or a missing directory).
	Create ActionType = "create"
	// Relink replaces one of our symlinks that points at the wrong place.
	Relink ActionType = "relink"
	// Migrate replaces one of our folded directory symlinks with a real directory.
	Migrate ActionType = "migrate"
	// Replace folds a real directory holding only our matching or stale links.
	Replace ActionType = "replace"
	// Adopt moves an existing real file or directory into the link source,
	// then creates the link.
	Adopt ActionType = "adopt"
	// Prune removes one of our symlinks that is dangling or no longer planned.
	Prune ActionType = "prune"
	// UnlinkLink removes a selected package or group symlink.
	UnlinkLink ActionType = "unlink"
	// RemoveDir removes an empty directory that belay created.
	RemoveDir ActionType = "rmdir"
	// Conflict is a path belay refuses to touch.
	Conflict ActionType = "conflict"
	// Missing is a config link whose source does not exist. It changes
	// nothing and is not an error.
	Missing ActionType = "missing"
	// Render syncs a package's generated directory to its rendered
	// templates. Target is the directory and Files the desired content.
	Render ActionType = "render"
)

// RenderFile is one file a Render action writes: its content and permission
// bits, taken from the template.
type RenderFile struct {
	Content []byte
	Mode    fs.FileMode
}

// Action is one planned filesystem change.
type Action struct {
	Type     ActionType
	Target   string
	Source   string
	Detail   string
	Home     string // trusted home root for removal actions
	Previous string // observed destination of a link being replaced or removed
	// RenderFailed distinguishes a failed render from a placement conflict.
	RenderFailed bool
	// Files is a Render action's desired directory content, keyed by path
	// relative to Target. It is never serialized.
	Files map[string]RenderFile
}

// Changed reports whether applying the action modifies the filesystem.
func (a Action) Changed() bool {
	switch a.Type {
	case Create, Relink, Migrate, Replace, Adopt, Prune, UnlinkLink, RemoveDir, Render:
		return true
	}
	return false
}

// IsConflict reports whether the action is a refusal.
func (a Action) IsConflict() bool { return a.Type == Conflict }

// Options controls plan construction.
type Options struct {
	// Repos are the repos to plan together. Targets are folded across all of
	// them, so they must share one home.
	Repos []RepoSpec
	Home  string
	// LocalLinks are machine-wide target -> source placements, independent of
	// repo roots. Both sides must be absolute or relative to home via ~/.
	LocalLinks map[string]string
	// With and Packages are command-line selections applied to every repo.
	// Packages overrides any per-repo profile packages.
	With     []string
	Packages []string
	// NoPrune keeps stale links in place.
	NoPrune bool
	// Adopt moves existing real files and directories into their link
	// sources instead of reporting a conflict.
	Adopt bool
	// Pending is a real target about to be added to the repo: the plan reads
	// its source as already holding the target's contents and adopts the
	// target (and any real entries below it) instead of conflicting.
	Pending *Pending
	// Vars are the merged template variable sets (.Vars in a template).
	Vars map[string]map[string]any
}

// Plan is an ordered set of actions.
type Plan struct {
	ownership ownership
	Actions   []Action
	// Packages is the discovered package list, for callers that report on it.
	Packages []Package
}

// HasConflicts reports whether any action is a conflict.
func (p *Plan) HasConflicts() bool {
	for _, a := range p.Actions {
		if a.IsConflict() {
			return true
		}
	}
	return false
}

// HasChanges reports whether anything would change on disk.
func (p *Plan) HasChanges() bool {
	for _, a := range p.Actions {
		if a.Changed() {
			return true
		}
	}
	return false
}

// Names returns the repo's package and optional group names, sorted. It is
// used by shell completion and reports nothing about the current filesystem.
func Names(repo string, cfg *manifest.Config) ([]string, error) {
	repo, err := filepath.Abs(repo)
	if err != nil {
		return nil, err
	}
	pkgs, err := discover(nil, repo, cfg.Optional, nil)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(pkgs)+len(cfg.Optional))
	for _, p := range pkgs {
		names = append(names, p.Name)
	}
	for name := range cfg.Optional {
		names = append(names, name)
	}
	sort.Strings(names)
	return slices.Compact(names), nil
}

// Discover returns the repo's packages, sorted by name.
func Discover(repo string, cfg *manifest.Config) ([]Package, error) {
	repo, err := filepath.Abs(repo)
	if err != nil {
		return nil, err
	}
	return discover(nil, repo, cfg.Optional, nil)
}

// Build computes the plan for the selected packages of every repo.
func Build(opts Options) (*Plan, error) {
	p, err := newPlanner(opts, false)
	if err != nil {
		return nil, err
	}
	actions, err := p.actions()
	if err != nil {
		return nil, err
	}
	return &Plan{Actions: actions, Packages: p.l.pkgs, ownership: p.l.ownership}, nil
}

// newPlanner builds the layout and selection. lenient lets selected claimants
// of one contested target coexist, for removal-only and read-only checks.
func newPlanner(opts Options, lenient bool) (*planner, error) {
	if len(opts.Repos) == 0 {
		return nil, fmt.Errorf("at least one repo is required")
	}
	repos := make([]RepoSpec, len(opts.Repos))
	for i, rs := range opts.Repos {
		root, err := filepath.Abs(rs.Root)
		if err != nil {
			return nil, err
		}
		rs.Root = root
		if rs.Config == nil {
			rs.Config = manifest.Default()
		}
		repos[i] = rs
	}
	home := opts.Home
	if home == "" {
		home = os.Getenv("HOME")
	}
	if home == "" {
		return nil, fmt.Errorf("home directory is required")
	}
	home, err := filepath.Abs(home)
	if err != nil {
		return nil, err
	}
	opts.Repos, opts.Home = repos, home
	l, err := buildLayout(opts, nil)
	if err != nil {
		return nil, err
	}
	selected, err := l.selectPackages(repos, opts.With, opts.Packages)
	if err != nil {
		return nil, err
	}
	if len(opts.Packages) == 0 {
		l.selectAutomaticGroups(repos, selected)
	}
	return plannerFor(l, selected, opts, lenient)
}

func plannerFor(l *layout, selected map[owner]bool, opts Options, lenient bool) (*planner, error) {
	planned, err := l.plannedFor(selected, lenient)
	if err != nil {
		return nil, err
	}
	return &planner{
		l:         l,
		home:      l.home,
		selected:  selected,
		planned:   planned,
		migrating: map[string]bool{},
		blocked:   map[string]bool{},
		replacing: map[string]bool{},
		adopting:  map[string]bool{},
		adopt:     opts.Adopt,
		noPrune:   opts.NoPrune,
		pending:   opts.Pending,
		skipPrune: map[string]bool{},
	}, nil
}

type planner struct {
	l        *layout
	home     string
	selected map[owner]bool

	planned   map[string]linkEntry
	migrating map[string]bool
	blocked   map[string]bool
	replacing map[string]bool
	adopting  map[string]bool
	adopt     bool
	noPrune   bool
	pending   *Pending
	skipPrune map[string]bool
}

func (p *planner) actions() ([]Action, error) {
	renderActions, err := p.renderActions()
	if err != nil {
		return nil, err
	}
	plans, err := p.placementActions()
	if err != nil {
		return nil, err
	}
	// A package whose templates failed to render contributes a conflict instead
	// of a generated tree, so nothing may link into it this run.
	failed := map[string]bool{}
	for _, a := range renderActions {
		if a.RenderFailed {
			failed[a.Target] = true
		}
	}
	actions := append(renderActions, deferFailedPlacements(plans, failed, p.migrating)...)
	if !p.noPrune {
		pruned, err := p.prune(failed)
		if err != nil {
			return nil, err
		}
		actions = append(actions, pruned...)
	}
	return actions, nil
}

func (p *planner) placementActions() ([]Action, error) {
	var dirActions []Action
	required := p.l.requiredDirs(p.planned, p.selected)
	dirs := make([]string, 0, len(required))
	for d := range required {
		dirs = append(dirs, d)
	}
	sort.Slice(dirs, func(i, j int) bool {
		di := strings.Count(dirs[i], string(filepath.Separator))
		dj := strings.Count(dirs[j], string(filepath.Separator))
		if di != dj {
			return di < dj
		}
		return dirs[i] < dirs[j]
	})
	for _, dir := range dirs {
		if underAny(dir, p.blocked) {
			continue
		}
		p.skipPrune[dir] = true
		if p.underMigrating(dir) {
			dirActions = append(dirActions, Action{Type: Create, Target: dir})
			continue
		}
		status, dest, err := p.inspectDir(dir)
		if err != nil {
			if p.l.stop(err) {
				return nil, err
			}
			p.blocked[dir] = true
			continue
		}
		switch status {
		case dirMissing:
			dirActions = append(dirActions, Action{Type: Create, Target: dir})
		case dirOurs:
			p.migrating[dir] = true
			dirActions = append(dirActions, Action{Type: Migrate, Target: dir, Previous: dest, Home: p.home, Detail: "folded directory -> files"})
		case dirForeign:
			p.blocked[dir] = true
			dirActions = append(dirActions, Action{Type: Conflict, Target: dir, Detail: "directory is a symlink not managed by belay"})
		case dirFile:
			p.blocked[dir] = true
			dirActions = append(dirActions, Action{Type: Conflict, Target: dir, Detail: "path is not a directory"})
		}
	}

	targets := make([]string, 0, len(p.planned))
	for target := range p.planned {
		targets = append(targets, target)
	}
	sort.Strings(targets)
	var linkActions []Action
	for _, target := range targets {
		link := p.planned[target]
		if !p.selected[link.pkg] {
			continue
		}
		if underAny(target, p.blocked) {
			continue
		}
		a, err := p.linkAction(link)
		if err != nil {
			if p.l.stop(err) {
				return nil, err
			}
			continue
		}
		if a != nil {
			switch a.Type {
			case Replace:
				p.replacing[a.Target] = true
			case Adopt:
				p.adopting[a.Target] = true
			}
			linkActions = append(linkActions, *a)
		}
	}
	sort.SliceStable(linkActions, func(i, j int) bool {
		ci, cj := linkActions[i].IsConflict(), linkActions[j].IsConflict()
		if ci != cj {
			return !ci
		}
		return linkActions[i].Target < linkActions[j].Target
	})

	return append(dirActions, linkActions...), nil
}

func (p *planner) linkAction(link linkEntry) (*Action, error) {
	if link.config {
		return p.configLinkAction(link)
	}
	target, source := link.target, link.source
	if p.underMigrating(target) {
		return &Action{Type: Create, Target: target, Source: source}, nil
	}
	info, err := os.Lstat(target)
	if err != nil {
		if os.IsNotExist(err) {
			return &Action{Type: Create, Target: target, Source: source}, nil
		}
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		resolved, err := ReadLinkDestination(target)
		if err != nil {
			return nil, err
		}
		if !p.l.ownership.owns(target, resolved) {
			return &Action{Type: Conflict, Target: target, Detail: "symlink not managed by belay: " + resolved}, nil
		}
		if sameDestination(resolved, source) {
			return nil, nil
		}
		return &Action{Type: Relink, Target: target, Source: source, Previous: resolved, Home: p.home}, nil
	}
	if p.pending != nil && pathWithin(target, p.pending.Target) {
		return &Action{Type: Adopt, Target: target, Source: source, Detail: "move target into source"}, nil
	}
	if info.IsDir() {
		if link.isDir {
			ok, err := p.canReplace(target)
			if err != nil {
				return nil, err
			}
			if ok {
				return &Action{Type: Replace, Target: target, Source: source, Home: p.home, Detail: "directory -> link"}, nil
			}
			if p.adopt {
				return &Action{Type: Adopt, Target: target, Source: source, Detail: "merge target contents into source"}, nil
			}
		}
		return &Action{Type: Conflict, Target: target, Detail: "target is a real directory; move it aside"}, nil
	}
	if p.adopt {
		return &Action{Type: Adopt, Target: target, Source: source, Detail: "move target into source"}, nil
	}
	return &Action{Type: Conflict, Target: target, Detail: "target exists and is not a symlink"}, nil
}

// configLinkAction plans one explicit link. Machine-wide entries do not
// adopt real files into external sources.
func (p *planner) configLinkAction(link linkEntry) (*Action, error) {
	target, source := link.target, link.source
	sourceInfo, err := p.l.fs.lstat(source)
	if err != nil {
		if os.IsNotExist(err) {
			return &Action{Type: Missing, Target: target, Source: source, Detail: "source missing: " + Abbrev(source, p.home)}, nil
		}
		return nil, err
	}
	if p.underMigrating(target) {
		return &Action{Type: Create, Target: target, Source: source}, nil
	}
	info, err := os.Lstat(target)
	if err != nil {
		if os.IsNotExist(err) {
			return &Action{Type: Create, Target: target, Source: source}, nil
		}
		return nil, err
	}
	local := link.pkg == localLinksOwner
	if info.Mode()&os.ModeSymlink != 0 {
		resolved, err := ReadLinkDestination(target)
		if err != nil {
			return nil, err
		}
		if sameDestination(resolved, source) {
			return nil, nil
		}
		if !p.l.ownership.owns(target, resolved) {
			return &Action{Type: Conflict, Target: target, Detail: "symlink not managed by belay: " + resolved}, nil
		}
		return &Action{Type: Relink, Target: target, Source: source, Previous: resolved, Home: p.home}, nil
	}
	if info.IsDir() {
		if !local && p.adopt && sourceInfo.IsDir() {
			return &Action{Type: Adopt, Target: target, Source: source, Detail: "merge target contents into source"}, nil
		}
		return &Action{Type: Conflict, Target: target, Detail: "target is a real directory; move it aside"}, nil
	}
	if !local && p.adopt && !sourceInfo.IsDir() {
		return &Action{Type: Adopt, Target: target, Source: source, Detail: "move target into source"}, nil
	}
	return &Action{Type: Conflict, Target: target, Detail: "target exists and is not a symlink"}, nil
}

// canReplace reports whether target contains only directories and managed
// links. Links at planned nodes must match; unplanned links can be pruned
// as part of the replacement, even when their destinations no longer exist.
func (p *planner) canReplace(target string) (bool, error) {
	ok := true
	err := filepath.WalkDir(target, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if path != target && d.Type()&os.ModeSymlink != 0 {
			resolved, err := ReadLinkDestination(path)
			if err != nil {
				return err
			}
			if p.l.ownership.owns(path, resolved) {
				n := p.l.nodes[path]
				if n == nil && !p.noPrune || n != nil && sameDestination(resolved, n.source) {
					return nil
				}
				if link, ok := p.planned[path]; ok && sameDestination(resolved, link.source) {
					return nil
				}
			}
		}
		ok = false
		return filepath.SkipAll
	})
	return ok && err == nil, err
}

func (p *planner) pruneRoots() []string {
	roots := map[string]bool{p.home: true}
	for target, n := range p.l.nodes {
		if !n.isDir || !p.l.real[target] || !pathWithin(target, p.home) {
			continue
		}
		for o := range n.pkgs {
			if p.selected[o] {
				roots[target] = true
				break
			}
		}
	}
	sorted := make([]string, 0, len(roots))
	for root := range roots {
		sorted = append(sorted, root)
	}
	sort.Strings(sorted)
	return sorted
}

func (p *planner) prune(failed map[string]bool) ([]Action, error) {
	seen := map[string]bool{}
	var actions []Action
	dirs := directoryScan{home: p.home, checked: map[string]bool{}}
	for _, root := range p.pruneRoots() {
		if p.underMigrating(root) || underAny(root, p.replacing) || underAny(root, p.adopting) {
			continue
		}
		real, err := dirs.real(root)
		if err != nil {
			return nil, err
		}
		if !real {
			continue
		}
		entries, err := listDir(root)
		if err != nil {
			return nil, err
		}
		for _, d := range entries {
			if d.Type()&os.ModeSymlink == 0 {
				continue
			}
			path := filepath.Join(root, d.Name())
			if seen[path] {
				continue
			}
			if p.skipPrune[path] || underAny(path, p.replacing) || underAny(path, p.adopting) {
				continue
			}
			// Preserve folded links until a run can migrate them to real directories.
			if _, planned := p.planned[path]; planned || p.l.real[path] {
				continue
			}
			resolved, err := ReadLinkDestination(path)
			if err != nil {
				continue // vanished or unreadable: leave it
			}
			// Keep the last good output reachable while its tree cannot render.
			if !p.l.ownership.owns(path, resolved) || underFailedRender(resolved, failed) {
				continue
			}
			seen[path] = true
			actions = append(actions, Action{Type: Prune, Target: path, Previous: resolved, Home: p.home})
		}
	}
	sort.Slice(actions, func(i, j int) bool { return actions[i].Target < actions[j].Target })
	return actions, nil
}

// pathWithin reports whether path is root or below it, lexically.
func pathWithin(path, root string) bool {
	path, root = filepath.Clean(path), filepath.Clean(root)
	if path == root {
		return true
	}
	return strings.HasPrefix(path, root+string(filepath.Separator))
}

// deferFailedPlacements keeps a folded link intact if its migration would
// leave out a replacement. Its dependent actions must wait as well.
func deferFailedPlacements(actions []Action, failed, migrating map[string]bool) []Action {
	if len(failed) == 0 {
		return actions
	}
	deferred := map[string]bool{}
	for _, a := range actions {
		if a.Source == "" || !underAny(a.Source, failed) {
			continue
		}
		deferred[a.Target] = true
		for d := filepath.Dir(a.Target); d != filepath.Dir(d); d = filepath.Dir(d) {
			if migrating[d] {
				deferred[d] = true
				break
			}
		}
	}
	// Keep the migration markers so pruning still skips the folded subtree.
	return slices.DeleteFunc(actions, func(a Action) bool { return underAny(a.Target, deferred) })
}

func underAny(path string, set map[string]bool) bool {
	for root := range set {
		if pathWithin(path, root) {
			return true
		}
	}
	return false
}

// underMigrating reports whether path is inside a directory that will be
// replaced by a real directory this run.
func (p *planner) underMigrating(path string) bool {
	for d := filepath.Dir(path); ; d = filepath.Dir(d) {
		if p.migrating[d] {
			return true
		}
		if d == filepath.Dir(d) {
			return false
		}
	}
}

// ReadLinkDestination reads the final link without following it. Resolve its
// destination's parent before cleaning so a symlink followed by .. retains its
// filesystem meaning. Keep the final source entry for ownership attribution.
func ReadLinkDestination(path string) (string, error) {
	dest, err := os.Readlink(path)
	if err != nil {
		return "", err
	}
	lexical := filepath.Clean(dest)
	if !filepath.IsAbs(dest) {
		parent := filepath.Dir(path)
		lexical = filepath.Join(parent, dest)
		dest = canonical(parent) + string(filepath.Separator) + dest
	}
	actual := entryPath(dest)
	if entryPath(lexical) == actual {
		return lexical, nil
	}
	return actual, nil
}

// Abbrev replaces the home prefix with "~".
func Abbrev(path, home string) string {
	path, home = filepath.Clean(path), filepath.Clean(home)
	if path == home {
		return "~"
	}
	if strings.HasPrefix(path, home+string(filepath.Separator)) {
		return "~/" + strings.TrimPrefix(path, home+string(filepath.Separator))
	}
	return path
}

type dirStatus int

const (
	dirMissing dirStatus = iota
	dirReal
	dirOurs
	dirForeign
	dirFile
)

func (p *planner) inspectDir(path string) (dirStatus, string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return dirMissing, "", nil
		}
		return 0, "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		resolved, err := ReadLinkDestination(path)
		if err != nil {
			return 0, "", err
		}
		if p.l.ownership.owns(path, resolved) {
			return dirOurs, resolved, nil
		}
		return dirForeign, resolved, nil
	}
	if info.IsDir() {
		return dirReal, "", nil
	}
	return dirFile, "", nil
}
