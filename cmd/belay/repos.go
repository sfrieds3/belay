package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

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

// repoRuns loads each repo's config, merges the local config (globally and
// per-repo), and applies the active profile's selection.
func repoRuns(roots []string, local *manifest.Config, profile, home string, report func(error)) ([]repoRun, error) {
	repoLocal := local
	if local != nil {
		cfg := *local
		cfg.Links = nil // Machine-wide links go to the layout, not each repo.
		repoLocal = &cfg
	}
	runs := make([]repoRun, 0, len(roots))
	for _, root := range roots {
		cfg, err := manifest.Load(filepath.Join(root, manifest.RepoConfigRel))
		if err != nil {
			if report == nil {
				return nil, err
			}
			report(err)
			cfg = manifest.Default()
		}
		cfg.Merge(repoLocal)
		if local != nil {
			cfg.Merge(local.ProjectFor(root, home))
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

// profileDefined reports whether the active profile exists in the local config
// or any repo config.
func profileDefined(name string, local *manifest.Config, runs []repoRun) bool {
	if local != nil {
		if _, ok := local.Profiles[name]; ok {
			return true
		}
	}
	for _, r := range runs {
		if _, ok := r.Config.Profiles[name]; ok {
			return true
		}
	}
	return false
}

func localLinks(c *manifest.Config) map[string]string {
	if c == nil {
		return nil
	}
	return c.Links
}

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
