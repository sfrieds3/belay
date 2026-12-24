package main

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/sfrieds3/belay/internal/manifest"
	"github.com/sfrieds3/belay/internal/plan"
)

// cmdInit handles `belay init [DIR]`.
func cmdInit(args []string, profile, localConfig string, check bool, stdout, stderr io.Writer) int {
	fail := func(err error) int {
		fmt.Fprintf(stderr, "belay: %v\n", err)
		return 2
	}
	home := configHome()
	if home == "" {
		return fail(errors.New("init needs $HOME to be set"))
	}
	dir, err := initRepo(args, home)
	if err != nil {
		return fail(err)
	}
	cfg, err := manifest.Load(filepath.Join(dir, manifest.RepoConfigRel))
	if err != nil {
		return fail(err)
	}
	path := localConfigPath(localConfig)
	local, err := manifest.LoadLocal(path)
	if err != nil {
		return fail(err)
	}

	profiles := maps.Clone(local.Profiles)
	if profiles == nil {
		profiles = map[string]manifest.Profile{}
	}
	maps.Copy(profiles, cfg.Profiles)
	names := slices.Sorted(maps.Keys(profiles))
	if _, ok := profiles[profile]; profile != "" && !ok {
		known := "none are defined"
		if len(names) > 0 {
			known = "known: " + strings.Join(names, ", ")
		}
		return fail(fmt.Errorf("unknown profile %q (%s)", profile, known))
	}

	edit := planInit(local, dir, profile, home)
	flags := ""
	if localConfig != "" {
		flags = " --local-config " + localConfig
	}
	done := func(code int) int {
		if len(names) > 0 {
			fmt.Fprintf(stdout, "profiles: %s\n", strings.Join(names, ", "))
			if profile == "" && local.Profile == "" {
				fmt.Fprintf(stdout, "pick one with: belay init -p NAME %s%s\n", dir, flags)
			}
		}
		fmt.Fprintf(stdout, "next: belay -n%s\n", flags)
		return code
	}

	if len(edit.manual) == 0 && len(edit.add) == 0 {
		fmt.Fprintf(stdout, "belay: %s already runs %s\n", path, plan.Abbrev(dir, home))
		return done(0)
	}
	if len(edit.manual) == 0 {
		write, err := prepareConfig(path, edit.add, dir, home)
		switch {
		case errors.Is(err, errByHand):
			edit.manual = edit.add
		case err != nil:
			return fail(err)
		case check:
			fmt.Fprintf(stdout, "belay: would add to %s:\n%s", path, indent(edit.add))
			return done(1)
		default:
			if err := write(); err != nil {
				return fail(err)
			}
			fmt.Fprintf(stdout, "belay: added to %s:\n%s", path, indent(edit.add))
			return done(0)
		}
	}
	fmt.Fprintf(stdout, "belay: %s not changed; make this edit by hand (replace lines that set the same key; top-level keys go above the first [table]):\n%s", path, indent(edit.manual))
	return 2
}

// initRepo resolves the repo to record: the argument, else the git root
// holding the current directory.
func initRepo(args []string, home string) (string, error) {
	var path string
	if len(args) == 1 {
		path = args[0]
	} else {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		path = walkUp(cwd, func(d string) bool { return exists(filepath.Join(d, ".git")) })
		if path == "" {
			return "", errors.New("not in a git repository; name the repo with belay init DIR")
		}
	}
	dir, err := repoRoot(path, home)
	if err != nil {
		return "", err
	}
	if containsHome(dir, home) {
		return "", fmt.Errorf("%s is home or a parent of it, not a dotfiles repo", dir)
	}
	if len(args) == 0 && !exists(filepath.Join(dir, manifest.RepoConfigRel)) {
		pkgs, err := plan.Discover(dir, manifest.Default())
		if err != nil {
			return "", err
		}
		if len(pkgs) == 0 {
			return "", fmt.Errorf("%s has no %s and no packages; if it is a new dotfiles repo, run belay init %s", dir, manifest.RepoConfigRel, dir)
		}
	}
	return dir, nil
}

