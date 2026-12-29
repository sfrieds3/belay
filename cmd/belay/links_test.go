package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sfrieds3/belay/internal/plan"
)

func TestLocalLinkOverridesAcrossRepos(t *testing.T) {
	a, b, home := setupTwo(t)
	write(t, filepath.Join(home, "code/demo/bin/demo"), "local")
	write(t, filepath.Join(home, "code/demo/bin/shared"), "repo group")
	write(t, filepath.Join(home, "code/demo/bin/other"), "another group link")
	write(t, filepath.Join(a, ".belay/config.toml"), `
[optional.demo.links]
"~/.local/bin/demo" = "~/code/demo/bin/shared"
"~/.local/bin/other" = "~/code/demo/bin/other"

[profiles.full]
with = ["demo"]
`)
	write(t, filepath.Join(b, "bin/demo"), "repo default")
	const defaults = "[links]\n'~/.local/bin/demo' = 'bin/demo'\n[optional.extra]\n"
	base := fmt.Sprintf("repos = [%q, %q]\n", a, b)
	localConfig(t, base+"profile = 'full'\n")
	args := []string{"--home", home, "--color", "never"}
	cli := func(want int, more ...string) string {
		t.Helper()
		code, out, stderr := exec(t, append(args, more...)...)
		if code != want || stderr != "" {
			t.Fatalf("belay %v = %d, out=%q stderr=%q", more, code, out, stderr)
		}
		return out
	}
	cli(0)
	write(t, filepath.Join(b, ".belay/config.toml"), defaults)
	const override = "[links]\n'~/.local/bin/demo' = '~/code/demo/bin/demo'\n"
	// An additive run without positional names still installs local entries,
	// even over an installed repo link from a group not selected by this run.
	localConfig(t, base+override)
	out := cli(1, "-n", "--with", "all")
	if !strings.Contains(out, "~ ~/.local/bin/demo -> ~/code/demo/bin/demo") {
		t.Fatalf("both repo claims should be overridden: %s", out)
	}
	out = cli(1, "-n", "--with", "extra")
	if !strings.Contains(out, "~ ~/.local/bin/demo -> ~/code/demo/bin/demo") {
		t.Fatalf("override should replace an installed link from an unselected group: %s", out)
	}
	out = cli(1, "status")
	if !strings.Contains(out, "[optional.demo]: ~/.local/bin/demo -> ~/code/demo/bin/shared") ||
		!strings.Contains(out, "relink: ~ ~/.local/bin/demo -> ~/code/demo/bin/demo") ||
		!strings.Contains(out, "prune: - ~/.local/bin/other") {
		t.Fatalf("status should attribute old link and show convergence: %s", out)
	}
	cli(0)
	out = cli(0, "status")
	if !strings.Contains(out, "managed local [links]: ~/.local/bin/demo -> ~/code/demo/bin/demo") || strings.Contains(out, "~/.local/bin/other") {
		t.Fatalf("status after override: %s", out)
	}
	cli(0, "doctor")
	cli(0, "unlink", "demo")
	target := filepath.Join(home, ".local/bin/demo")
	if got := readFile(t, target); got != "local" {
		t.Fatalf("unlink changed the local link: %q", got)
	}
	localConfig(t, base)
	out = cli(2, "-n")
	if !strings.Contains(out, "! ~/.local/bin/demo") || !strings.Contains(out, "not managed by belay") || !strings.Contains(out, "move the symlink aside") {
		t.Fatalf("removed override should explain how to resolve the conflict: %s", out)
	}
}

