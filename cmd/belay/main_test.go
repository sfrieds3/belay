package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// setupCLI makes a repo with default packages (nvim, git) and two optional
// groups (personal/mine, work/mine2), a home, and an isolated XDG config dir.
func setupCLI(t *testing.T) (repo, home string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	repo, home = filepath.Join(root, "repo"), filepath.Join(root, "home")
	for _, d := range []string{
		filepath.Join(repo, "nvim", "dot-config", "nvim"),
		filepath.Join(repo, "git", "dot-config", "git"),
		filepath.Join(repo, "personal", "mine", "dot-config", "mine"),
		filepath.Join(repo, "work", "mine2", "dot-config", "mine2"),
		home,
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for path, content := range map[string]string{
		filepath.Join(repo, "nvim", "dot-config", "nvim", "init.lua"):      "vim",
		filepath.Join(repo, "git", "dot-config", "git", "config"):          "git",
		filepath.Join(repo, "personal", "mine", "dot-config", "mine", "x"): "mine",
		filepath.Join(repo, "work", "mine2", "dot-config", "mine2", "x"):   "mine2",
	} {
		write(t, path, content)
	}
	write(t, filepath.Join(repo, ".belay", "config.toml"), "[optional.personal]\n[optional.work]\n")
	return repo, home
}

// localConfigPath returns the isolated local config path and writes content to
// it.
func localConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "belay", "config.toml")
	write(t, path, content)
	return path
}

func exec(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errs bytes.Buffer
	code = run(args, &out, &errs)
	return code, out.String(), errs.String()
}

