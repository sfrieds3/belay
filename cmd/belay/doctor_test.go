package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoctorCollectsIndependentProblems(t *testing.T) {
	repo, home := setupCLI(t)
	brokenRepo := t.TempDir()
	invalidLocal := localConfig(t, "repos = [")
	data := map[string]string{
		filepath.Join(brokenRepo, ".belay/config.toml"):                "[broken",
		filepath.Join(brokenRepo, "demo/dot-other.tmpl"):               "{{.Vars.missing.key}}",
		filepath.Join(repo, ".belay/vars/first.toml"):                  "broken = [",
		filepath.Join(repo, ".belay/vars/second.toml"):                 "broken = [",
		filepath.Join(filepath.Dir(invalidLocal), "vars/machine.toml"): "broken = [",
		filepath.Join(repo, "git/dot-dupe-a"):                          "git",
		filepath.Join(repo, "nvim/dot-dupe-a"):                         "nvim",
		filepath.Join(repo, "git/dot-dupe-b"):                          "git",
		filepath.Join(repo, "personal/mine/dot-dupe-b"):                "mine",
		filepath.Join(repo, "git/dot-wrong.tmpl"):                      "{{",
		filepath.Join(repo, "personal/mine/dot-disabled.tmpl"):         "{{.BadField}}",
		filepath.Join(repo, "retired/.belay/generated/old"):            "keep",
		filepath.Join(repo, "removed/group/demo/.belay/generated/old"): "keep",
		filepath.Join(home, ".config/nvim"):                            "keep",
	}
	for path, value := range data {
		write(t, path, value)
	}
	links := map[string]string{
		filepath.Join(home, ".config/git"):    t.TempDir(),
		filepath.Join(home, ".gone"):          filepath.Join(repo, "git/gone"),
		filepath.Join(home, ".config/broken"): filepath.Join(t.TempDir(), "vanished"),
		filepath.Join(home, ".unrelated"):     filepath.Join(t.TempDir(), "vanished"),
	}
	for path, dest := range links {
		if err := os.Symlink(dest, path); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"doctor", "-C", repo, "-C", brokenRepo, "--home", home, "--quiet"}
	code, out, errs := exec(t, args...)
	if code != 1 || out != "" {
		t.Fatalf("doctor = %d; stdout=%q stderr=%q", code, out, errs)
	}
	for _, part := range []string{
		invalidLocal, filepath.Join(brokenRepo, ".belay/config.toml"),
		"duplicate target ~/.dupe-a", "from git in ", " and nvim in ",
		"foreign: ~/.config/git", "dangling managed " + repo + " [git]: ~/.gone", "dangling foreign: ~/.config/broken",
		"conflict: ! ~/.config/nvim", "dot-wrong.tmpl", "dot-disabled.tmpl", "dot-other.tmpl",
		"first.toml", "second.toml", "machine.toml", "stale generated directory", "retired/.belay/generated", "removed/group/demo/.belay/generated",
	} {
		if !strings.Contains(errs, part) {
			t.Errorf("doctor didn't report %q:\n%s", part, errs)
		}
	}
	if strings.Contains(errs, "duplicate target ~/.dupe-b") {
		t.Errorf("doctor reported a permitted optional overlap: %s", errs)
	}
	if strings.Contains(errs, ".unrelated") {
		t.Errorf("doctor reported an unrelated top-level link: %s", errs)
	}
	for path, value := range data {
		if got, err := os.ReadFile(path); err != nil || string(got) != value {
			t.Errorf("doctor changed %s: %q, %v", path, got, err)
		}
	}
	for path, dest := range links {
		if got, err := os.Readlink(path); err != nil || got != dest {
			t.Errorf("doctor changed link %s: %q, %v", path, got, err)
		}
	}
}

