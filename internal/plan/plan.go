package plan

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/sfrieds3/belay/internal/manifest"
	"github.com/sfrieds3/belay/internal/render"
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
	// Backup moves an occupied target aside before creating the link.
	Backup ActionType = "backup"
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
	Type         ActionType
	Target       string
	Source       string
	Detail       string
	Home         string            // trusted home root for removal actions
	Previous     string            // observed destination of a link being replaced or removed
	ReplaceLinks map[string]string // observed links approved for re-folding
	cleanup      []string          // destinations of links that disappear during a layout change
	// Mode is the permission bits of a directory a Create or Migrate makes;
	// zero means the default.
	Mode fs.FileMode
	// Blockage explains a Conflict at a wanted path. It is nil for conflicts
	// that are not about placing a link or directory.
	Blockage *Blockage
	// BackupPath is the destination of the displaced entry for a Backup action.
	BackupPath string
	// RenderFailed distinguishes a failed render from a placement conflict.
	RenderFailed bool
	// Edited marks a conflict over generated output changed since belay wrote
	// it.
	Edited bool
	// Files is a Render action's desired directory content, keyed by path
	// relative to Target. On an Edited conflict it holds what would replace
	// the file, keyed by "", and is empty if the template is gone. It is
	// never serialized.
	Files map[string]RenderFile
	// Package is the package whose deployment this action changes, if any.
	Package string
	// Repo indexes Package within the run's repo list.
	Repo int
}

// Changed reports whether applying the action modifies the filesystem.
func (a Action) Changed() bool {
	switch a.Type {
	case Create, Relink, Migrate, Replace, Adopt, Backup, Prune, UnlinkLink, RemoveDir, Render:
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
	// Folding lists the machine's repos that this run leaves out. They keep
	// directories real as they would in a full run, and nothing else: none of
	// their entries are deployed, owned, or pruned.
	Folding []RepoSpec
	Home    string
	// LocalLinks are machine-wide target -> source placements, independent of
	// repo roots. They override repo config links at the same target. Both
	// sides must be absolute or relative to home via ~/.
	LocalLinks map[string]string
	// LocalShared keeps matching machine-wide shared entries on explicit repo
	// runs. Unmatched entries may refer to repos not included in the run.
	LocalShared []string
	// LocalInclude lists machine-wide include entries that may match nothing on
	// explicit repo runs. They are already merged into each repo's config.
	LocalInclude map[string][]string
	// With and Packages are command-line selections applied to every repo.
	With     []string
	Packages []string
	// NoPrune keeps stale links in place.
	NoPrune bool
	// Converge permits pruning links outside a complete, resolved selection.
	Converge bool
	// Adopt moves existing real files and directories into their link
	// sources instead of reporting a conflict.
	Adopt bool
	// Backup preserves conflicting link targets beside their original paths.
	Backup bool
	// Pending is a real target about to be added to the repo: the plan reads
	// its source as already holding the target's contents and adopts the
	// target (and any real entries below it) instead of conflicting.
	Pending *Pending
	// Vars are the merged template variable sets (.Vars in a template).
	Vars map[string]map[string]any
	// Secrets names the keys of Vars to keep out of diffs.
	Secrets render.Secrets
}

// Plan is an ordered set of actions.
type Plan struct {
	ownership ownership
	selection selectionPolicy
	Actions   []Action
	// Packages is the discovered package list, for callers that report on it.
	Packages []Package
	// Track lists generated directories that are up to date but lack digest
	// records. Applying them changes no content, so they are not Actions.
	Track []Action
	// Selected is the package set this plan deploys, sorted by repo and name.
	Selected []Package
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
	pkgs, err := discover(nil, repo, cfg, nil)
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
	return discover(nil, repo, cfg, nil)
}

// Build computes the plan for the selected packages of every repo.
func Build(opts Options) (*Plan, error) {
	p, actions, err := deployment(opts)
	if err != nil {
		return nil, err
	}
	return &Plan{Actions: actions, Packages: p.l.pkgs, Selected: p.selectedPackages(), ownership: p.l.ownership, selection: p.selectionPolicy, Track: p.track}, nil
}

func deployment(opts Options) (*planner, []Action, error) {
	p, err := newPlanner(opts, false)
	if err != nil {
		return nil, nil, err
	}
	actions, err := p.actions()
	return p, actions, err
}

// newPlanner builds the layout and selection. lenient lets selected claimants
// of one contested target coexist, for removal-only and read-only checks.
func newPlanner(opts Options, lenient bool) (*planner, error) {
	if opts.Adopt && opts.Backup {
		return nil, fmt.Errorf("--adopt and --backup are mutually exclusive")
	}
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
		l:               l,
		home:            l.home,
		selectionPolicy: selectionPolicy{selected: selected, additive: !opts.Converge},
		planned:         planned,
		migrating:       map[string]bool{},
		blocked:         map[string]bool{},
		replacing:       map[string]bool{},
		adopting:        map[string]bool{},
		adopt:           opts.Adopt,
		backup:          opts.Backup,
		noPrune:         opts.NoPrune,
		pending:         opts.Pending,
		skipPrune:       map[string]bool{},
	}, nil
}

