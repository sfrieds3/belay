package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sfrieds3/belay/internal/apply"
	"github.com/sfrieds3/belay/internal/manifest"
	"github.com/sfrieds3/belay/internal/plan"
)

// addOptions holds the flags belay add accepts.
type addOptions struct {
	dirs                       []string
	home, localConfig, profile string
	noLocal, check, quiet      bool
}

// cmdAdd handles `belay add PATH PACKAGE`.
func cmdAdd(path, pkg string, opts addOptions, stdout, stderr io.Writer, out, errs painter) int {
	dirs, home, profile, localConfig := opts.dirs, opts.home, opts.profile, opts.localConfig
	noLocal, check, quiet := opts.noLocal, opts.check, opts.quiet
	fail := func(msg string) int {
		fmt.Fprintln(stderr, errs.red("belay: "+msg))
		return 2
	}
	if err := checkPackageName(pkg); err != nil {
		return fail(err.Error())
	}

	var local *manifest.Config
	var err error
	localPath := localConfigPath(localConfig)
	warn := configWarnings(stderr)
	if !noLocal {
		if local, err = manifest.LoadLocal(localPath); err != nil {
			return fail(err.Error())
		}
	}
	warn(local)
	active := chooseProfile(profile, localPath, local)
	cfgHome := configHome()
	roots, err := repoRoots(dirs, local, active.name, cfgHome, targetHome(home), nil)
	if err != nil {
		return fail(err.Error())
	}
	if len(roots) > 1 && hasGroupLinks(local) {
		return fail(errGroupLinks.Error())
	}
	runs, err := repoRuns(roots, local, active.name, repoRunOptions{home: cfgHome, explicitRepos: len(dirs) > 0, warn: warn})
	if err != nil {
		return fail(err.Error())
	}
	// Add uses the profile to resolve repos, not to select packages.
	if profile != "" {
		if err := active.validate(local, runs, len(dirs) > 0); err != nil {
			return fail(err.Error())
		}
	}
	if home == "" {
		home = os.Getenv("HOME")
	}
	if home == "" {
		return fail("--home is required when $HOME is unset")
	}
	if home, err = filepath.Abs(home); err != nil {
		return fail(err.Error())
	}
	target, err := addTarget(path, home)
	if err != nil {
		return fail(err.Error())
	}
	if err := checkAddable(target, home, roots); err != nil {
		return fail(err.Error())
	}
	pkgDir, cfg, err := packageDir(runs, pkg)
	if err != nil {
		return fail(err.Error())
	}
	rel, err := filepath.Rel(home, target)
	if err != nil {
		return fail(err.Error())
	}
	first, _, _ := strings.Cut(rel, string(filepath.Separator))
	if !strings.HasPrefix(first, ".") && !slices.Contains(cfg.Include[pkg], first) {
		return fail(fmt.Sprintf("%s: only dot entries in home, or names %s lists under [include], deploy from it (or use a [links] entry)", plan.Abbrev(target, home), pkg))
	}
	source := filepath.Join(pkgDir, dotRel(rel))
	if _, err := os.Lstat(source); err == nil {
		return fail(fmt.Sprintf("%s already exists in the repo; use belay --adopt to merge into it", source))
	} else if !os.IsNotExist(err) {
		return fail(err.Error())
	}

	specs := make([]plan.RepoSpec, len(runs))
	for i, r := range runs {
		specs[i] = plan.RepoSpec{Root: r.Root, Config: r.Config}
	}
	vars, err := loadVars(roots, localConfig, noLocal)
	if err != nil {
		return fail(err.Error())
	}
	p, err := plan.Build(plan.Options{
		Repos:        specs,
		Folding:      foldingRepos(dirs, roots, local, active.name, cfgHome, home),
		Home:         home,
		LocalLinks:   localLinks(local),
		LocalShared:  explicitRepoShared(dirs, local),
		LocalInclude: explicitRepoInclude(dirs, local),
		Packages:     []string{pkg},
		NoPrune:      true,
		Pending:      &plan.Pending{Target: target, Source: source},
		Vars:         vars,
	})
	if err != nil {
		return fail(err.Error())
	}
	for _, a := range p.Actions {
		fmt.Fprintln(stdout, formatAction(a, home, out))
	}
	if p.HasConflicts() {
		for _, a := range p.Actions {
			if a.IsConflict() && strings.HasPrefix(target, a.Target+string(filepath.Separator)) {
				return fail(fmt.Sprintf("not adding %s: %s would become one link to the package; keep it real with shared = [\"%s\"] in the repo config", plan.Abbrev(target, home), plan.Abbrev(a.Target, home), plan.Abbrev(a.Target, home)))
			}
		}
		return fail(fmt.Sprintf("not adding %s: the plan for %s has conflicts; nothing was moved", plan.Abbrev(target, home), pkg))
	}
	if !adopts(p, target) {
		return fail(fmt.Sprintf("not adding %s: the plan does not link it", plan.Abbrev(target, home)))
	}
	if check {
		if !quiet {
			fmt.Fprintf(stdout, "%s\n", out.yellow(fmt.Sprintf("belay: would move %s to %s", plan.Abbrev(target, home), source)))
		}
		return 1
	}
	res := apply.Run(p, roots)
	res.Errors = append(res.Errors, runHooks(stdout, stderr, runs, p, home)...)
	for _, err := range res.Errors {
		fmt.Fprintln(stderr, errs.red("belay: "+err.Error()))
	}
	if !quiet {
		fmt.Fprintf(stdout, "belay: %s applied, %s conflicts, %s errors\n",
			out.count(res.Applied, sgrGreen), out.count(res.Conflicts, sgrRed), out.count(len(res.Errors), sgrRed))
	}
	if len(res.Errors) > 0 || res.Conflicts > 0 {
		return 2
	}
	return 0
}

