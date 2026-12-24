package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeHookConfig(t *testing.T, repo, hooks string) {
	t.Helper()
	write(t, filepath.Join(repo, ".belay", "config.toml"), "[optional.personal]\n[optional.work]\n"+hooks)
}

func TestHooksRunOnChangeAndAlways(t *testing.T) {
	repo, home := setupCLI(t)
	writeHookConfig(t, repo, `[hooks.nvim]
post = ['printf "post\n" >> "$BELAY_HOME/post.log"']
always = ['printf "always\n" >> "$BELAY_HOME/always.log"']
`)
	common := []string{"-C", repo, "--home", home}
	post, always := filepath.Join(home, "post.log"), filepath.Join(home, "always.log")

	// A check never runs hooks.
	if code, _, _ := exec(t, append(common, "-n")...); code != 1 {
		t.Fatalf("-n = %d, want 1", code)
	}
	for _, path := range []string{post, always} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("-n ran a hook: %s exists", path)
		}
	}

	if code, _, errs := exec(t, common...); code != 0 {
		t.Fatalf("deploy = %d %q", code, errs)
	}
	if got := readFile(t, post); got != "post\n" {
		t.Errorf("post after change = %q", got)
	}
	if got := readFile(t, always); got != "always\n" {
		t.Errorf("always after change = %q", got)
	}

	// Nothing changes now, so only the always hook runs again.
	if code, _, errs := exec(t, common...); code != 0 {
		t.Fatalf("second deploy = %d %q", code, errs)
	}
	if got := readFile(t, post); got != "post\n" {
		t.Errorf("post ran without a change = %q", got)
	}
	if got := readFile(t, always); got != "always\nalways\n" {
		t.Errorf("always did not run again = %q", got)
	}
}

func TestHookEnvironment(t *testing.T) {
	repo, home := setupCLI(t)
	writeHookConfig(t, repo, `[hooks.nvim]
post = ['printf "%s|%s|%s|%s" "$BELAY_REPO" "$BELAY_PACKAGE" "$BELAY_HOME" "$(pwd)" > "$BELAY_HOME/env.txt"']
`)
	if code, _, errs := exec(t, "-C", repo, "--home", home); code != 0 {
		t.Fatalf("deploy = %d %q", code, errs)
	}
	cwd, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{repo, "nvim", home, cwd}, "|")
	if got := readFile(t, filepath.Join(home, "env.txt")); got != want {
		t.Errorf("hook environment = %q, want %q", got, want)
	}
}

func TestHookFailureKeepsLinks(t *testing.T) {
	repo, home := setupCLI(t)
	writeHookConfig(t, repo, "[hooks.nvim]\npost = [\"echo boom >&2; exit 3\"]\n")
	code, _, errs := exec(t, "-C", repo, "--home", home)
	if code != 2 {
		t.Fatalf("failing hook = %d, want 2", code)
	}
	if !strings.Contains(errs, "hook nvim") || !strings.Contains(errs, "boom") {
		t.Errorf("hook failure not reported: %q", errs)
	}
	if _, err := os.Lstat(filepath.Join(home, ".config", "nvim")); err != nil {
		t.Errorf("links were not applied: %v", err)
	}
}

func TestHooksJSON(t *testing.T) {
	repo, home := setupCLI(t)
	writeHookConfig(t, repo, "[hooks.nvim]\npost = [\"echo hook-stdout\"]\n")
	code, out, errs := exec(t, "-C", repo, "--home", home, "--json")
	if code != 0 {
		t.Fatalf("json deploy = %d %q", code, errs)
	}
	var report jsonReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("hook output corrupted the JSON report: %v\n%s", err, out)
	}
	if report.Mode != "apply" {
		t.Errorf("mode = %q", report.Mode)
	}
	if !strings.Contains(errs, "hook-stdout") {
		t.Errorf("hook output not on stderr: %q", errs)
	}
}