func TestExitCodes(t *testing.T) {
	repo, home := setupCLI(t)
	common := []string{"-C", repo, "--home", home}

	code, out, _ := exec(t, append(common, "--check")...)
	if code != 1 {
		t.Fatalf("--check before apply = %d, want 1 (out=%q)", code, out)
	}
	if !strings.Contains(out, "+ ~/.config") {
		t.Fatalf("--check output missing action: %q", out)
	}
	if _, err := os.Lstat(filepath.Join(home, ".config")); err == nil {
		t.Fatal("--check modified the filesystem")
	}

	code, _, errOut := exec(t, common...)
	if code != 0 {
		t.Fatalf("apply = %d, want 0 (stderr=%q)", code, errOut)
	}

	code, out, _ = exec(t, append(common, "--check")...)
	if code != 0 {
		t.Fatalf("--check after apply = %d, want 0 (out=%q)", code, out)
	}
	if !strings.Contains(out, "in sync") {
		t.Fatalf("expected in-sync summary, got %q", out)
	}

	// A real file at the target is a conflict: exit 2 and untouched.
	target := filepath.Join(home, ".config/nvim")
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ = exec(t, append(common, "--check")...)
	if code != 2 {
		t.Fatalf("--check conflict = %d, want 2 (out=%q)", code, out)
	}
	if !strings.Contains(out, "! ~/.config/nvim") {
		t.Fatalf("conflict not reported: %q", out)
	}
	if !strings.Contains(out, "belay: 1 conflicts") {
		t.Fatalf("conflict summary missing: %q", out)
	}
	code, out, _ = exec(t, append(common, "--check", "-q")...)
	if code != 2 || strings.Contains(out, "belay: 1 conflicts") {
		t.Fatalf("quiet conflict check = %d %q", code, out)
	}
	code, _, _ = exec(t, common...)
	if code != 2 {
		t.Fatalf("apply conflict = %d, want 2", code)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "keep" {
		t.Fatalf("conflicting file changed: %q %v", data, err)
	}
}

func TestColorFlag(t *testing.T) {
	repo, home := setupCLI(t)
	common := []string{"-C", repo, "--home", home, "-n"}

	// auto in a buffer (not a terminal) is plain.
	code, out, _ := exec(t, common...)
	if code != 1 || strings.Contains(out, "\x1b[") {
		t.Fatalf("auto color in a pipe = %d %q", code, out)
	}

	// always emits ANSI, and the create marker is green.
	code, out, _ = exec(t, append(common, "--color", "always")...)
	if code != 1 || !strings.Contains(out, "\x1b[32m+\x1b[0m") {
		t.Fatalf("--color always = %d %q", code, out)
	}

	// never stays plain.
	code, out, _ = exec(t, append(common, "--color", "never")...)
	if code != 1 || strings.Contains(out, "\x1b[") {
		t.Fatalf("--color never = %d %q", code, out)
	}

	code, _, stderr := exec(t, append(common, "--color", "sometimes")...)
	if code != 2 || !strings.Contains(stderr, "invalid --color") {
		t.Fatalf("invalid --color = %d %q", code, stderr)
	}
}

func TestRepoResolution(t *testing.T) {
	repo, home := setupCLI(t)
	write(t, filepath.Join(repo, ".belay", "config.toml"), "")
	// From a subdirectory, the nearest .belay/config.toml wins.
	t.Chdir(filepath.Join(repo, "nvim", "dot-config", "nvim"))
	code, out, _ := exec(t, "--home", home, "-n")
	if code != 1 || !strings.Contains(out, "+ ~/.config") {
		t.Fatalf(".belay/config.toml resolution = %d %q", code, out)
	}

	// Without .belay/config.toml, the git toplevel is used.
	other := t.TempDir()
	for _, d := range []string{
		filepath.Join(other, ".git"),
		filepath.Join(other, "demo", "dot-config", "demo"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(other, "demo", "dot-config", "demo", "x"), "x")
	t.Chdir(filepath.Join(other, "demo", "dot-config", "demo"))
	code, out, _ = exec(t, "--home", home, "-n")
	if code != 1 || !strings.Contains(out, "+ ~/.config") {
		t.Fatalf("git toplevel resolution = %d %q", code, out)
	}
}

func TestReportedVersion(t *testing.T) {
	for _, tt := range []struct {
		name, stamped string
		info          *debug.BuildInfo
		want          string
	}{
		{"release stamp wins", "1.2.3", &debug.BuildInfo{Main: debug.Module{Version: "v1.2.4"}}, "1.2.3"},
		{"module release", "", &debug.BuildInfo{Main: debug.Module{Version: "v1.2.3"}}, "1.2.3"},
		{"pseudo-version", "", &debug.BuildInfo{Main: debug.Module{Version: "v0.0.0-20261217180000-abcdef123456"}}, "0.0.0-20261217180000-abcdef123456"},
		{"development build", "", &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, "dev"},
		{"empty module version", "", &debug.BuildInfo{}, "dev"},
		{"no build info", "", nil, "dev"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := reportedVersion(tt.stamped, tt.info); got != tt.want {
				t.Errorf("reportedVersion = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFlags(t *testing.T) {
	repo, home := setupCLI(t)

	code, out, _ := exec(t, "--version")
	if code != 0 || out != "belay dev\n" {
		t.Fatalf("--version = %d %q", code, out)
	}

	// -q hides the summary but keeps changes.
	code, out, _ = exec(t, "-C", repo, "--home", home, "-q", "-n")
	if code != 1 || strings.Contains(out, "changes pending") {
		t.Fatalf("quiet check = %d %q", code, out)
	}

	// Optional packages only deploy with -w or by name.
	code, out, _ = exec(t, "-C", repo, "--home", home, "-n", "-w", "personal")
	if code != 1 || !strings.Contains(out, "+ ~/.config/mine") || strings.Contains(out, "+ ~/.config/mine2") {
		t.Fatalf("-w personal = %d %q", code, out)
	}
	// -w is repeatable.
	code, out, _ = exec(t, "-C", repo, "--home", home, "-n", "-w", "personal", "-w", "work")
	if code != 1 || !strings.Contains(out, "+ ~/.config/mine") || !strings.Contains(out, "+ ~/.config/mine2") {
		t.Fatalf("-w personal -w work = %d %q", code, out)
	}
	// all means every group.
	code, out, _ = exec(t, "-C", repo, "--home", home, "-n", "--with", "all")
	if code != 1 || !strings.Contains(out, "+ ~/.config/mine") || !strings.Contains(out, "+ ~/.config/mine2") {
		t.Fatalf("--with all = %d %q", code, out)
	}

	// Positional names restrict the run to exactly those packages or groups.
	code, out, _ = exec(t, "-C", repo, "--home", home, "-n", "mine")
	if code != 1 || !strings.Contains(out, "+ ~/.config/mine") || strings.Contains(out, "+ ~/.config/nvim") {
		t.Fatalf("positional package = %d %q", code, out)
	}
	code, out, _ = exec(t, "-C", repo, "--home", home, "-n", "personal")
	if code != 1 || !strings.Contains(out, "+ ~/.config/mine") || strings.Contains(out, "+ ~/.config/mine2") {
		t.Fatalf("positional group = %d %q", code, out)
	}

	// Unknown names are errors.
	code, _, stderr := exec(t, "-C", repo, "--home", home, "nope")
	if code != 2 || !strings.Contains(stderr, "unknown package or optional group") {
		t.Fatalf("unknown package = %d %q", code, stderr)
	}
	code, _, stderr = exec(t, "-C", repo, "--home", home, "-w", "nope")
	if code != 2 || !strings.Contains(stderr, "unknown optional group") {
		t.Fatalf("unknown group = %d %q", code, stderr)
	}
}

func TestAutomaticOptionalGroups(t *testing.T) {
	repo, home := setupCLI(t)
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(repo, "personal", "mine", "dot-fold", "personal"), "personal")
	write(t, filepath.Join(repo, "nvim", "dot-fold", "editor"), "editor")
	write(t, filepath.Join(repo, "extras", "config"), "config")
	write(t, filepath.Join(repo, ".belay", "config.toml"), fmt.Sprintf(`
[optional.personal]
when = { os = %q, hostname = %q }

[optional.personal.links]
"~/.extra.conf" = "extras/config"

[optional.work]
when = { os = %q, hostname = %q }

[optional.nvim]
when = { hostname = %q }
[optional.nvim.links]
"~/.editor.conf" = "extras/config"
[optional.git]
when = { os = %q }

[profiles.subset]
packages = ["nvim"]

[profiles.additive]
with = ["work"]
`, runtime.GOOS, host, runtime.GOOS, host+"-other", host+"-other", runtime.GOOS))

	for _, tt := range []struct {
		name                  string
		args                  []string
		mine, work, nvim, git bool
	}{
		{name: "default", mine: true, git: true},
		{name: "positional subset", args: []string{"nvim"}, nvim: true},
		{name: "profile subset", args: []string{"-p", "subset"}, nvim: true},
		{name: "profile with", args: []string{"-p", "additive"}, mine: true, work: true, git: true},
		{name: "names replace profile groups", args: []string{"-p", "additive", "nvim"}, nvim: true},
		{name: "names keep --with", args: []string{"-p", "additive", "-w", "work", "nvim"}, nvim: true, work: true},
		{name: "explicit nonmatching group", args: []string{"work"}, work: true},
		{name: "add nonmatching package", args: []string{"-w", "nvim"}, mine: true, nvim: true, git: true},
		{name: "force all", args: []string{"-w", "all", "nvim"}, mine: true, work: true, nvim: true, git: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			code, out, stderr := exec(t, append([]string{"-C", repo, "--home", home, "-n"}, tt.args...)...)
			if code != 1 {
				t.Fatalf("exit = %d, want 1; stdout: %q; stderr: %q", code, out, stderr)
			}
			for target, want := range map[string]bool{
				"~/.config/mine":   tt.mine,
				"~/.extra.conf":    tt.mine,
				"~/.fold/personal": tt.mine, // the nonmatching package still prevents folding ~/.fold
				"~/.fold/editor":   tt.nvim,
				"~/.config/mine2":  tt.work,
				"~/.config/git":    tt.git,
				"~/.editor.conf":   tt.nvim,
			} {
				if got := strings.Contains(out, "+ "+target+" -> "); got != want {
					t.Errorf("planned create for %s = %t, want %t; output: %q", target, got, want, out)
				}
			}
		})
	}
}

func TestPackagesWithOptionalGroups(t *testing.T) {
	repo, home := setupCLI(t)
	write(t, filepath.Join(repo, "extras", "config"), "config")
	write(t, filepath.Join(repo, ".belay", "config.toml"), `
[links]
"~/.default.conf" = "extras/config"

[optional.personal]
[optional.work.links]
"~/.work.conf" = "extras/config"

[profiles.work]
with = ["work"]
packages = ["nvim"]
`)
	for _, tt := range []struct {
		name     string
		args     []string
		personal bool
	}{
		{name: "CLI selection", args: []string{"-w", "work", "nvim"}},
		{name: "profile selection", args: []string{"-p", "work"}},
		{name: "all optional groups", args: []string{"--with", "all", "nvim"}, personal: true},
		{name: "CLI extends profile", args: []string{"-p", "work", "-w", "personal"}, personal: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			code, out, stderr := exec(t, append([]string{"-C", repo, "--home", home, "-n"}, tt.args...)...)
			if code != 1 {
				t.Fatalf("exit = %d, want 1; stdout: %q; stderr: %q", code, out, stderr)
			}
			for target, want := range map[string]bool{
				"~/.config/nvim":  true,
				"~/.config/mine2": true,
				"~/.work.conf":    true,
				"~/.config/git":   false,
				"~/.default.conf": false,
				"~/.config/mine":  tt.personal,
			} {
				if got := strings.Contains(out, "+ "+target+" -> "); got != want {
					t.Errorf("planned create for %s = %t, want %t; output: %q", target, got, want, out)
				}
			}
		})
	}

	code, _, stderr := exec(t, "-C", repo, "--home", home, "-n", "-w", "nope", "nvim")
	if code != 2 || !strings.Contains(stderr, `unknown optional group "nope"`) {
		t.Fatalf("unknown group with a positional package = %d %q", code, stderr)
	}
}

func TestLocalConfigMerge(t *testing.T) {
	repo, home := setupCLI(t)
	write(t, filepath.Join(repo, "local-personal", "mine3", "dot-config", "mine3", "x"), "mine3")
	localConfig(t, `
shared = ["git"]

[optional.personal]
dir = "local-personal"
`)

	// shared concatenates and the local group dir wins.
	code, out, _ := exec(t, "-C", repo, "--home", home, "-n", "-w", "personal")
	if code != 1 || !strings.Contains(out, "+ ~/.config/mine3") || strings.Contains(out, "+ ~/.config/mine -> ") {
		t.Fatalf("local merge = %d %q", code, out)
	}
	if !strings.Contains(out, "+ ~/.config/git/config") {
		t.Fatalf("local shared not merged: %q", out)
	}

	// --no-local ignores the local config.
	code, out, _ = exec(t, "-C", repo, "--home", home, "-n", "--no-local", "-w", "personal")
	if code != 1 || !strings.Contains(out, "+ ~/.config/mine") || strings.Contains(out, "+ ~/.config/mine3") {
		t.Fatalf("--no-local = %d %q", code, out)
	}
	if strings.Contains(out, "+ ~/.config/git/config") {
		t.Fatalf("--no-local still merged shared: %q", out)
	}

	// --local-config reads an explicit file instead.
	custom := filepath.Join(t.TempDir(), "custom.toml")
	write(t, custom, "[optional.work]\ndir = \"local-personal\"\n")
	code, out, _ = exec(t, "-C", repo, "--home", home, "-n", "--local-config", custom, "-w", "work")
	if code != 1 || !strings.Contains(out, "+ ~/.config/mine3") || strings.Contains(out, "+ ~/.config/mine2") {
		t.Fatalf("--local-config = %d %q", code, out)
	}
}

func TestLocalConfigHomeFallback(t *testing.T) {
	repo, home := setupCLI(t)
	fakeHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", fakeHome)
	write(t, filepath.Join(fakeHome, ".config", "belay", "config.toml"), "[optional.work]\ndir = \"local-personal\"\n")
	write(t, filepath.Join(repo, "local-personal", "mine3", "dot-config", "mine3", "x"), "x")
	code, out, _ := exec(t, "-C", repo, "--home", home, "-n", "-w", "work")
	if code != 1 || !strings.Contains(out, "+ ~/.config/mine3") || strings.Contains(out, "+ ~/.config/mine2") {
		t.Fatalf("home fallback = %d %q", code, out)
	}
}

func TestLocalRepoKey(t *testing.T) {
	repo, home := setupCLI(t)
	unrelated := t.TempDir()
	t.Chdir(unrelated)

	localConfig(t, "repo = \""+repo+"\"\n")
	code, out, _ := exec(t, "--home", home, "-n")
	if code != 1 || !strings.Contains(out, "+ ~/.config") {
		t.Fatalf("repo key = %d %q", code, out)
	}

	// The value may be home-relative.
	t.Setenv("HOME", filepath.Dir(repo))
	localConfig(t, "repo = \"~/"+filepath.Base(repo)+"\"\n")
	code, out, _ = exec(t, "--home", home, "-n")
	if code != 1 || !strings.Contains(out, "+ ~/.config") {
		t.Fatalf("repo key with ~ = %d %q", code, out)
	}

	// --no-local ignores the repo key, leaving no repo to run.
	code, out, stderr := exec(t, "--home", home, "-n", "--no-local")
	if code != 2 || !strings.Contains(stderr, "no dotfiles repo found") {
		t.Fatalf("--no-local with repo key = %d %q %q", code, out, stderr)
	}
}

func TestLocalConfigUnknownKey(t *testing.T) {
	repo, home := setupCLI(t)
	path := localConfig(t, "bogus = 1\n")
	code, _, stderr := exec(t, "-C", repo, "--home", home, "-n")
	if code != 2 || !strings.Contains(stderr, path) || !strings.Contains(stderr, "unknown key") {
		t.Fatalf("unknown local key = %d %q, want the path %s", code, stderr, path)
	}
}

func TestLocalRepoKeyNotAllowedInRepoConfig(t *testing.T) {
	repo, home := setupCLI(t)
	write(t, filepath.Join(repo, ".belay", "config.toml"), "repo = \"~/elsewhere\"\n")
	code, _, stderr := exec(t, "-C", repo, "--home", home, "-n")
	if code != 2 || !strings.Contains(stderr, "repo is only allowed in the local config") {
		t.Fatalf("repo in repo config = %d %q", code, stderr)
	}
}

func TestConfigLinkMissingSourceCheck(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	repo, home := filepath.Join(root, "repo"), filepath.Join(root, "home")
	for _, d := range []string{repo, home} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(repo, ".belay", "config.toml"), "[links]\n\"~/.gone.conf\" = \"extras/gone.conf\"\n")

	code, out, stderr := exec(t, "-C", repo, "--home", home, "--check")
	if code != 0 {
		t.Fatalf("--check with a missing source = %d, want 0 (out=%q stderr=%q)", code, out, stderr)
	}
	if !strings.Contains(out, "? ~/.gone.conf (source missing:") {
		t.Fatalf("missing source not reported: %q", out)
	}

	// Applying the same plan makes no link, so the summary must not count one.
	code, out, stderr = exec(t, "-C", repo, "--home", home)
	if code != 0 {
		t.Fatalf("apply with a missing source = %d, want 0 (out=%q stderr=%q)", code, out, stderr)
	}
	if !strings.Contains(out, "belay: 0 applied") {
		t.Fatalf("missing source counted as applied: %q", out)
	}
}

func TestAdoptCheck(t *testing.T) {
	repo, home := setupCLI(t)
	target := filepath.Join(home, ".config", "nvim")
	write(t, filepath.Join(target, "home.lua"), "home")
	source := filepath.Join(repo, "nvim", "dot-config", "nvim", "init.lua")

	code, out, _ := exec(t, "-C", repo, "--home", home, "--check", "--adopt")
	if code != 1 {
		t.Fatalf("--check --adopt = %d, want 1 (out=%q)", code, out)
	}
	if !strings.Contains(out, "> ~/.config/nvim") {
		t.Fatalf("adopt action not printed: %q", out)
	}
	// The dry run changed nothing, on either side.
	if info, err := os.Lstat(target); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("target changed by --check: %v %v", info, err)
	}
	if data, err := os.ReadFile(filepath.Join(target, "home.lua")); err != nil || string(data) != "home" {
		t.Fatalf("target content changed by --check: %q %v", data, err)
	}
	if data, err := os.ReadFile(source); err != nil || string(data) != "vim" {
		t.Fatalf("repo source changed by --check: %q %v", data, err)
	}
}

func TestAdoptSafetyPreview(t *testing.T) {
	for _, tc := range []struct{ name, file, detail string }{
		{"template", "demo/dot-demo.tmpl", "template"},
		{"unversioned", "demo/dot-demo", "dot-demo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, home := setupCLI(t)
			write(t, filepath.Join(repo, tc.file), "repo")
			target := filepath.Join(home, ".demo")
			write(t, target, "home")
			for _, flags := range [][]string{{"-n"}, {"diff"}} {
				code, out, stderr := exec(t, append(flags, "-C", repo, "--home", home, "--adopt", "demo")...)
				if code != 2 || !strings.Contains(out, "! ~/.demo") || !strings.Contains(out, tc.detail) {
					t.Errorf("%v: exit %d, stdout %q, stderr %q", flags, code, out, stderr)
				}
			}
			if got := readFile(t, target); got != "home" {
				t.Fatalf("home content changed: %q", got)
			}
		})
	}
}
