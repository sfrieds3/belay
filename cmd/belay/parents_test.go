package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddUnderParentOnFreshRepo(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	repo, home := filepath.Join(root, "repo"), filepath.Join(root, "home")
	write(t, filepath.Join(home, ".config", "foo", "foo.conf"), "foo")
	write(t, filepath.Join(home, ".config", "unmanaged"), "keep")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if code, out, stderr := exec(t, "add", "-C", repo, "--home", home, "~/.config/foo", "foo"); code != 0 {
		t.Fatalf("add = %d (%q %q)", code, out, stderr)
	}
	if !isLink(filepath.Join(home, ".config", "foo")) || isLink(filepath.Join(home, ".config")) {
		t.Fatal("unexpected layout after add")
	}
	if readFile(t, filepath.Join(home, ".config", "unmanaged")) != "keep" {
		t.Fatal("unmanaged file changed")
	}
	if code, out, _ := exec(t, "-C", repo, "--home", home, "-n"); code != 0 {
		t.Fatalf("check after add = %d (%q)", code, out)
	}
}

// Adding a listed directory itself moves its entries and keeps it real.
func TestAddListedDirKeepsItReal(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	repo, home := filepath.Join(root, "repo"), filepath.Join(root, "home")
	write(t, filepath.Join(home, ".ssh", "config"), "cfg")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if code, out, stderr := exec(t, "add", "-C", repo, "--home", home, "~/.ssh", "ssh"); code != 0 {
		t.Fatalf("add = %d (%q %q)", code, out, stderr)
	}
	if isLink(filepath.Join(home, ".ssh")) || !isLink(filepath.Join(home, ".ssh", "config")) {
		t.Fatal("unexpected layout after add")
	}
	if readFile(t, filepath.Join(repo, "ssh", "dot-ssh", "config")) != "cfg" {
		t.Fatal("file not moved")
	}
}

func TestStatusAndDoctorOnWholeParentLink(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	repo, home := filepath.Join(root, "repo"), filepath.Join(root, "home")
	write(t, filepath.Join(repo, "demo", "dot-config", "demo", "x"), "x")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(repo, "demo", "dot-config"), filepath.Join(home, ".config")); err != nil {
		t.Fatal(err)
	}
	common := []string{"-C", repo, "--home", home}
	code, out, stderr := exec(t, append([]string{"status"}, common...)...)
	if code != 1 || !strings.Contains(out, "~ ~/.config (folded directory -> files)") {
		t.Fatalf("status = %d %q %q", code, out, stderr)
	}
	if code, out, stderr := exec(t, append([]string{"doctor"}, common...)...); code != 0 {
		t.Fatalf("doctor = %d %q %q", code, out, stderr)
	}
	if code, out, stderr := exec(t, common...); code != 0 {
		t.Fatalf("deploy = %d %q %q", code, out, stderr)
	}
	for _, sub := range []string{"status", "doctor"} {
		if code, out, stderr := exec(t, append([]string{sub}, common...)...); code != 0 {
			t.Fatalf("%s after migrate = %d %q %q", sub, code, out, stderr)
		}
	}
}
