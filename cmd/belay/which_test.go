package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func checkWhich(t *testing.T, wantCode int, args, want, absent []string) {
	t.Helper()
	code, out, stderr := exec(t, args...)
	if code != wantCode || stderr != "" {
		t.Fatalf("%v: exit %d, want %d; stdout=%q stderr=%q", args, code, wantCode, out, stderr)
	}
	for _, text := range want {
		if !strings.Contains(out, text) {
			t.Errorf("output missing %q: %s", text, out)
		}
	}
	for _, text := range absent {
		if strings.Contains(out, text) {
			t.Errorf("output unexpectedly contains %q: %s", text, out)
		}
	}
}

func TestWhichReportsTheOwningPackage(t *testing.T) {
	repo, home := setupCLI(t)
	common := []string{"which", "-C", repo, "--home", home}
	if code, _, stderr := exec(t, "-C", repo, "--home", home); code != 0 {
		t.Fatalf("deploy = %d: %s", code, stderr)
	}
	checkWhich(t, 0, append(common, "~/.config/git"), []string{
		"managed " + repo + " [git]: ~/.config/git -> " + filepath.Join(repo, "git", "dot-config", "git"),
	}, nil)
	// A path below a linked directory reports that directory and the source
	// the path resolves to.
	checkWhich(t, 0, append(common, "~/.config/nvim/init.lua"), []string{
		"managed " + repo + " [nvim]: ~/.config/nvim -> " + filepath.Join(repo, "nvim", "dot-config", "nvim", "init.lua"),
	}, []string{"~/.config/nvim/init.lua ->"})
}

func TestWhichAnswersFromTheFullLayout(t *testing.T) {
	repo, home := setupCLI(t)
	common := []string{"which", "-C", repo, "--home", home}
	// Nothing is deployed, and the optional group is not selected, but the
	// layout still owns the package's paths.
	checkWhich(t, 0, append(common, "~/.config/mine"), []string{
		"[mine]: ~/.config/mine -> " + filepath.Join(repo, "personal", "mine", "dot-config", "mine"),
	}, nil)
}

func TestWhichReportsForeignAndUnmanaged(t *testing.T) {
	repo, home := setupCLI(t)
	common := []string{"which", "-C", repo, "--home", home}
	if err := os.Mkdir(filepath.Join(home, ".config"), 0o755); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(home, ".config", "foreign")); err != nil {
		t.Fatal(err)
	}
	checkWhich(t, 1, append(common, "~/.config/foreign"), []string{"foreign: ~/.config/foreign -> " + outside}, nil)
	write(t, filepath.Join(home, "notes.txt"), "notes")
	checkWhich(t, 1, append(common, "~/notes.txt"), []string{"unmanaged: ~/notes.txt"}, []string{"managed "})
}

func TestWhichAcceptsARelativePath(t *testing.T) {
	repo, home := setupCLI(t)
	if code, _, stderr := exec(t, "-C", repo, "--home", home); code != 0 {
		t.Fatalf("deploy = %d: %s", code, stderr)
	}
	t.Chdir(home)
	checkWhich(t, 0, []string{"which", "-C", repo, "--home", home, ".config/git"}, []string{
		"managed " + repo + " [git]: ~/.config/git -> ",
	}, nil)
}

func TestWhichNeedsExactlyOnePath(t *testing.T) {
	repo, home := setupCLI(t)
	for _, args := range [][]string{
		{"which", "-C", repo, "--home", home},
		{"which", "-C", repo, "--home", home, "one", "two"},
	} {
		code, _, stderr := exec(t, args...)
		if code != 2 || !strings.Contains(stderr, "which takes exactly one PATH") {
			t.Fatalf("%v: exit %d, stderr=%q", args, code, stderr)
		}
	}
}