func TestLocalLinkOverrideMissingAndNamedGroup(t *testing.T) {
	repo, _, home := setupTwo(t)
	write(t, filepath.Join(repo, "bin/demo"), "repo group")
	write(t, filepath.Join(repo, ".belay/config.toml"), `
[optional.demo.links]
"~/.local/bin/demo" = "bin/demo"
`)
	const override = "[links]\n'~/.local/bin/demo' = '~/missing'\n"
	localConfig(t, override)
	for _, tc := range []struct {
		args    []string
		missing bool
	}{
		{[]string{"--with", "demo"}, true},
		{[]string{"demo"}, false},
	} {
		code, out, stderr := exec(t, append([]string{"-C", repo, "--home", home}, tc.args...)...)
		if code != 0 || stderr != "" || strings.Contains(out, "? ~/.local/bin/demo (source missing: ~/missing)") != tc.missing {
			t.Fatalf("deploy %v = %d, out=%q stderr=%q", tc.args, code, out, stderr)
		}
		if _, err := os.Lstat(filepath.Join(home, ".local")); !os.IsNotExist(err) {
			t.Fatalf("shadowed group link or its parent was created: %v", err)
		}
	}
	// If the repo link is already installed, a missing local source must
	// neither repoint nor prune it on a converging run.
	localConfig(t, "")
	args := []string{"-C", repo, "--home", home}
	if code, out, stderr := exec(t, append(args, "demo")...); code != 0 || stderr != "" {
		t.Fatalf("deploy repo group = %d, out=%q stderr=%q", code, out, stderr)
	}
	localConfig(t, override)
	if code, out, stderr := exec(t, args...); code != 0 || stderr != "" || !strings.Contains(out, "? ~/.local/bin/demo (source missing: ~/missing)") {
		t.Fatalf("converge with missing override = %d, out=%q stderr=%q", code, out, stderr)
	}
	if got := readFile(t, filepath.Join(home, ".local/bin/demo")); got != "repo group" {
		t.Fatalf("missing override changed the installed link: %q", got)
	}
}

func TestUnlinkGroupPreservesIdenticalLocalOverride(t *testing.T) {
	repo, _, home := setupTwo(t)
	source := filepath.Join(home, "code/demo")
	write(t, source, "shared source")
	outside := filepath.Join(t.TempDir(), "demo")
	entries := fmt.Sprintf("'~/.demo' = '~/code/demo'\n%q = '~/code/demo'\n", outside)
	write(t, filepath.Join(repo, ".belay/config.toml"), "[optional.demo.links]\n"+entries)
	localConfig(t, "[links]\n"+entries)
	args := []string{"-C", repo, "--home", home}
	for _, cmd := range [][]string{nil, {"unlink", "demo"}, {"status"}, {"doctor"}} {
		code, out, stderr := exec(t, append(args, cmd...)...)
		if code != 0 || stderr != "" {
			t.Fatalf("belay %v = %d, out=%q stderr=%q", cmd, code, out, stderr)
		}
		if len(cmd) == 1 && cmd[0] == "status" {
			for _, target := range []string{"~/.demo", outside} {
				if strings.Count(out, "managed local [links]: "+target+" ->") != 1 {
					t.Fatalf("status should attribute %s to local [links] exactly once: %s", target, out)
				}
			}
		}
	}
	if got := readFile(t, filepath.Join(home, ".demo")); got != "shared source" {
		t.Fatalf("local link was changed: %q", got)
	}
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := exec(t, append(args, "doctor", "--no-foreign")...)
	if code != 1 || !strings.Contains(stderr, "dangling managed local [links]: ~/.demo -> ~/code/demo") {
		t.Fatalf("doctor should attribute dangling override to local [links]: %d %s", code, stderr)
	}
}

func TestFormatActionShowsLinkDestinations(t *testing.T) {
	home := filepath.Join(string(filepath.Separator), "home", "demo")
	for _, tc := range []struct {
		action                 plan.ActionType
		marker, source, detail string
	}{
		{plan.Create, "+", "/code/demo/dot-demo", ""},
		{plan.Create, "+", "", ""},
		{plan.Relink, "~", "/code/demo/dot-demo", ""},
		{plan.Replace, "~", "/code/demo/dot-demo", "directory -> link"},
		{plan.Adopt, ">", "/code/demo/dot-demo", "move target into source"},
		{plan.Backup, ">", "/code/demo/dot-demo", "back up target"},
		{plan.Render, "~", "/code/demo", "render templates"},
	} {
		a := plan.Action{Type: tc.action, Target: filepath.Join(home, ".demo"), Source: tc.source, Detail: tc.detail}
		want := tc.marker + " ~/.demo"
		if tc.source != "" && tc.action != plan.Render {
			want += " -> " + tc.source
		}
		if tc.detail != "" {
			want += " (" + tc.detail + ")"
		}
		if got := formatAction(a, home, painter{}); got != want {
			t.Errorf("format %s = %q, want %q", tc.action, got, want)
		}
	}
}
