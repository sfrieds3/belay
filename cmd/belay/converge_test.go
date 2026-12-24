package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sfrieds3/belay/internal/manifest"
)

func TestConvergenceScopesNarrowingAndNoPrune(t *testing.T) {
	repoA, repoB, home := setupTwo(t)
	localConfig(t, fmt.Sprintf("repos = [%q,%q]\n", repoA, repoB))
	config := "[optional.extra]\n"
	write(t, filepath.Join(repoA, ".belay/config.toml"), config+"[profiles.narrow]\npackages = ['pa']\n")
	write(t, filepath.Join(repoB, ".belay/config.toml"), config)
	write(t, filepath.Join(repoA, "extra/demo/dot-old-a"), "a")
	write(t, filepath.Join(repoB, "extra/demo/dot-old-b"), "b")
	args := []string{"--home", home}
	if code, _, err := exec(t, append(args, "--with", "all")...); code != 0 {
		t.Fatalf("setup deploy = %d: %s", code, err)
	}
	for _, flags := range [][]string{{"-n", "--no-prune"}, {"-n", "pa"}, {"-n", "--with", "extra"}} {
		if code, out, err := exec(t, append(args, flags...)...); code > 1 || strings.Contains(out, "- ~/.old-") {
			t.Fatalf("%v: %d %s %s", flags, code, out, err)
		}
	}
	if code, out, err := exec(t, append(args, "-n", "-p", "narrow")...); code != 1 || !strings.Contains(out, "- ~/.old-b (not in the current selection)") || strings.Contains(out, "- ~/.old-a") {
		t.Fatalf("preview = %d %s %s", code, out, err)
	}
	if code, _, err := exec(t, append(args, "-p", "narrow")...); code != 0 {
		t.Fatalf("apply = %d: %s", code, err)
	}
	if _, err := os.Readlink(filepath.Join(home, ".old-a")); err != nil {
		t.Fatalf("narrowed repo's link removed: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(home, ".old-b")); !os.IsNotExist(err) {
		t.Fatalf("other repo didn't converge: %v", err)
	}
}

func TestExplicitRepoWithoutInheritedProfileDoesNotPrune(t *testing.T) {
	repoA, repoB, home := setupTwo(t)
	write(t, filepath.Join(repoA, ".belay/config.toml"), "[profiles.work]\n")
	write(t, filepath.Join(repoB, ".belay/config.toml"), "[optional.extra]\n")
	write(t, filepath.Join(repoB, "extra/demo/dot-old"), "extra")
	localConfig(t, fmt.Sprintf("repos = [%q,%q]\nprofile = 'work'\n", repoA, repoB))
	args := []string{"--home", home, "-C", repoB}
	if code, _, err := exec(t, append(args, "--no-local", "--with", "extra")...); code != 0 {
		t.Fatalf("setup deploy = %d: %s", code, err)
	}
	// Before scoped profile fallback this is rejected. With fallback, deployment
	// may use defaults but must still leave the old link alone.
	if code, _, err := exec(t, args...); code != 0 && (code != 2 || !strings.Contains(err, "unknown profile")) {
		t.Fatalf("inherited profile = %d: %s", code, err)
	}
	if _, err := os.Readlink(filepath.Join(home, ".old")); err != nil {
		t.Fatalf("inherited profile removed link: %v", err)
	}
	if code, _, err := exec(t, append(args, "-p", "work")...); code != 2 || !strings.Contains(err, "unknown profile") {
		t.Fatalf("explicit unknown profile = %d: %s", code, err)
	}
}

func TestAddAndUnlinkDoNotConverge(t *testing.T) {
	repo, home := setupCLI(t)
	write(t, filepath.Join(repo, ".belay/config.toml"), "[optional.extra]\n")
	write(t, filepath.Join(repo, "extra/demo/dot-extra"), "extra")
	args := []string{"-C", repo, "--home", home, "--no-local"}
	if code, _, err := exec(t, append(args, "--with", "extra")...); code != 0 {
		t.Fatalf("setup = %d: %s", code, err)
	}
	add := filepath.Join(home, ".added")
	write(t, add, "added")
	if code, _, err := exec(t, append(append([]string{"add"}, args...), add, "new")...); code != 0 {
		t.Fatalf("add = %d: %s", code, err)
	}
	if code, _, err := exec(t, append(append([]string{"unlink"}, args...), "new")...); code != 0 {
		t.Fatalf("unlink = %d: %s", code, err)
	}
	if _, err := os.Readlink(filepath.Join(home, ".extra")); err != nil {
		t.Fatalf("unselected group was cleaned up: %v", err)
	}
	if _, err := os.Lstat(add); !os.IsNotExist(err) {
		t.Fatalf("explicit link was not removed: %v", err)
	}
}

func TestInvalidDeploymentDoesNotRemoveLinks(t *testing.T) {
	repo, home := setupCLI(t)
	cfg := filepath.Join(repo, ".belay", "config.toml")
	write(t, cfg, "[optional.extra]\n")
	write(t, filepath.Join(repo, "extra/demo/dot-retain"), "keep")
	args := []string{"--no-local", "-C", repo, "--home", home}
	if code, _, err := exec(t, append(args, "--with", "extra")...); code != 0 {
		t.Fatalf("setup deploy = %d: %s", code, err)
	}
	target := filepath.Join(home, ".retain")
	before, err := os.Readlink(target)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, want string
		flags      []string
	}{
		{name: "unknown positional name", want: "unknown package or optional group", flags: []string{"missing"}},
		{name: "unknown selected profile package", want: "unknown package or optional group", flags: []string{"-p", "invalid"}},
		{name: "layout plan error", want: "duplicate target"},
	}
	write(t, cfg, "[optional.extra]\n[profiles.invalid]\npackages = ['missing']\n")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "layout plan error" {
				for _, pkg := range []string{"first", "second"} {
					write(t, filepath.Join(repo, pkg, "dot-duplicate"), pkg)
				}
			}
			if code, out, err := exec(t, append(args, tc.flags...)...); code != 2 || !strings.Contains(err, tc.want) || out != "" {
				t.Fatalf("invalid deployment = %d %s %s", code, out, err)
			}
			if got, err := os.Readlink(target); err != nil || got != before {
				t.Fatalf("existing link changed: %q %v", got, err)
			}
		})
	}
}

func TestConvergenceRequiresInheritedProfileToBeDefined(t *testing.T) {
	local := &manifest.Config{Profile: "wanted"}
	repo := &manifest.Config{Profiles: map[string]manifest.Profile{"other": {}}}
	runs := []repoRun{{Config: repo}}
	if inheritedProfileDefined(local, runs) {
		t.Fatal("would converge after ignoring the inherited profile")
	}
	repo.Profiles["wanted"] = manifest.Profile{}
	if !inheritedProfileDefined(local, runs) {
		t.Fatal("would not converge with a resolved inherited profile")
	}
}
