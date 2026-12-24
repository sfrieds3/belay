package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// setupTwo makes two repos, each with one package landing in ~/.config/common,
// plus a home.
func setupTwo(t *testing.T) (repoA, repoB, home string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	repoA, repoB, home = filepath.Join(root, "a"), filepath.Join(root, "b"), filepath.Join(root, "home")
	write(t, filepath.Join(repoA, "pa", "dot-config", "common", "a.conf"), "a")
	write(t, filepath.Join(repoB, "pb", "dot-config", "common", "b.conf"), "b")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	return repoA, repoB, home
}

func TestLocalRepos(t *testing.T) {
	repoA, repoB, home := setupTwo(t)
	localConfig(t, fmt.Sprintf("repos = [%q, %q]\n", repoA, repoB))

	code, out, stderr := exec(t, "--home", home, "-n")
	if code != 1 {
		t.Fatalf("multi-repo --check = %d, want 1 (out=%q stderr=%q)", code, out, stderr)
	}
	for _, want := range []string{"+ ~/.config/common", "+ ~/.config/common/a.conf", "+ ~/.config/common/b.conf"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q: %q", want, out)
		}
	}

	// -C is repeatable and overrides the local repos.
	code, out, _ = exec(t, "-C", repoA, "-C", repoB, "--home", home, "-n")
	if code != 1 || !strings.Contains(out, "b.conf") {
		t.Fatalf("-C twice = %d %q", code, out)
	}
}

func TestPerRepoScoping(t *testing.T) {
	repoA, repoB, home := setupTwo(t)
	write(t, filepath.Join(repoA, "pa", "only.conf"), "only")
	localConfig(t, fmt.Sprintf(`repos = [%q, %q]

[projects.%q.links]
"~/.only" = "pa/only.conf"
`, repoA, repoB, repoA))

	code, out, _ := exec(t, "--home", home, "-n")
	if code != 1 || !strings.Contains(out, "+ ~/.only") {
		t.Fatalf("scoped link = %d %q", code, out)
	}
	if strings.Count(out, "~/.only") != 1 {
		t.Fatalf("scoped link applied more than once: %q", out)
	}
}

func TestMachineWideLocalLinks(t *testing.T) {
	repoA, repoB, home := setupTwo(t)
	source := filepath.Join(t.TempDir(), "external.conf")
	write(t, source, "external")
	localConfig(t, fmt.Sprintf(`repos = [%q, %q]

[links]
"~/.config/local.conf" = %q

[profiles.solo]
repos = [%q]
packages = ["pb"]

[projects.%q.links]
"~/.scoped.conf" = "pa/dot-config/common/a.conf"
`, repoA, repoB, source, repoB, repoA))

	base := []string{"--home", home}
	for _, tc := range []struct {
		name   string
		args   []string
		want   int
		scoped bool
	}{
		{"configured repos", nil, 1, true},
		{"reversed repos", []string{"-C", repoB, "-C", repoA}, 1, true},
		{"one repo", []string{"-C", repoB}, 1, false},
		{"profile selects repo and package", []string{"--profile", "solo"}, 1, false},
		{"no local config", []string{"-C", repoA, "-C", repoB, "--no-local"}, 0, false},
		{"selected package", []string{"pa"}, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, stderr := exec(t, append([]string{"-n", "--home", home}, tc.args...)...)
			warnings := 4
			if tc.name == "no local config" {
				warnings = 0
			}
			if code != 1 || !onlyDeprecations(stderr, warnings) || strings.Count(out, "+ ~/.config/local.conf") != tc.want ||
				strings.Contains(out, "+ ~/.scoped.conf") != tc.scoped {
				t.Fatalf("dry run = %d, out=%q stderr=%q", code, out, stderr)
			}
		})
	}
	target := filepath.Join(home, ".config/local.conf")
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatalf("dry runs wrote the target: %v", err)
	}
	if code, out, stderr := exec(t, base...); code != 0 {
		t.Fatalf("deploy = %d, out=%q stderr=%q", code, out, stderr)
	}
	if got, err := os.Readlink(target); err != nil || got != source {
		t.Fatalf("link destination = %q, %v; want %q", got, err, source)
	}
	code, out, stderr := exec(t, append([]string{"status"}, base...)...)
	if code != 0 || !onlyDeprecations(stderr, 4) || !strings.Contains(out, "managed local [links]: ~/.config/local.conf") || strings.Contains(out, "foreign:") {
		t.Fatalf("status = %d, out=%q stderr=%q", code, out, stderr)
	}
	if code, out, stderr := exec(t, append([]string{"doctor"}, base...)...); code != 0 {
		t.Fatalf("doctor = %d, out=%q stderr=%q", code, out, stderr)
	}
}