// initEdit is what the local config needs: top-level lines that can be added
// to it, or lines the user has to merge into it.
type initEdit struct {
	add, manual []string
}

// planInit compares the local config with what running dir under profile needs.
func planInit(local *manifest.Config, dir, profile, home string) initEdit {
	var add []string
	byHand := false
	active := local.Profile
	if profile != "" && profile != active {
		byHand = active != ""
		active = profile
		add = append(add, tomlLine("profile", profile))
	}

	// The repos a bare belay runs, in the order repoRoots prefers them.
	table := ""
	repos := local.Profiles[active].Repos
	switch {
	case len(repos) > 0:
		table = fmt.Sprintf("[profiles.%s]", tomlKey(active))
	case len(local.Repos) > 0:
		repos = local.Repos
	case local.Repo != "":
		repos = []string{local.Repo}
	}
	if !containsRepo(repos, dir, home) {
		entry := dir
		if rel, err := filepath.Rel(home, dir); err == nil && filepath.IsLocal(rel) {
			entry = "~/" + filepath.ToSlash(rel)
		}
		lines := []string{tomlLine("repos", append(slices.Clone(repos), entry))}
		if table != "" {
			lines = append([]string{table}, lines...)
		}
		byHand = byHand || len(repos) > 0
		add = append(add, lines...)
	}
	if byHand {
		return initEdit{manual: add}
	}
	return initEdit{add: add}
}

func containsRepo(repos []string, dir, home string) bool {
	info, err := os.Stat(dir)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(repos, func(r string) bool {
		other, err := os.Stat(manifest.NormalizeRepo(r, home))
		return err == nil && os.SameFile(info, other)
	})
}

// errByHand reports a local config that lines cannot safely be added to.
var errByHand = errors.New("edit the local config by hand")

// prepareConfig returns a function that adds the top-level lines to the local
// config at path, or errByHand. The lines go first, where they cannot fall
// inside a table, and every existing byte is kept.
func prepareConfig(path string, lines []string, dir, home string) (func() error, error) {
	added := strings.Join(lines, "\n") + "\n"
	old, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return func() error {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
			if err != nil {
				return err
			}
			_, err = f.WriteString(added)
			return errors.Join(err, f.Close())
		}, nil
	}
	if err != nil {
		return nil, err
	}
	// Write through a symlink, keeping the link itself.
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	// A rendered template is overwritten by the next run.
	if strings.Contains(filepath.ToSlash(real), "/.belay/generated/") {
		return nil, errByHand
	}
	if strings.Contains(string(old), "\r\n") {
		added = strings.ReplaceAll(added, "\n", "\r\n")
	}
	text := added + string(old)
	cfg, err := manifest.ParseLocal(text)
	if err != nil || len(planInit(cfg, dir, "", home).add) > 0 {
		return nil, errByHand
	}
	info, err := os.Stat(real)
	if err != nil {
		return nil, err
	}
	return func() error {
		tmp, err := os.CreateTemp(filepath.Dir(real), ".config.toml-*")
		if err != nil {
			return err
		}
		defer os.Remove(tmp.Name()) // Gone once renamed.
		_, err = tmp.WriteString(text)
		if err := errors.Join(err, tmp.Chmod(info.Mode().Perm()), tmp.Close()); err != nil {
			return err
		}
		return os.Rename(tmp.Name(), real)
	}, nil
}

// tomlLine encodes one key = value line.
func tomlLine(key string, value any) string {
	var b strings.Builder
	// Encoding a string or a string list cannot fail.
	_ = toml.NewEncoder(&b).Encode(map[string]any{key: value})
	return strings.TrimSuffix(b.String(), "\n")
}

// tomlKey quotes a table name part when it is not a bare key.
func tomlKey(name string) string { return toml.Key{name}.String() }

func indent(lines []string) string {
	return "  " + strings.Join(lines, "\n  ") + "\n"
}
