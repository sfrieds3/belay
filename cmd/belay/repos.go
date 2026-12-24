package main

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sfrieds3/belay/internal/manifest"
	"github.com/sfrieds3/belay/internal/plan"
)

// repoRun is one resolved repo with its merged config and selection.
type repoRun struct {
	Root     string
	Config   *manifest.Config
	With     []string
	Packages []string
}

// Config paths (~ in repos/projects) always mean the user's home, never the
// deployment --home.
func configHome() string {
	home := os.Getenv("HOME")
	if home != "" {
		if abs, err := filepath.Abs(home); err == nil {
			return abs
		}
	}
	return home
}

func repoSpecs(runs []repoRun) []plan.RepoSpec {
	specs := make([]plan.RepoSpec, len(runs))
	for i, r := range runs {
		specs[i] = plan.RepoSpec{Root: r.Root, Config: r.Config, With: r.With, Packages: r.Packages}
	}
	return specs
}

// targetHome is the home the run deploys into: the --home flag, else $HOME. It
// is empty when neither is set.
func targetHome(flagValue string) string {
	if flagValue == "" {
		flagValue = os.Getenv("HOME")
	}
	if flagValue == "" {
		return ""
	}
	if abs, err := filepath.Abs(flagValue); err == nil {
		return abs
	}
	return flagValue
}

// repoRoots resolves the repos to run: explicit -C flags, else the active
// profile's repos, else the local config's repos, else one repo found by
// resolve. No repo may be target, the home being deployed into, or hold it.
func repoRoots(dirs []string, local *manifest.Config, profile, home, target string, report func(error)) ([]string, error) {
	var raw []string
	switch {
	case len(dirs) > 0:
		raw = dirs
	case profile != "" && local != nil && len(local.Profiles[profile].Repos) > 0:
		raw = local.Profiles[profile].Repos
	case local != nil && len(local.Repos) > 0:
		raw = local.Repos
	default:
		repo, err := resolve(local)
		if err != nil {
			return nil, err
		}
		raw = []string{repo}
	}
	seen := map[string]bool{}
	roots := make([]string, 0, len(raw))
	for _, r := range raw {
		abs, err := repoRoot(r, home)
		if err == nil && target != "" && containsHome(abs, target) {
			err = fmt.Errorf("%s is home or a parent of it, not a dotfiles repo; name the repo with -C DIR", abs)
		}
		if err != nil {
			if report == nil {
				return nil, err
			}
			report(err)
			continue
		}
		identity := repoIdentity(abs)
		if seen[identity] {
			continue
		}
		seen[identity] = true
		roots = append(roots, abs)
	}
	return roots, nil
}

// foldingRepos returns the machine's repos that a -C run leaves out, so they
// still shape the layout. One that cannot be loaded is skipped: the run does
// not deploy it.
func foldingRepos(dirs, roots []string, local *manifest.Config, profile, home, target string) []plan.RepoSpec {
	if len(dirs) == 0 || local == nil || len(local.Repos) == 0 && len(local.Profiles[profile].Repos) == 0 {
		return nil
	}
	ignore := func(error) {}
	all, err := repoRoots(nil, local, profile, home, target, ignore)
	if err != nil {
		return nil
	}
	running := map[string]bool{}
	for _, root := range roots {
		running[repoIdentity(root)] = true
	}
	var others []string
	for _, root := range all {
		if !running[repoIdentity(root)] {
			others = append(others, root)
		}
	}
	runs, err := repoRuns(others, local, profile, repoRunOptions{home: home, warn: func(*manifest.Config) {}, report: ignore})
	if err != nil {
		return nil
	}
	return repoSpecs(runs)
}

// Keep the user's path for config and diagnostics, but deduplicate aliases.
func repoIdentity(root string) string {
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		return resolved
	}
	return root
}

// containsHome reports whether root is home or a parent of it. It compares
// files rather than names, so neither a symlink nor a differently cased
// spelling hides it.
func containsHome(root, home string) bool {
	rootInfo, err := os.Stat(root)
	if err != nil {
		return false
	}
	// Home need not exist yet: resolve the part of it that does.
	real := home
	for dir, rest := home, ""; ; dir, rest = filepath.Dir(dir), filepath.Join(filepath.Base(dir), rest) {
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			real = filepath.Join(resolved, rest)
			break
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	for _, path := range []string{home, real} {
		for dir := path; ; dir = filepath.Dir(dir) {
			if info, err := os.Stat(dir); err == nil && os.SameFile(rootInfo, info) {
				return true
			}
			if filepath.Dir(dir) == dir {
				break
			}
		}
	}
	return false
}

func repoRoot(path, home string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("empty repo path")
	}
	abs, err := filepath.Abs(manifest.ExpandHome(path, home))
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s: not a directory", abs)
	}
	return abs, nil
}

type repoRunOptions struct {
	home          string
	explicitRepos bool
	warn          func(*manifest.Config)
	report        func(error)
}

