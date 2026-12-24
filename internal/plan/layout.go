// Package plan turns one or more dotfiles repos plus the current filesystem
// into an ordered list of actions: create, relink, migrate, replace, prune and
// conflict.
package plan

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/sfrieds3/belay/internal/manifest"
	"github.com/sfrieds3/belay/internal/render"
)

// Package is one deployable package directory.
type Package struct {
	Name  string
	Dir   string
	Group string // optional group name; "" is the default group
	Repo  int    // index into the plan's repo list
}

// owner identifies who contributed a target: a package, a group's links, or a
// repo's top-level links, or machine-wide local links. The repo index keeps
// same-named packages in different repos distinct.
type owner struct {
	repo int
	name string
}

func (o owner) isConfig() bool {
	return o.name == defaultLinksOwner || strings.HasPrefix(o.name, "optional.")
}

// node is one deployed target path contributed by one or more packages.
type node struct {
	target string
	source string
	isDir  bool
	pkgs   map[owner]bool
	marker bool  // a .belay-shared file sits in the source directory
	split  bool  // the source directory holds ## alternates or .tmpl templates
	config bool  // contributed by a config link, not a package
	owner  owner // the first owner to place this target
}

// configLink is one explicit target -> source placement from the config.
type configLink struct {
	target string
	source string
	owner  owner
}

// layout is the fully folded tree for every package of every repo, selected or
// not.
type layout struct {
	ownership ownership
	repos     []string
	cfgs      []*manifest.Config
	home      string
	pkgs      []Package
	groups    []map[string]bool // per repo
	nodes     map[string]*node
	children  map[string][]string // parent target -> child targets
	real      map[string]bool
	links     map[string]linkEntry // every placement the full layout makes
	config    []configLink
	fs        *overlay // repo reads, with any pending move applied
	goos      string   // the machine alternates and when conditions match
	hostname  string
	dirs      map[owner]string // package directory by owner
	templates []templateEntry  // selected .tmpl files and the links they feed
	// overlaps holds every candidate for a contested leaf target. The first
	// candidate is the fallback placement. A local override comes first and
	// masks every repo candidate; otherwise the selection picks one to deploy.
	overlaps map[string][]linkEntry
	data     render.Context // template data for this run
	report   func(error)    // doctor continues after reporting recoverable errors
}

type linkEntry struct {
	target string
	source string
	isDir  bool
	pkg    owner
	config bool
}

// templateEntry is one selected .tmpl file and the link it feeds.
type templateEntry struct {
	owner     owner
	pkg       string // package directory
	source    string // the .tmpl file
	generated string // where its rendered output lives
	target    string // the deployed target
}

// Config link owners. They share the selection namespace with package names.
const defaultLinksOwner = "links"
const localLinksRepo = -1

var localLinksOwner = owner{repo: localLinksRepo, name: defaultLinksOwner}

func groupLinksOwner(group string) string { return "optional." + group }

// discover finds top-level packages and packages one level down in groups.
// An optional entry with no explicit dir and no nested packages can name a
// top-level package directly. Group directories need not exist.
func discover(fsys *overlay, repo string, cfg *manifest.Config, report func(error)) ([]Package, error) {
	groups := cfg.Optional
	groupNames := make([]string, 0, len(groups))
	groupDirs := map[string]bool{}
	for name := range groups {
		groupNames = append(groupNames, name)
	}
	sort.Strings(groupNames)
	for _, name := range groupNames {
		if err := manifest.ValidateGroupName(name); err != nil {
			return nil, err
		}
		if dir := groups[name].Dir; dir != "" {
			groupDirs[filepath.Join(repo, dir)] = true
		}
	}
	var pkgs []Package
	names := map[string]string{}
	add := func(name, dir, group string) error {
		if (owner{name: name}).isConfig() {
			return fmt.Errorf("package %q is reserved for config links", name)
		}
		if g, ok := groups[name]; ok {
			if group != "" || g.Dir != "" {
				return fmt.Errorf("package %q has the same name as an optional group", name)
			}
			group = name
		}
		if prev, ok := names[name]; ok {
			return fmt.Errorf("package %q is both %s and %s", name, prev, dir)
		}
		names[name] = dir
		pkgs = append(pkgs, Package{Name: name, Dir: dir, Group: group})
		return nil
	}
	scan := func(parent, group string) error {
		entries, err := fsys.readDir(parent)
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			dir := filepath.Join(parent, e.Name())
			if group == "" && groupDirs[dir] {
				continue
			}
			// An included entry of a same-named top-level package is content,
			// not a nested package.
			if group != "" && groups[group].Dir == "" && slices.Contains(cfg.Include[group], e.Name()) {
				continue
			}
			ok, err := hasDeployEntry(fsys, dir, cfg.Include[e.Name()])
			if err != nil {
				if stopOnError(report, err) {
					return err
				}
				continue
			}
			if !ok {
				continue
			}
			if group != "" {
				groupDirs[parent] = true
			}
			if err := add(e.Name(), dir, group); stopOnError(report, err) {
				return err
			}
		}
		return nil
	}
	// Discover nested packages first so existing groups take precedence even
	// when the group directory also has its own dot-* entries.
	for _, name := range groupNames {
		if err := scan(filepath.Join(repo, groups[name].DirFor(name)), name); stopOnError(report, err) {
			return nil, err
		}
	}
	if err := scan(repo, ""); stopOnError(report, err) {
		return nil, err
	}
	sort.Slice(pkgs, func(i, j int) bool { return pkgs[i].Name < pkgs[j].Name })
	return pkgs, nil
}