func TestMachineWideLocalLinkCollisions(t *testing.T) {
	repoA, repoB, home := setupTwo(t)
	write(t, filepath.Join(home, "source.conf"), "local")
	localConfig(t, fmt.Sprintf(`repos = [%q, %q]

[links]
"~/.config/common" = "~/source.conf"
`, repoA, repoB))
	code, _, stderr := exec(t, "--home", home, "-n", "pb")
	if code != 2 || !strings.Contains(stderr, "duplicate target ~/.config/common") || !strings.Contains(stderr, "local [links]") ||
		(!strings.Contains(stderr, "in "+repoA) && !strings.Contains(stderr, "in "+repoB)) {
		t.Fatalf("package collision = %d %q", code, stderr)
	}

	localConfig(t, fmt.Sprintf(`repos = [%q, %q]

[links]
"~/.tool" = "~/source.conf"

[projects.%q.links]
%q = "pa/dot-config/common/a.conf"
`, repoA, repoB, repoA, filepath.Join(home, ".tool")))
	code, out, stderr := exec(t, "--home", home, "-n")
	if code != 1 || !strings.Contains(out, "+ ~/.tool -> ~/source.conf") || !onlyDeprecations(stderr, 1) {
		t.Fatalf("project override = %d, out=%q stderr=%q", code, out, stderr)
	}
}

func TestMachineWideLocalLinksPreserveConflictingTargets(t *testing.T) {
	repoA, repoB, home := setupTwo(t)
	source := filepath.Join(t.TempDir(), "external.conf")
	write(t, source, "external")
	localConfig(t, fmt.Sprintf(`repos = [%q, %q]

[links]
"~/.real" = %q
"~/.foreign" = %q
`, repoA, repoB, source, source))
	real, foreign := filepath.Join(home, ".real"), filepath.Join(home, ".foreign")
	write(t, real, "keep")
	other := filepath.Join(t.TempDir(), "other.conf")
	write(t, other, "other")
	if err := os.Symlink(other, foreign); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := exec(t, "--home", home, "--adopt")
	if code != 2 || !strings.Contains(out, "! ~/.real") || !strings.Contains(out, "! ~/.foreign") {
		t.Fatalf("conflicting targets = %d, out=%q stderr=%q", code, out, stderr)
	}
	if readFile(t, real) != "keep" || isLink(real) || readFile(t, source) != "external" {
		t.Fatal("adopt changed real target or machine-wide source")
	}
	if got, err := os.Readlink(foreign); err != nil || got != other {
		t.Fatalf("foreign link was changed: %q, %v", got, err)
	}
}

func TestLocalLinkScopeErrors(t *testing.T) {
	repoA, repoB, home := setupTwo(t)
	for _, tc := range []struct {
		name, links string
		args        []string
		want        string
	}{
		{"repo-relative machine link", "[links]", []string{"-C", repoA}, "must be absolute or ~/..."},
		{"unscoped group link with multiple repos", "[optional.demo.links]", nil, "use top-level [links] in the local config"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			localConfig(t, fmt.Sprintf("repos = [%q, %q]\n%s\n'~/.tool' = 'pa/tool'\n", repoA, repoB, tc.links))
			code, _, stderr := exec(t, append([]string{"--home", home, "-n"}, tc.args...)...)
			if code != 2 || !strings.Contains(stderr, tc.want) {
				t.Fatalf("scope error = %d %q", code, stderr)
			}
			if strings.Contains(stderr, "[projects]") {
				t.Fatalf("error recommends deprecated configuration: %q", stderr)
			}
		})
	}
}