// checkPackageName rejects names that cannot be a top-level package directory.
func checkPackageName(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, ".") {
		return fmt.Errorf("invalid package name %q", name)
	}
	if strings.HasPrefix(name, "dot-") {
		return fmt.Errorf("invalid package name %q: dot- names are deployed entries, not packages", name)
	}
	return nil
}

// addTarget resolves PATH (~/..., absolute, or relative to the current
// directory) to an absolute path below home.
func addTarget(path, home string) (string, error) {
	path = manifest.ExpandHome(path, home)
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	if abs == home || !strings.HasPrefix(abs, home+string(filepath.Separator)) {
		return "", fmt.Errorf("%s is not inside home %s", abs, home)
	}
	return abs, nil
}

// checkAddable requires target to be a real file or directory reached without
// symlinks below home, that holds no belay links into the repos and no
// relative links out of itself (they would dangle after the move).
func checkAddable(target, home string, roots []string) error {
	short := plan.Abbrev(target, home)
	for d := filepath.Dir(target); d != home; d = filepath.Dir(d) {
		info, err := os.Lstat(d)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s: %s is a symlink; add a real path", short, plan.Abbrev(d, home))
		}
	}
	info, err := os.Lstat(target)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is a symlink, not a real file or directory", short)
	}
	if !info.IsDir() {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s: unsupported file type", short)
		}
		return nil
	}
	return filepath.WalkDir(target, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path != target && strings.HasPrefix(d.Name(), "dot-") {
			return fmt.Errorf("%s holds %s, which would deploy as %s", short, plan.Abbrev(path, home), "."+strings.TrimPrefix(d.Name(), "dot-"))
		}
		if d.Type()&os.ModeSymlink == 0 {
			return nil
		}
		dest, err := os.Readlink(path)
		if err != nil {
			return err
		}
		relative := !filepath.IsAbs(dest)
		if relative {
			dest = filepath.Join(filepath.Dir(path), dest)
		}
		dest = filepath.Clean(dest)
		if relative && dest != target && !strings.HasPrefix(dest, target+string(filepath.Separator)) {
			return fmt.Errorf("%s holds a relative symlink out of it (%s) that would break once moved", short, plan.Abbrev(path, home))
		}
		for _, root := range roots {
			if dest == root || strings.HasPrefix(dest, root+string(filepath.Separator)) {
				return fmt.Errorf("%s holds a belay link (%s); run belay first", short, plan.Abbrev(path, home))
			}
		}
		return nil
	})
}

// packageDir finds the directory of pkg: the existing package in whichever
// repo has it, else a new top-level directory in the only repo of the run. It
// also returns that repo's config.
func packageDir(runs []repoRun, pkg string) (string, *manifest.Config, error) {
	var found []string
	var cfg *manifest.Config
	for _, r := range runs {
		if _, ok := r.Config.Optional[pkg]; ok {
			return "", nil, fmt.Errorf("%q is an optional group, not a package", pkg)
		}
		pkgs, err := plan.Discover(r.Root, r.Config)
		if err != nil {
			return "", nil, err
		}
		for _, p := range pkgs {
			if p.Name == pkg {
				found, cfg = append(found, p.Dir), r.Config
			}
		}
	}
	switch {
	case len(found) == 1:
		return found[0], cfg, nil
	case len(found) > 1:
		return "", nil, fmt.Errorf("package %q is in more than one repo; pick one with -C", pkg)
	case len(runs) == 1:
		return filepath.Join(runs[0].Root, pkg), runs[0].Config, nil
	default:
		return "", nil, fmt.Errorf("package %q does not exist and the run has %d repos; pick one with -C", pkg, len(runs))
	}
}

// dotRel maps a home-relative path to its package-relative source: every
// leading-dot component becomes dot-.
func dotRel(rel string) string {
	parts := strings.Split(rel, string(filepath.Separator))
	for i, part := range parts {
		if strings.HasPrefix(part, ".") {
			parts[i] = "dot-" + part[1:]
		}
	}
	return filepath.Join(parts...)
}

// adopts reports whether the plan moves target, or entries below it, into the
// repo.
func adopts(p *plan.Plan, target string) bool {
	for _, a := range p.Actions {
		if a.Type == plan.Adopt && (a.Target == target || strings.HasPrefix(a.Target, target+string(filepath.Separator))) {
			return true
		}
	}
	return false
}