// machineHostname is the hostname alternates and when conditions match. An
// unavailable hostname is empty and matches nothing.
func machineHostname() string {
	name, _ := os.Hostname()
	return name
}

func hasDeployEntry(fsys *overlay, dir string, include []string) (bool, error) {
	entries, err := fsys.readDir(dir)
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if deploys(e.Name(), include) {
			return true, nil
		}
	}
	return false, nil
}

// deploys reports whether a package's top-level entry deploys: dot-* always
// does, anything else only when its deploy name is included.
func deploys(name string, include []string) bool {
	return strings.HasPrefix(name, "dot-") || slices.Contains(include, deployName(name))
}

// deployName strips the .tmpl suffix and ## selector without validating them,
// so a malformed included entry is still read and reported.
func deployName(name string) string {
	base, _, _ := strings.Cut(strings.TrimSuffix(name, templateSuffix), altSuffix)
	return base
}

// mapName applies Stow --dotfiles renaming: dot-foo becomes .foo, anything
// else keeps its name.
func mapName(name string) string {
	if strings.HasPrefix(name, "dot-") {
		return "." + name[len("dot-"):]
	}
	return name
}

// altSuffix marks a machine-specific variant: dot-gitconfig##os.darwin.
const altSuffix = "##"

// templateSuffix marks a file rendered at plan time: dot-gitconfig.tmpl.
const templateSuffix = ".tmpl"

// generatedDir holds rendered templates, relative to a package. It is inside
// the repo root, so links to it stay belay's by the usual ownership rule.
const generatedDir = ".belay/generated"

// alternate is one directory entry split into the name that deploys, an
// optional machine selector, and whether it is a template.
type alternate struct {
	file     string // the name on disk, selector and .tmpl included
	name     string // the name that deploys
	kind     string // "", "os" or "host"
	value    string
	match    bool
	template bool // the entry ends in .tmpl and is rendered
}

// priority ranks a matching variant: host beats os beats the plain name.
func (a alternate) priority() int {
	switch a.kind {
	case "host":
		return 2
	case "os":
		return 1
	}
	return 0
}

// parseAlternate splits a name into its deploy name, selector and template
// flag. A trailing .tmpl is stripped first, then the first ## splits off a
// selector, so dot-gitconfig##os.darwin.tmpl is the darwin variant, rendered.
func parseAlternate(name, goos, hostname string) (alternate, error) {
	a := alternate{file: name}
	base := name
	if strings.HasSuffix(base, templateSuffix) {
		base = strings.TrimSuffix(base, templateSuffix)
		a.template = true
	}
	base, selector, ok := strings.Cut(base, altSuffix)
	if !ok {
		if base == "" {
			return alternate{}, fmt.Errorf("no file name before %q", templateSuffix)
		}
		a.name = base
		return a, nil
	}
	if base == "" {
		return alternate{}, fmt.Errorf("no file name before %q", altSuffix)
	}
	if strings.Contains(selector, altSuffix) {
		return alternate{}, fmt.Errorf("more than one %q selector", altSuffix)
	}
	kind, value, ok := strings.Cut(selector, ".")
	if !ok || value == "" {
		return alternate{}, fmt.Errorf("want %sos.NAME or %shost.NAME, got %q", altSuffix, altSuffix, selector)
	}
	a.name, a.kind, a.value = base, kind, value
	switch kind {
	case "os":
		a.match = value == goos
	case "host":
		a.match = value == hostname
	default:
		return alternate{}, fmt.Errorf("unknown selector %q (want os or host)", kind)
	}
	return a, nil
}

