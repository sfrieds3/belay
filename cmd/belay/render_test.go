package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderCommand(t *testing.T) {
	repo, home := setupCLI(t)
	write(t, filepath.Join(repo, "git", "dot-gitconfig.tmpl"), "email = {{ .Vars.personal.email }}\n")
	write(t, filepath.Join(repo, ".belay", "vars", "personal.toml"), "email = \"repo@example.com\"\n")
	common := []string{"-C", repo, "--home", home}

	code, out, errs := exec(t, append([]string{"render"}, append(common, "~/.gitconfig")...)...)
	if code != 0 || out != "email = repo@example.com\n" {
		t.Fatalf("render = %d %q %q", code, out, errs)
	}

	// A package name renders every template it deploys.
	code, out, _ = exec(t, append([]string{"render"}, append(common, "git")...)...)
	if code != 0 || out != "email = repo@example.com\n" {
		t.Fatalf("render git = %d %q", code, out)
	}

	// Before deploying there is no generated file, so the diff is all additions.
	code, out, _ = exec(t, append([]string{"render", "--diff"}, append(common, "~/.gitconfig")...)...)
	if code != 0 || !strings.Contains(out, "+email = repo@example.com") {
		t.Fatalf("render --diff = %d %q", code, out)
	}

	// -n shows the pending render but writes nothing.
	if code, out, _ := exec(t, append(common, "-n")...); code != 1 || !strings.Contains(out, "~ "+filepath.Join(repo, "git", ".belay", "generated")) {
		t.Fatalf("-n = %d %q, want a pending render", code, out)
	}
	if _, err := os.Lstat(filepath.Join(repo, "git", ".belay", "generated")); !os.IsNotExist(err) {
		t.Fatalf("-n wrote the generated directory: %v", err)
	}
	if code, _, _ := exec(t, common...); code != 0 {
		t.Fatalf("deploy = %d", code)
	}
	// After deploying, rendering matches the generated file: no diff.
	code, out, _ = exec(t, append([]string{"render", "--diff"}, append(common, "~/.gitconfig")...)...)
	if code != 0 || out != "" {
		t.Fatalf("render --diff after deploy = %d %q, want no diff", code, out)
	}

	code, _, errs = exec(t, append([]string{"render"}, append(common, "~/.nope")...)...)
	if code != 2 || !strings.Contains(errs, "no template deploys to") {
		t.Fatalf("render unknown = %d %q", code, errs)
	}
}

func TestVarsCommand(t *testing.T) {
	repo, home := setupCLI(t)
	write(t, filepath.Join(repo, ".belay", "vars", "personal.toml"), "email = \"repo@example.com\"\nname = \"Repo\"\n")
	write(t, filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "belay", "vars", "personal.toml"), "email = \"local@example.com\"\n")
	common := []string{"-C", repo, "--home", home}

	code, out, errs := exec(t, append([]string{"vars"}, common...)...)
	if code != 0 || out != "personal: email, name\n" {
		t.Fatalf("vars = %d %q %q", code, out, errs)
	}
	code, out, _ = exec(t, append([]string{"vars", "--show"}, common...)...)
	if code != 0 || out != "personal: email=local@example.com, name=Repo\n" {
		t.Fatalf("vars --show = %d %q", code, out)
	}
	code, out, _ = exec(t, append([]string{"vars", "--json"}, common...)...)
	if code != 0 || !strings.Contains(out, `"email":"\u003credacted\u003e"`) {
		t.Fatalf("vars --json = %d %q", code, out)
	}
}