func TestDoctorNoForeignHidesOnlyForeignLinks(t *testing.T) {
	repo, home := setupCLI(t)
	write(t, filepath.Join(home, ".config/nvim/init.lua"), "mine")
	foreign := t.TempDir()
	localConfig(t, `[links]
"~/.config/missing-local" = "~/gone"
`)
	for path, dest := range map[string]string{
		filepath.Join(home, ".config/foreign"):         foreign,
		filepath.Join(home, ".config/missing-foreign"): filepath.Join(t.TempDir(), "gone"),
		filepath.Join(home, ".config/missing-local"):   filepath.Join(home, "gone"),
		filepath.Join(home, ".gone"):                   filepath.Join(repo, "git/gone"),
	} {
		if err := os.Symlink(dest, path); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"doctor", "-C", repo, "--home", home}
	code, _, errs := exec(t, args...)
	if code != 1 {
		t.Fatalf("doctor = %d: %s", code, errs)
	}
	for _, part := range []string{"foreign: ~/.config/foreign", "dangling foreign: ~/.config/missing-foreign", "dangling managed", "conflict: ! ~/.config/nvim"} {
		if !strings.Contains(errs, part) {
			t.Errorf("doctor didn't report %q:\n%s", part, errs)
		}
	}

	code, _, errs = exec(t, append(args, "--no-foreign")...)
	if code != 1 {
		t.Fatalf("doctor --no-foreign = %d: %s", code, errs)
	}
	for _, part := range []string{"foreign", "missing-foreign"} {
		if strings.Contains(errs, part) {
			t.Errorf("doctor --no-foreign still reported %q:\n%s", part, errs)
		}
	}
	for _, part := range []string{"dangling managed " + repo, "dangling managed local [links]: ~/.config/missing-local", "conflict: ! ~/.config/nvim"} {
		if !strings.Contains(errs, part) {
			t.Errorf("doctor --no-foreign dropped %q:\n%s", part, errs)
		}
	}
}

func TestDoctorIgnoresPendingChangesAndSkipsSymlinkTrees(t *testing.T) {
	repo, home := setupCLI(t)
	write(t, filepath.Join(repo, "git/dot-good.tmpl"), "{{.OS}}")
	write(t, filepath.Join(repo, "nvim/.belay/generated/previous"), "still a package")
	outside := t.TempDir()
	write(t, filepath.Join(outside, "old/.belay/generated/old"), "unrelated")
	if err := os.Symlink(outside, filepath.Join(repo, "external")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(repo, ".belay/config.toml"), "[profiles.base]\n")
	localConfig(t, "profile = 'base'\n")
	args := []string{"doctor", "-C", repo, "--home", home}
	if code, out, errs := exec(t, args...); code != 0 || !strings.Contains(out, "no layout problems") || errs != "" {
		t.Fatalf("doctor = %d; stdout=%q stderr=%q", code, out, errs)
	}
	if code, out, errs := exec(t, append(args, "-q")...); code != 0 || out != "" || errs != "" {
		t.Fatalf("quiet doctor = %d; stdout=%q stderr=%q", code, out, errs)
	}
	for _, path := range []string{filepath.Join(repo, "git/.belay"), filepath.Join(home, ".good"), filepath.Join(home, ".config")} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Errorf("doctor created %s: %v", path, err)
		}
	}
}

func TestDoctorContinuesPastUnavailableRepo(t *testing.T) {
	repo, home := setupCLI(t)
	missing := filepath.Join(t.TempDir(), "missing")
	write(t, filepath.Join(repo, "work/mine2/dot-bad.tmpl"), "{{")
	write(t, filepath.Join(repo, ".belay/config.toml"), `
[links]
"~/.duplicate" = "source-a"
"~/./.duplicate" = "source-b"
"~/.absent" = "missing-source"

[optional.work]
`)
	write(t, filepath.Join(repo, "source-a"), "value")
	code, _, errs := exec(t, "doctor", "-C", missing, "-C", repo, "--home", home)
	if code != 1 {
		t.Fatalf("doctor = %d: %s", code, errs)
	}
	for _, part := range []string{missing, "dot-bad.tmpl", "duplicate target ~/.duplicate", "missing: ? ~/.absent"} {
		if !strings.Contains(errs, part) {
			t.Errorf("doctor didn't report %q: %s", part, errs)
		}
	}
}

func TestDoctorRejectsPackageArguments(t *testing.T) {
	if code, _, errs := exec(t, "doctor", "demo"); code != 2 || !strings.Contains(errs, "does not take package") {
		t.Fatalf("doctor = %d: %s", code, errs)
	}
}