// selectAlternates keeps at most one variant per deploy name: host beats os
// beats the plain name, and a name whose variants all fail to match is dropped.
// The second result reports whether any alternate or template was present,
// which keeps its directory from being linked whole.
func (l *layout) selectAlternates(source string, alts []alternate) ([]alternate, bool, error) {
	best := map[string]alternate{}
	var order []string
	split := false
	for _, a := range alts {
		if a.kind != "" || a.template {
			split = true
		}
		cur, seen := best[a.name]
		if !seen {
			order = append(order, a.name)
			best[a.name] = a
			continue
		}
		chosen, err := pickVariant(cur, a)
		if err != nil {
			err = fmt.Errorf("%s: %w", source, err)
			if l.stop(err) {
				return nil, false, err
			}
			continue
		}
		best[a.name] = chosen
	}
	out := make([]alternate, 0, len(order))
	for _, name := range order {
		if a := best[name]; a.match || a.kind == "" {
			out = append(out, a)
		}
	}
	return out, split, nil
}

func junk(rel string, patterns []string) (bool, error) {
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		switch part {
		case ".DS_Store", "__pycache__", ".belay-shared":
			return true, nil
		}
		if strings.HasSuffix(part, ".pyc") {
			return true, nil
		}
		for _, pattern := range patterns {
			ok, err := filepath.Match(pattern, part)
			if err != nil {
				return false, fmt.Errorf("invalid skip pattern %q: %w", pattern, err)
			}
			if ok {
				return true, nil
			}
		}
	}
	return false, nil
}

func (l *layout) register(target, source string, isDir bool, o owner) error {
	prev := l.nodes[target]
	config := o.isConfig()
	switch {
	case prev == nil:
		l.nodes[target] = &node{target: target, source: source, isDir: isDir, pkgs: map[owner]bool{o: true}, config: config, owner: o}
	case (!isDir || config) && (!prev.isDir || prev.config):
		if err := l.addOverlap(target, prev, linkEntry{target: target, source: source, pkg: o, config: config}); err != nil {
			return err
		}
	case prev.config != config:
		return l.duplicateTarget(target, l.otherOwner(prev, o), o)
	case prev.isDir != isDir:
		return fmt.Errorf("target %s is both a file (%s) and a directory (%s)", Abbrev(target, l.home), prev.source, source)
	case prev.source != source && prev.pkgs[o]:
		return l.duplicateTarget(target, l.otherOwner(prev, o), o)
	default:
		prev.pkgs[o] = true
	}
	l.propagate(target, o)
	return nil
}

// addOverlap records an alternative placement after checking it against every
// existing claimant. Incompatible claims are errors even when unselected.
func (l *layout) addOverlap(target string, prev *node, e linkEntry) error {
	cands := l.overlaps[target]
	if cands == nil {
		cands = []linkEntry{{target: target, source: prev.source, pkg: prev.owner, config: prev.config}}
	}
	for _, c := range cands {
		if c.pkg == e.pkg && c.source == e.source && !e.config {
			return nil
		}
		if !l.canOverlap(c.pkg, e.pkg) {
			return l.duplicateTarget(target, c.pkg, e.pkg)
		}
	}
	if l.overlaps == nil {
		l.overlaps = map[string][]linkEntry{}
	}
	if e.pkg == localLinksOwner {
		l.overlaps[target] = slices.Insert(cands, 0, e)
	} else {
		l.overlaps[target] = append(cands, e)
	}
	return nil
}

// canOverlap allows a claim by an optional group to overlap a default owner
// or a different optional group, including across repos. Local links can
// override repo config links, but not package files or other local entries.
func (l *layout) canOverlap(a, b owner) bool {
	if a == localLinksOwner || b == localLinksOwner {
		return a != b && a.isConfig() && b.isConfig()
	}
	ga, gb := l.ownerGroup(a), l.ownerGroup(b)
	return (ga != "" || gb != "") && (a.repo != b.repo || ga != gb)
}

// ownerGroup returns the optional group an owner belongs to, or "".
func (l *layout) ownerGroup(o owner) string {
	if group, ok := strings.CutPrefix(o.name, "optional."); ok {
		return group
	}
	if o.isConfig() {
		return ""
	}
	p, _ := l.findPackage(o.repo, o.name)
	return p.Group
}

// propagate adds o to every existing ancestor node of target.
func (l *layout) propagate(target string, o owner) {
	for d := filepath.Dir(target); pathWithin(d, l.home); d = filepath.Dir(d) {
		n, ok := l.nodes[d]
		if !ok {
			break
		}
		n.pkgs[o] = true
		if d == l.home {
			break
		}
	}
}

func (l *layout) duplicateTarget(target string, a, b owner) error {
	return fmt.Errorf("duplicate target %s (from %s and %s)", Abbrev(target, l.home), l.ownerName(a), l.ownerName(b))
}

// ownerName renders an owner for error messages. Single-repo runs keep the bare
// name; multi-repo runs add the repo.
func (l *layout) ownerName(o owner) string {
	if o == localLinksOwner {
		return "local [links]"
	}
	if len(l.repos) == 1 {
		return o.name
	}
	return o.name + " in " + Abbrev(l.repos[o.repo], l.home)
}