type planner struct {
	l    *layout
	home string
	selectionPolicy

	planned   map[string]linkEntry
	migrating map[string]bool
	blocked   map[string]bool
	replacing map[string]bool
	adopting  map[string]bool
	adopt     bool
	backup    bool
	noPrune   bool
	pending   *Pending
	skipPrune map[string]bool
	track     []Action
}

// selectedPackages returns the packages the current selection deploys.
func (p *planner) selectedPackages() []Package {
	out := make([]Package, 0, len(p.selected))
	for _, pkg := range p.l.pkgs {
		if p.selected[owner{repo: pkg.Repo, name: pkg.Name}] {
			out = append(out, pkg)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Repo != out[j].Repo {
			return out[i].Repo < out[j].Repo
		}
		return out[i].Name < out[j].Name
	})
	return out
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
			failed[filepath.Join(a.Source, generatedDir)] = true
		}
	}
	actions := append(renderActions, deferFailedPlacements(plans, failed)...)
	if p.mayPrune() {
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
		mode, _ := p.l.alwaysRealMode(dir)
		if p.underMigrating(dir) {
			dirActions = append(dirActions, Action{Type: Create, Target: dir, Mode: mode})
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
			dirActions = append(dirActions, Action{Type: Create, Target: dir, Mode: mode})
		case dirOurs:
			a := p.migrationAction(dir, dest)
			a.Mode = mode
			if a.IsConflict() {
				p.blocked[dir] = true
			} else {
				p.migrating[dir] = true
			}
			dirActions = append(dirActions, a)
		case dirForeign:
			p.blocked[dir] = true
			dirActions = append(dirActions, Action{Type: Conflict, Target: dir, Detail: "directory is a symlink not managed by belay", Blockage: &Blockage{
				Found: foreignSymlink(dir), Fix: "check where it points, then move the symlink aside", Holds: p.holds(dir),
			}})
		case dirFile:
			p.blocked[dir] = true
			dirActions = append(dirActions, Action{Type: Conflict, Target: dir, Detail: "path is not a directory", Blockage: &Blockage{
				Found: "real file", Fix: "move it aside", Holds: p.holds(dir),
			}})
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
		if a != nil && a.IsConflict() {
			inside, ok, err := p.linkInside(link)
			if err != nil {
				if p.l.stop(err) {
					return nil, err
				}
				continue
			}
			if ok {
				linkActions = append(linkActions, inside...)
				continue
			}
		}
		if a != nil {
			switch a.Type {
			case Replace, Backup:
				p.replacing[a.Target] = true
			case Adopt:
				if err := CheckAdoption(a.Target, a.Source, p.l.ownership.owns); err != nil {
					a = &Action{Type: Conflict, Target: a.Target, Detail: err.Error()}
				} else {
					p.adopting[a.Target] = true
				}
			}
			if a.IsConflict() {
				p.explain(a, link)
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

func (p *planner) migrationAction(target, dest string) Action {
	o, _ := p.l.ownership.linkOwner(target, dest)
	unselected := o.name != "" && !p.selected[o]
	if p.protects(o) || p.noPrune && unselected {
		return Action{Type: Conflict, Target: target, Detail: "folded link belongs to an unselected package or group"}
	}
	a := Action{Type: Migrate, Target: target, Previous: dest, Home: p.home, Detail: "folded directory -> files"}
	if unselected {
		a.Detail += "; removes folded link not in the current selection"
		a.cleanup = []string{dest}
	}
	return a
}

func (p *planner) linkAction(link linkEntry) (*Action, error) {
	a, err := p.linkActionFor(link)
	if err != nil || a == nil {
		return a, err
	}
	if !link.config {
		a.Package, a.Repo = link.pkg.name, link.pkg.repo
	}
	return a, nil
}

func (p *planner) linkActionFor(link linkEntry) (*Action, error) {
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
		return p.linkChange(link, info, resolved)
	}
	if p.pending != nil && pathWithin(target, p.pending.Target) {
		return &Action{Type: Adopt, Target: target, Source: source, Detail: "move target into source"}, nil
	}
	if info.IsDir() {
		if link.isDir {
			links, ok, err := p.replaceLinks(target)
			if err != nil {
				return nil, err
			}
			if ok {
				return p.replaceAction(target, source, links), nil
			}
			if p.adopt {
				return p.adoptDirectory(target, source)
			}
		}
		return p.backupConflict(link, info, "target is a real directory; move it aside")
	}
	if p.adopt {
		return &Action{Type: Adopt, Target: target, Source: source, Detail: "move target into source"}, nil
	}
	return p.backupConflict(link, info, "target exists and is not a symlink")
}

// linkInside plans a package directory entry by entry, keeping the real
// directory already at its target. It succeeds only when that replaces nothing:
// any entry that would conflict leaves the directory's own conflict to stand.
// --adopt and --backup say what to do with such a directory, so they opt out.
func (p *planner) linkInside(link linkEntry) (_ []Action, kept bool, _ error) {
	if !link.isDir || link.config || p.adopt || p.backup {
		return nil, false, nil
	}
	info, err := os.Lstat(link.target)
	if err != nil || !info.IsDir() {
		return nil, false, nil
	}
	// A directory that can't be kept must leave no trace of the attempt.
	planned, replacing := p.planned, maps.Clone(p.replacing)
	defer func() {
		if !kept {
			p.planned, p.replacing = planned, replacing
		}
	}()
	var actions []Action
	var folded []string
	entries := map[string]linkEntry{}
	if len(p.l.children[link.target]) == 0 {
		return nil, false, nil
	}
	for _, target := range p.l.children[link.target] {
		n := p.l.nodes[target]
		child := linkEntry{target: target, source: n.source, isDir: n.isDir, pkg: link.pkg}
		a, err := p.linkAction(child)
		if err != nil {
			return nil, false, err
		}
		switch {
		case a == nil || a.Type == Create || a.Type == Relink:
			entries[target] = child
			if a != nil {
				actions = append(actions, *a)
			}
		case a.Type == Replace:
			folded = append(folded, a.Target)
			entries[target] = child
			actions = append(actions, *a)
		case a.IsConflict():
			inside, ok, err := p.linkInside(child)
			if err != nil || !ok {
				return nil, false, err
			}
			actions = append(actions, inside...)
		default:
			return nil, false, nil
		}
	}
	for _, target := range folded {
		p.replacing[target] = true
	}
	// Pruning now judges each link inside, not the directory as a whole. The
	// map may be the layout's own, so copy it before changing it.
	p.planned = maps.Clone(p.planned)
	delete(p.planned, link.target)
	maps.Copy(p.planned, entries)
	return actions, true, nil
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
		return p.linkChange(link, info, resolved)
	}
	if info.IsDir() {
		if !local && p.adopt && sourceInfo.IsDir() {
			return p.adoptDirectory(target, source)
		}
		return p.backupConflict(link, info, "target is a real directory; move it aside")
	}
	if !local && p.adopt && !sourceInfo.IsDir() {
		return &Action{Type: Adopt, Target: target, Source: source, Detail: "move target into source"}, nil
	}
	return p.backupConflict(link, info, "target exists and is not a symlink")
}

// An additive run can repair selected links, but cannot take over a link known
// to belong to a different, unselected package or group.
func (p *planner) linkChange(link linkEntry, info fs.FileInfo, dest string) (*Action, error) {
	target, source := link.target, link.source
	o, ours := p.l.ownership.linkOwner(target, dest)
	if !ours {
		return p.backupConflict(link, info, "symlink not managed by belay: "+dest+"; check its destination, then move the symlink aside or use --backup")
	}
	if sameDestination(dest, source) {
		return nil, nil
	}
	if p.protects(o) && !p.overridesConfigLink(link, dest) {
		return &Action{Type: Conflict, Target: target, Detail: "symlink belongs to an unselected package or group"}, nil
	}
	return &Action{Type: Relink, Target: target, Source: source, Previous: dest, Home: p.home}, nil
}

// Selection protects unselected packages and groups, except at a target
// where a local link explicitly overrides a repo's configured link.
func (p *planner) overridesConfigLink(link linkEntry, dest string) bool {
	if link.pkg != localLinksOwner {
		return false
	}
	old, ok := p.l.claimant(p.planned, link.target, dest)
	return ok && old.config && old.pkg != localLinksOwner
}

func (p *planner) mayPrune() bool { return !p.noPrune && !p.additive }

func (p *planner) replaceAction(target, source string, links map[string]string) *Action {
	a := &Action{Type: Replace, Target: target, Source: source, Home: p.home, ReplaceLinks: links, Detail: "directory -> link"}
	var removed []string
	for path, dest := range links {
		if p.l.nodes[path] == nil {
			removed = append(removed, Abbrev(path, p.home))
			a.cleanup = append(a.cleanup, dest)
		}
	}
	if len(removed) > 0 {
		sort.Strings(removed)
		a.Detail += "; not in the current selection: " + strings.Join(removed, ", ")
	}
	return a
}

// replaceLinks records exactly the links re-folding may remove. A new or
// changed entry makes a stale replacement unsafe, even if it is also ours.
func (p *planner) replaceLinks(target string) (map[string]string, bool, error) {
	links := map[string]string{}
	ok := true
	err := filepath.WalkDir(target, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if path != target && d.Type()&os.ModeSymlink != 0 {
			dest, err := ReadLinkDestination(path)
			if err != nil {
				return err
			}
			if p.canFoldLink(path, dest) {
				links[path] = dest
				return nil
			}
		}
		ok = false
		return filepath.SkipAll
	})
	return links, ok && err == nil, err
}

func (p *planner) canFoldLink(path, dest string) bool {
	o, ok := p.l.ownership.linkOwner(path, dest)
	if !ok || p.protects(o) {
		return false
	}
	if n := p.l.nodes[path]; n != nil && sameDestination(dest, n.source) {
		return true
	}
	if link, ok := p.planned[path]; ok {
		return sameDestination(dest, link.source)
	}
	return p.l.nodes[path] == nil && p.mayPrune()
}

// pathWithin reports whether path is root or below it, lexically.
func pathWithin(path, root string) bool {
	path, root = filepath.Clean(path), filepath.Clean(root)
	if path == root {
		return true
	}
	return strings.HasPrefix(path, root+string(filepath.Separator))
}

// AfterRenderFailure filters an unapplied suffix after a generated tree
// failed to write. The same rules apply to failures found during planning.
func AfterRenderFailure(actions []Action, generated string) []Action {
	return deferFailedPlacements(slices.Clone(actions), map[string]bool{generated: true})
}

// Keep folded links intact if migration would leave out a replacement.
func deferFailedPlacements(actions []Action, failed map[string]bool) []Action {
	if len(failed) == 0 {
		return actions
	}
	migrating := map[string]bool{}
	for _, a := range actions {
		if a.Type == Migrate {
			migrating[a.Target] = true
		}
	}
	deferred := map[string]bool{}
	for _, a := range actions {
		if a.Type == Migrate && deferCleanup(a, failed) {
			deferred[a.Target] = true
		}
		if a.IsConflict() || a.Source == "" || !underFailedRender(a.Source, failed) {
			continue
		}
		deferred[a.Target] = true
		if parent := nearestAncestor(a.Target, migrating); parent != "" {
			deferred[parent] = true
		}
	}
	return slices.DeleteFunc(actions, func(a Action) bool {
		return underAny(a.Target, deferred) || deferCleanup(a, failed)
	})
}

func deferCleanup(a Action, failed map[string]bool) bool {
	if a.Type == Prune {
		return holdPrune(a.Previous, failed)
	}
	return slices.ContainsFunc(a.cleanup, func(dest string) bool { return holdPrune(dest, failed) })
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
	return nearestAncestor(path, p.migrating) != ""
}

func nearestAncestor(path string, dirs map[string]bool) string {
	for d := filepath.Dir(path); ; d = filepath.Dir(d) {
		if dirs[d] {
			return d
		}
		if d == filepath.Dir(d) {
			return ""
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