// repoRuns loads each repo's config, merges the local config (globally and
// per-repo), and applies the active profile's selection.
func repoRuns(roots []string, local *manifest.Config, profile string, opts repoRunOptions) ([]repoRun, error) {
	repoLocal := local
	if local != nil {
		cfg := *local
		cfg.Links = nil // Machine-wide links go to the layout, not each repo.
		if opts.explicitRepos {
			cfg.Shared = nil // Keep unscoped shared separate so only unmatched local entries can be ignored.
		}
		repoLocal = &cfg
	}
	runs := make([]repoRun, 0, len(roots))
	for _, root := range roots {
		cfg, err := manifest.Load(filepath.Join(root, manifest.RepoConfigRel))
		if err != nil {
			if opts.report == nil {
				return nil, err
			}
			opts.report(err)
			cfg = manifest.Default()
		}
		opts.warn(cfg)
		cfg.Merge(repoLocal)
		if local != nil {
			cfg.Merge(local.ProjectFor(root, opts.home))
		}
		prof := repoProfile(cfg, local, profile)
		runs = append(runs, repoRun{Root: root, Config: cfg, With: prof.With, Packages: prof.Packages})
	}
	return runs, nil
}

func repoProfile(cfg, local *manifest.Config, name string) manifest.Profile {
	if name == "" {
		return manifest.Profile{}
	}
	prof := cfg.Profiles[name]
	if local != nil {
		if lp, ok := local.Profiles[name]; ok {
			prof.With = append(append([]string{}, lp.With...), prof.With...)
			prof.Packages = append(append([]string{}, lp.Packages...), prof.Packages...)
		}
	}
	return prof
}

type profileChoice struct {
	name, localPath string // empty localPath means the choice was not from local config
}

func chooseProfile(flagValue, localPath string, local *manifest.Config) profileChoice {
	if flagValue == "" && local != nil {
		return profileChoice{name: local.Profile, localPath: localPath}
	}
	return profileChoice{name: flagValue}
}

func (p profileChoice) validate(local *manifest.Config, runs []repoRun, explicitRepos bool) error {
	if p.name == "" || p.localPath != "" && explicitRepos {
		return nil // A machine's default profile need not exist in a different repo set.
	}
	profiles := map[string]manifest.Profile{}
	if local != nil {
		maps.Copy(profiles, local.Profiles)
	}
	for _, r := range runs {
		maps.Copy(profiles, r.Config.Profiles)
	}
	if _, ok := profiles[p.name]; ok {
		return nil
	}
	choices := make([]string, 0, len(profiles))
	for name := range profiles {
		choices = append(choices, fmt.Sprintf("%q", name))
	}
	sort.Strings(choices)
	available := strings.Join(choices, ", ")
	if len(choices) == 0 {
		available = "none; define [profiles.NAME] in .belay/config.toml"
	}
	source := "-p/--profile"
	if p.localPath != "" {
		source = fmt.Sprintf("profile in %q", p.localPath)
	}
	return fmt.Errorf("unknown profile %q (from %s); available profiles: %s", p.name, source, available)
}

// configWarnings gives each invocation one warning per deprecated spelling.
// Warnings are independent of errors (in particular, doctor findings).
func configWarnings(stderr io.Writer) func(*manifest.Config) {
	seen := map[string]bool{}
	return func(c *manifest.Config) {
		if stderr == nil {
			return
		}
		for _, note := range c.Deprecations() {
			if !seen[note] {
				fmt.Fprintln(stderr, "belay: warning: "+note)
				seen[note] = true
			}
		}
	}
}

func explicitRepoShared(dirs []string, c *manifest.Config) []string {
	if len(dirs) > 0 && c != nil {
		return c.Shared
	}
	return nil
}

// explicitRepoInclude returns the machine's include entries on a -C run, whose
// repos need not hold the packages they name.
func explicitRepoInclude(dirs []string, c *manifest.Config) map[string][]string {
	if len(dirs) > 0 && c != nil {
		return c.Include
	}
	return nil
}

func localLinks(c *manifest.Config) map[string]string {
	if c == nil {
		return nil
	}
	return c.Links
}

// errGroupLinks rejects local group links that could belong to any of several
// repos.
var errGroupLinks = errors.New("local [optional.NAME.links] is ambiguous with multiple repos; use top-level [links] in the local config for machine-only links, or [optional.NAME.links] in .belay/config.toml for links that come with the group")

// hasGroupLinks reports whether the unscoped config carries optional links.
func hasGroupLinks(c *manifest.Config) bool {
	if c == nil {
		return false
	}
	for _, g := range c.Optional {
		if len(g.Links) > 0 {
			return true
		}
	}
	return false
}

// names returns the sorted, de-duplicated package and group names across repos.
func names(runs []repoRun) ([]string, error) {
	seen := map[string]bool{}
	for _, r := range runs {
		list, err := plan.Names(r.Root, r.Config)
		if err != nil {
			return nil, err
		}
		for _, name := range list {
			seen[name] = true
		}
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}