// otherOwner returns an owner of n that is not o, for error messages.
func (l *layout) otherOwner(n *node, o owner) owner {
	for other := range n.pkgs {
		if other != o {
			return other
		}
	}
	for other := range n.pkgs {
		return other
	}
	return o
}

func (l *layout) walk(ri int, pkg, source, target string) error {
	info, err := l.fs.lstat(source)
	if err != nil {
		return err
	}
	o := owner{repo: ri, name: pkg}
	if info.IsDir() {
		if err := l.register(target, source, true, o); err != nil {
			return err
		}
		if _, err := l.fs.lstat(filepath.Join(source, ".belay-shared")); err == nil {
			l.nodes[target].marker = true
		}
		return l.walkChildren(ri, pkg, source, target, nil)
	}
	if !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
		return fmt.Errorf("%s: unsupported file type", source)
	}
	return l.register(target, source, false, o)
}

// walkChildren deploys the entries of one source directory into target,
// resolving ## alternates to one variant per deploy name. filter, when set,
// keeps only the raw names it accepts.
func (l *layout) walkChildren(ri int, pkg, source, target string, filter func(string) bool) error {
	alts, err := l.readAlternates(ri, source, filter)
	if err != nil {
		return err
	}
	if filter != nil {
		l.ownership.addEntries(source, owner{repo: ri, name: pkg}, alts)
	}
	selected, split, err := l.selectAlternates(source, alts)
	if err != nil {
		return err
	}
	if split {
		if n, ok := l.nodes[target]; ok {
			n.split = true
		}
	}
	for _, a := range selected {
		o := owner{repo: ri, name: pkg}
		child := filepath.Join(target, mapName(a.name))
		if a.template {
			pkgDir := l.dirs[o]
			generated := generatedPath(pkgDir, source, a.name)
			if err := l.register(child, generated, false, o); l.stop(err) {
				return err
			}
			l.templates = append(l.templates, templateEntry{
				owner:     o,
				pkg:       pkgDir,
				source:    filepath.Join(source, a.file),
				generated: generated,
				target:    child,
			})
			continue
		}
		if err := l.walk(ri, pkg, filepath.Join(source, a.file), child); l.stop(err) {
			return err
		}
	}
	return nil
}

// generatedPath maps a template's location in a package to its rendered file.
func generatedPath(pkgDir, dir, name string) string {
	rel, err := filepath.Rel(pkgDir, filepath.Join(dir, name))
	if err != nil {
		rel = name
	}
	return filepath.Join(pkgDir, generatedDir, rel)
}

// pickVariant chooses between two entries that deploy to the same name.
func pickVariant(cur, a alternate) (alternate, error) {
	switch {
	case a.kind == "" && cur.kind == "":
		return alternate{}, fmt.Errorf("%s and %s both deploy as %s", cur.file, a.file, cur.name)
	case !a.match || cur.match && cur.priority() > a.priority():
		return cur, nil
	case !cur.match || a.priority() > cur.priority():
		return a, nil
	default:
		return alternate{}, fmt.Errorf("alternates %s and %s both match this machine", cur.file, a.file)
	}
}

// readAlternates parses and junk-filters one directory's entries. filter, when
// set, keeps only the raw names it accepts.
func (l *layout) readAlternates(ri int, source string, filter func(string) bool) ([]alternate, error) {
	entries, err := l.fs.readDir(source)
	if err != nil {
		return nil, err
	}
	alts := make([]alternate, 0, len(entries))
	for _, e := range entries {
		if filter != nil && !filter(e.Name()) {
			continue
		}
		a, keep, err := l.readAlternate(ri, source, e.Name())
		if l.stop(err) {
			return nil, err
		}
		if keep {
			alts = append(alts, a)
		}
	}
	return alts, nil
}

func (l *layout) readAlternate(ri int, source, name string) (alternate, bool, error) {
	// Junk matches the name as written (so skip = ["*.tmpl"] opts out of
	// templates) and the deploy name (so a selector does not hide it).
	if skipped, err := junk(name, l.cfgs[ri].Skip); skipped || err != nil {
		return alternate{}, false, err
	}
	a, err := l.parseEntry(source, name)
	if err != nil {
		return alternate{}, false, err
	}
	skipped, err := junk(a.name, l.cfgs[ri].Skip)
	return a, !skipped && err == nil, err
}

// parseEntry splits one entry name and rejects a .tmpl directory: templates
// are files.
func (l *layout) parseEntry(source, name string) (alternate, error) {
	a, err := parseAlternate(name, l.goos, l.hostname)
	if err != nil {
		return alternate{}, fmt.Errorf("%s: %w", filepath.Join(source, name), err)
	}
	if !a.template {
		return a, nil
	}
	info, err := l.fs.lstat(filepath.Join(source, name))
	if err != nil {
		return alternate{}, err
	}
	if info.IsDir() {
		return alternate{}, fmt.Errorf("%s: %s applies to files only", filepath.Join(source, name), templateSuffix)
	}
	return a, nil
}