func TestProfileSelection(t *testing.T) {
	repoA, repoB, home := setupTwo(t)
	write(t, filepath.Join(repoA, "personal", "mine", "dot-config", "mine", "x"), "mine")
	write(t, filepath.Join(repoA, ".belay", "config.toml"), `[optional.personal]

[profiles.work]
with = ["personal"]

[profiles.other]
`)
	localConfig(t, fmt.Sprintf("repos = [%q, %q]\n", repoA, repoB))

	code, out, _ := exec(t, "--home", home, "-n")
	if code != 1 || strings.Contains(out, "~/.config/mine") {
		t.Fatalf("without a profile = %d %q", code, out)
	}

	// The active profile comes from the local config...
	localConfig(t, fmt.Sprintf("repos = [%q, %q]\nprofile = \"work\"\n", repoA, repoB))
	code, out, _ = exec(t, "--home", home, "-n")
	if code != 1 || !strings.Contains(out, "+ ~/.config/mine") || !strings.Contains(out, "+ ~/.config/common/a.conf") || !strings.Contains(out, "+ ~/.config/common/b.conf") {
		t.Fatalf("with the work profile = %d %q", code, out)
	}

	// ...and --profile overrides it.
	code, out, _ = exec(t, "--home", home, "--profile", "other", "-n")
	if code != 1 || strings.Contains(out, "~/.config/mine") {
		t.Fatalf("--profile other = %d %q", code, out)
	}
}

func TestProfileRepos(t *testing.T) {
	repoA, repoB, home := setupTwo(t)
	localConfig(t, fmt.Sprintf("repos = [%q, %q]\n", repoA, repoB))

	// Both repos fold ~/.config and link both files individually.
	code, out, _ := exec(t, "--home", home, "-n")
	if code != 1 || !strings.Contains(out, "b.conf") {
		t.Fatalf("both repos = %d %q", code, out)
	}

	localConfig(t, fmt.Sprintf(`repos = [%q, %q]
profile = "solo"

[profiles.solo]
repos = [%q]
`, repoA, repoB, repoA))
	code, out, _ = exec(t, "--home", home, "-n")
	if code != 1 || strings.Contains(out, "b.conf") {
		t.Fatalf("profile repos = %d %q", code, out)
	}
}

func TestUnknownProfile(t *testing.T) {
	repoA, _, home := setupTwo(t)
	localConfig(t, fmt.Sprintf("repos = [%q]\nprofile = \"typo\"\n", repoA))

	code, _, stderr := exec(t, "--home", home, "-n")
	if code != 2 || !strings.Contains(stderr, "unknown profile") {
		t.Fatalf("unknown profile = %d %q", code, stderr)
	}
}

func TestMissingRepoRoot(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	missing := filepath.Join(t.TempDir(), "nope")
	localConfig(t, fmt.Sprintf("repos = [%q]\n", missing))

	code, _, stderr := exec(t, "-n")
	if code != 2 || !strings.Contains(stderr, "no such file") {
		t.Fatalf("missing repo = %d %q", code, stderr)
	}
}

func TestConfigPathsUseRealHome(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	write(t, filepath.Join(fakeHome, "dotfiles", "pa", "dot-config", "common", "a.conf"), "a")
	home := filepath.Join(t.TempDir(), "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	localConfig(t, "repos = [\"~/dotfiles\"]\n")

	// --home is the deployment target; ~ in the config still means $HOME.
	code, out, stderr := exec(t, "--home", home, "-n")
	if code != 1 || !strings.Contains(out, "+ ~/.config") {
		t.Fatalf("config paths with --home = %d %q %q", code, out, stderr)
	}
}

func TestSingleRepoRunFoldsAsTheWholeMachine(t *testing.T) {
	repoA, repoB, home := setupTwo(t)
	t.Setenv("HOME", home)
	write(t, filepath.Join(repoA, "demo/dot-config/demo/one"), "1")
	write(t, filepath.Join(repoB, "demo/dot-config/demo/two"), "2")
	local := filepath.Join(t.TempDir(), "config.toml")
	write(t, local, fmt.Sprintf("repos = [%q, %q]\n", repoA, repoB))

	if code, out, stderr := exec(t, "-C", repoA, "--home", home, "--local-config", local); code != 0 {
		t.Fatalf("exit %d: %s%s", code, out, stderr)
	}
	info, err := os.Lstat(filepath.Join(home, ".config/demo"))
	if err != nil || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("~/.config/demo should be a real directory: %v %v", info, err)
	}
	if _, err := os.Lstat(filepath.Join(home, ".config/demo/two")); !os.IsNotExist(err) {
		t.Fatalf("the left-out repo must not deploy: %v", err)
	}
}