// addConfigLinks records the link table in target order. Only repo-scoped
// links can resolve a relative source against a repo root.
func (l *layout) addConfigLinks(o owner, links map[string]string) error {
	targets := make([]string, 0, len(links))
	for target := range links {
		targets = append(targets, target)
	}
	sort.Strings(targets)
	for _, target := range targets {
		source := expandConfigPath(links[target], l.home)
		if !filepath.IsAbs(source) {
			if o == localLinksOwner {
				err := fmt.Errorf("local [links] target %q: source %q must be absolute or ~/...; spell out the source path in the local config", target, links[target])
				if l.stop(err) {
					return err
				}
				continue
			}
			source = filepath.Join(l.repos[o.repo], source)
		}
		l.config = append(l.config, configLink{
			target: filepath.Clean(expandConfigPath(target, l.home)),
			source: filepath.Clean(source),
			owner:  o,
		})
	}
	return nil
}

// expandConfigPath replaces a leading ~ with home.
func expandConfigPath(path, home string) string {
	if path == "~" {
		return home
	}
	if strings.HasPrefix(path, "~/") {
		return filepath.Join(home, strings.TrimPrefix(path, "~/"))
	}
	return path
}

// RepoSpec is one repo in a plan: its root, its merged config, and the
// selection requested for it.
type RepoSpec struct {
	Root   string
	Config *manifest.Config
	// With deploys the named optional groups ("all" is every group).
	With []string
	// Packages restricts the run to the named packages or optional groups.
	Packages []string
}

// buildLayout maps every package of every repo into home and folds the result
// across all of them.
func buildLayout(opts Options, report func(error)) (*layout, error) {
	home := opts.Home
	l := &layout{
		ownership: ownership{roots: map[string]owner{}, packages: map[string]owner{}, entries: map[string]owner{}, configured: map[string]owner{}, explicit: map[string][]configLink{}},
		fs:        newOverlay(opts.Pending),
		home:      home,
		nodes:     map[string]*node{},
		children:  map[string][]string{},
		real:      map[string]bool{home: true},
		goos:      runtime.GOOS,
		hostname:  machineHostname(),
		dirs:      map[owner]string{},
		report:    report,
	}
	l.data = render.Machine(home)
	l.data.Vars = opts.Vars
	for _, rs := range opts.Repos {
		cfg := rs.Config
		if cfg == nil {
			cfg = manifest.Default()
		}
		l.repos = append(l.repos, rs.Root)
		l.cfgs = append(l.cfgs, cfg)
		groups := make(map[string]bool, len(cfg.Optional))
		for name := range cfg.Optional {
			groups[name] = true
		}
		l.groups = append(l.groups, groups)
	}
	l.indexRepoRoots()
	for ri, root := range l.repos {
		if err := l.addRepo(ri, root); err != nil {
			return nil, err
		}
	}
	if err := l.checkIncluded(opts.LocalInclude); err != nil {
		return nil, err
	}
	if err := l.addConfigLinks(localLinksOwner, opts.LocalLinks); err != nil {
		return nil, err
	}
	if err := l.registerConfigLinks(); err != nil {
		return nil, err
	}
	for target := range l.nodes {
		l.children[filepath.Dir(target)] = append(l.children[filepath.Dir(target)], target)
	}
	for parent := range l.children {
		sort.Strings(l.children[parent])
	}
	if err := l.decideReal(opts.LocalShared); err != nil {
		return nil, err
	}
	l.foldAsMachine(opts)
	l.place()
	l.indexOwnership()
	return l, nil
}

// foldAsMachine keeps real every directory that is real with the machine's
// other repos included, so running some of them does not refold the rest.
// Problems in those repos are not this run's to report.
func (l *layout) foldAsMachine(opts Options) {
	if len(opts.Folding) == 0 {
		return
	}
	opts.Repos = append(slices.Clip(opts.Repos), opts.Folding...)
	opts.Folding, opts.LocalInclude = nil, nil
	full, err := buildLayout(opts, func(error) {})
	if err != nil {
		return
	}
	maps.Copy(l.real, full.real)
}

func (l *layout) addRepo(ri int, root string) error {
	cfg := l.cfgs[ri]
	pkgs, err := discover(l.fs, root, cfg, l.repoReporter(root))
	if err != nil {
		err = fmt.Errorf("%s: %w", Abbrev(root, l.home), err)
		if l.stop(err) {
			return err
		}
	}
	for i := range pkgs {
		pkgs[i].Repo = ri
	}
	l.pkgs = append(l.pkgs, pkgs...)
	for _, pkg := range pkgs {
		l.dirs[owner{repo: ri, name: pkg.Name}] = pkg.Dir
	}
	for _, pkg := range pkgs {
		if err := l.walkChildren(ri, pkg.Name, pkg.Dir, l.home, func(name string) bool {
			return deploys(name, cfg.Include[pkg.Name])
		}); l.stop(err) {
			return err
		}
	}
	if err := l.addConfigLinks(owner{repo: ri, name: defaultLinksOwner}, cfg.Links); err != nil {
		return err
	}
	names := make([]string, 0, len(cfg.Optional))
	for name := range cfg.Optional {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := l.addConfigLinks(owner{repo: ri, name: groupLinksOwner(name)}, cfg.Optional[name].Links); err != nil {
			return err
		}
	}
	return nil
}

// checkIncluded rejects include entries that match nothing. Like shared, a
// match in any repo of the run counts, so local config can cover several.
// Entries in unmatched may match nothing.
func (l *layout) checkIncluded(unmatched map[string][]string) error {
	type entry struct{ pkg, name string }
	found := map[entry]bool{}
	for _, pkg := range l.pkgs {
		if len(l.cfgs[pkg.Repo].Include[pkg.Name]) == 0 {
			continue
		}
		children, err := l.fs.readDir(pkg.Dir)
		if err != nil {
			if l.stop(err) {
				return err
			}
			continue
		}
		for _, c := range children {
			found[entry{pkg.Name, deployName(c.Name())}] = true
		}
	}
	for ri, cfg := range l.cfgs {
		for _, pkg := range slices.Sorted(maps.Keys(cfg.Include)) {
			for _, name := range cfg.Include[pkg] {
				if found[entry{pkg, name}] || slices.Contains(unmatched[pkg], name) {
					continue
				}
				err := fmt.Errorf("%s: include entry %q of package %q matches nothing", l.configLabel(ri), name, pkg)
				if l.stop(err) {
					return err
				}
			}
		}
	}
	return nil
}

func (l *layout) registerConfigLinks() error {
	registered := l.config[:0]
	for _, cl := range l.config {
		info, err := l.fs.lstat(cl.source)
		if err != nil && !os.IsNotExist(err) {
			if l.stop(err) {
				return err
			}
			continue
		}
		isDir := err == nil && info.IsDir()
		if err := l.register(cl.target, cl.source, isDir, cl.owner); err != nil {
			if l.stop(err) {
				return err
			}
			continue
		}
		registered = append(registered, cl)
	}
	l.config = registered
	return nil
}

// configLabel names a repo's config file for error messages.
func (l *layout) configLabel(ri int) string {
	return Abbrev(l.repos[ri], l.home) + "/" + manifest.RepoConfigRel
}

// decideReal applies the folding rules. Home is always real.
func (l *layout) decideReal(localShared []string) error {
	// Rule 2: two or more packages in or below a directory.
	for target, n := range l.nodes {
		if n.isDir && len(n.pkgs) >= 2 {
			l.real[target] = true
		}
	}
	// The fixed parents, only where a package puts a directory there.
	for target, n := range l.nodes {
		if _, ok := l.alwaysRealMode(target); ok && n.isDir && !n.config {
			l.real[target] = true
		}
	}
	// Rule 3a: .belay-shared markers.
	for target, n := range l.nodes {
		if n.isDir && n.marker {
			l.real[target] = true
		}
	}
	// Rule 3b: config shared entries. Entries are global across the run: a
	// package name may live in any repo, and a path may be planned by any.
	if err := l.applyShared(); err != nil {
		return err
	}
	for _, entry := range localShared {
		l.markShared(entry)
	}
	// Rule 3c: a directory holding ## alternates or templates is always real:
	// a whole-directory link would expose the variant names or .tmpl suffix.
	for target, n := range l.nodes {
		if n.isDir && n.split {
			l.real[target] = true
		}
	}
	// dot- renaming at depth: a whole-directory link would expose the dot-
	// name, so every ancestor is real. Junk does not force a real directory:
	// it is ignored state, harmless inside a whole-directory link.
	for target, n := range l.nodes {
		if filepath.Base(target) == filepath.Base(n.source) {
			continue
		}
		for d := filepath.Dir(target); pathWithin(d, l.home); d = filepath.Dir(d) {
			l.real[d] = true
			if d == l.home {
				break
			}
		}
	}
	// Config links force every ancestor of their target real, so a link is
	// never buried inside a whole-directory package link. All groups count,
	// selected or not.
	for _, cl := range l.config {
		for d := filepath.Dir(cl.target); pathWithin(d, l.home); d = filepath.Dir(d) {
			l.real[d] = true
			if d == l.home {
				break
			}
		}
	}
	// Rule 4: every ancestor of a real directory is real.
	targets := make([]string, 0, len(l.real))
	for target := range l.real {
		targets = append(targets, target)
	}
	for _, target := range targets {
		for d := filepath.Dir(target); pathWithin(d, l.home); d = filepath.Dir(d) {
			l.real[d] = true
			if d == l.home {
				break
			}
		}
	}
	return nil
}

func (l *layout) applyShared() error {
	seen := map[string]bool{}
	for ri, cfg := range l.cfgs {
		for _, entry := range cfg.Shared {
			if seen[entry] {
				continue
			}
			seen[entry] = true
			if l.markShared(entry) {
				continue
			}
			err := fmt.Errorf("%s: shared entry %q matches no package or planned directory", l.configLabel(ri), entry)
			if l.stop(err) {
				return err
			}
		}
	}
	return nil
}

func (l *layout) markShared(entry string) bool {
	if entry == "~" || strings.HasPrefix(entry, "~/") {
		target := filepath.Clean(expandConfigPath(entry, l.home))
		if target == l.home || l.nodes[target] != nil && l.nodes[target].isDir {
			l.real[target] = true
			return true
		}
		// A listed parent is already real, so naming it is never an error.
		_, listed := l.alwaysRealMode(target)
		return listed && l.nodes[target] == nil
	}
	found := false
	for target, n := range l.nodes {
		if !n.isDir {
			continue
		}
		for o := range n.pkgs {
			if !o.isConfig() && o.name == entry {
				l.real[target] = true
				found = true
			}
		}
	}
	return found
}

// place records every link the folded layout makes: whole directories at their
// highest non-real level and files whose parent is real.
func (l *layout) place() {
	l.links = map[string]linkEntry{}
	var walk func(parent string)
	walk = func(parent string) {
		for _, target := range l.children[parent] {
			n := l.nodes[target]
			if n.isDir {
				if l.real[target] {
					walk(target)
					continue
				}
				l.links[target] = linkEntry{target: target, source: n.source, isDir: true, pkg: solePkg(n)}
				continue
			}
			l.links[target] = linkEntry{target: target, source: n.source, isDir: false, pkg: solePkg(n)}
		}
	}
	walk(l.home)
	// Config links are placements of their own; the walk above may not reach
	// them when their ancestors are real but hold no package entries.
	for _, cl := range l.config {
		l.links[cl.target] = linkEntry{target: cl.target, source: cl.source, pkg: cl.owner, config: true}
	}
	// A contested target defaults to its first claimant; plannedFor swaps in
	// the selected one.
	for target, cands := range l.overlaps {
		l.links[target] = cands[0]
	}
}

// plannedFor returns the placements for a selection: the full layout with each
// contested target given to its selected claimant. Local overrides mask repo
// candidates even on named runs, which do not deploy local links. Otherwise
// two selected claimants are a duplicate target unless lenient.
func (l *layout) plannedFor(selected map[owner]bool, lenient bool) (map[string]linkEntry, error) {
	if len(l.overlaps) == 0 {
		return l.links, nil
	}
	planned := maps.Clone(l.links)
	targets := make([]string, 0, len(l.overlaps))
	for target, cands := range l.overlaps {
		if cands[0].pkg != localLinksOwner {
			targets = append(targets, target)
		}
	}
	sort.Strings(targets)
	for _, target := range targets {
		var chosen *linkEntry
		for i, c := range l.overlaps[target] {
			if !selected[c.pkg] {
				continue
			}
			if chosen == nil {
				chosen = &l.overlaps[target][i]
				continue
			}
			if !lenient {
				return nil, l.duplicateTarget(target, chosen.pkg, c.pkg)
			}
		}
		if chosen != nil {
			planned[target] = *chosen
		}
	}
	return planned, nil
}

// claimant returns the placement at target whose source is dest, checking
// every candidate of a contested target.
func (l *layout) claimant(planned map[string]linkEntry, target, dest string) (linkEntry, bool) {
	for _, c := range l.overlaps[target] {
		if sameDestination(c.source, dest) {
			return c, true
		}
	}
	link, ok := planned[target]
	return link, ok && sameDestination(link.source, dest)
}

func solePkg(n *node) owner {
	for o := range n.pkgs {
		return o
	}
	return owner{}
}

// requiredDirs returns the real directories that must exist for the selected
// links, excluding home itself.
func (l *layout) requiredDirs(planned map[string]linkEntry, selected map[owner]bool) map[string]bool {
	dirs := map[string]bool{}
	for target, link := range planned {
		if !selected[link.pkg] {
			continue
		}
		if link.config {
			// A missing source is reported, not deployed: it must not create
			// the target's parent directories.
			if _, err := l.fs.lstat(link.source); err != nil {
				continue
			}
		}
		for d := filepath.Dir(target); pathWithin(d, l.home) && d != l.home; d = filepath.Dir(d) {
			if l.real[d] {
				dirs[d] = true
			}
		}
	}
	return dirs
}

// findPackage returns the package with the given name in one repo.
func (l *layout) findPackage(ri int, name string) (Package, bool) {
	for _, p := range l.pkgs {
		if p.Repo == ri && p.Name == name {
			return p, true
		}
	}
	return Package{}, false
}

// selectGroup adds a group's packages and config links in one repo.
func (l *layout) selectGroup(ri int, group string, selected map[owner]bool) {
	for _, p := range l.pkgs {
		if p.Repo == ri && p.Group == group {
			selected[owner{repo: ri, name: p.Name}] = true
		}
	}
	selected[owner{repo: ri, name: groupLinksOwner(group)}] = true
}

// selectAutomaticGroups augments only repos using their default selection.
// The caller skips this step when the CLI provided positional names.
func (l *layout) selectAutomaticGroups(specs []RepoSpec, selected map[owner]bool) {
	for ri, spec := range specs {
		if len(spec.Packages) > 0 {
			continue
		}
		for name, group := range l.cfgs[ri].Optional {
			if group.When.Matches(l.goos, l.hostname) {
				l.selectGroup(ri, name, selected)
			}
		}
	}
}

// selectPackages resolves each repo's positional names and --with groups.
// Command-line names and groups are global: they apply to every repo and are
// an error only when no repo has them. A repo's own RepoSpec selections come
// from its profile and restrict only that repo; repos without them keep their
// defaults. Command-line names (packages or groups) replace the default and
// profile selection; groups from --with are added either way.
func (l *layout) selectPackages(specs []RepoSpec, cliWith, cliNames []string) (map[owner]bool, error) {
	selected := map[owner]bool{}
	if len(cliNames) == 0 {
		selected[localLinksOwner] = true
	}
	matchedNames := map[string]bool{}
	matchedGroups := map[string]bool{}
	var allNames, allGroups []string
	allNames = append(allNames, cliNames...)
	allGroups = append(allGroups, cliWith...)
	// Command-line names replace the profile's whole selection, groups included.
	if len(cliNames) == 0 {
		for _, spec := range specs {
			allNames = append(allNames, spec.Packages...)
			allGroups = append(allGroups, spec.With...)
		}
	}

	for ri := range l.repos {
		repoNames := cliNames
		if len(repoNames) == 0 && ri < len(specs) {
			repoNames = specs[ri].Packages
		}
		if len(repoNames) > 0 {
			for _, name := range repoNames {
				if l.groups[ri][name] {
					l.selectGroup(ri, name, selected)
					matchedNames[name] = true
				} else if _, ok := l.findPackage(ri, name); ok {
					selected[owner{repo: ri, name: name}] = true
					matchedNames[name] = true
				}
			}
		} else {
			for _, p := range l.pkgs {
				if p.Repo == ri && p.Group == "" {
					selected[owner{repo: ri, name: p.Name}] = true
				}
			}
			selected[owner{repo: ri, name: defaultLinksOwner}] = true
		}

		groups := cliWith
		if len(cliNames) == 0 && ri < len(specs) {
			groups = append(append([]string{}, specs[ri].With...), cliWith...)
		}
		for _, group := range groups {
			if group == manifest.AllGroups {
				for _, p := range l.pkgs {
					if p.Repo == ri && p.Group != "" {
						selected[owner{repo: ri, name: p.Name}] = true
					}
				}
				for name := range l.groups[ri] {
					selected[owner{repo: ri, name: groupLinksOwner(name)}] = true
				}
				matchedGroups[group] = true
				continue
			}
			if !l.groups[ri][group] {
				continue
			}
			l.selectGroup(ri, group, selected)
			matchedGroups[group] = true
		}
	}

	for _, name := range allNames {
		if !matchedNames[name] {
			return nil, fmt.Errorf("unknown package or optional group %q", name)
		}
	}
	for _, group := range allGroups {
		if !matchedGroups[group] {
			return nil, fmt.Errorf("unknown optional group %q", group)
		}
	}
	return selected, nil
}

// directoryScan checks ancestors first, so directory scans never cross a
// symlink beneath home. The requested home itself is the scan's trusted root.
type directoryScan struct {
	home    string
	checked map[string]bool
}

func (s directoryScan) real(dir string) (bool, error) {
	if real, seen := s.checked[dir]; seen {
		return real, nil
	}
	stat := os.Stat
	if parent := filepath.Dir(dir); dir != s.home && dir != parent {
		real, err := s.real(parent)
		if err != nil || !real {
			s.checked[dir] = false
			return false, err
		}
		stat = os.Lstat
	}
	info, err := stat(dir)
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	real := err == nil && info.IsDir()
	s.checked[dir] = real
	return real, nil
}

// listDir returns the direct entries of a real directory.
func listDir(dir string) ([]fs.DirEntry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return entries, nil
}
