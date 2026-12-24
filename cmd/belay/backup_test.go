package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackupFilePreviewAndApply(t *testing.T) {
	repo, home := setupCLI(t)
	source, target := filepath.Join(repo, "demo", "dot-demo"), filepath.Join(home, ".demo")
	write(t, source, "repo")
	write(t, target, "home")
	write(t, target+".belay-bak", "earlier backup")
	common := []string{"-C", repo, "--home", home, "--backup"}
	code, out, stderr := exec(t, append(common, "-n", "demo")...)
	if code != 1 || !strings.Contains(out, "~/.demo.belay-bak.1") {
		t.Fatalf("dry run: %d, %q, %q", code, out, stderr)
	}
	backup := target + ".belay-bak.1"
	code, out, stderr = exec(t, append(common, "-n", "--json", "demo")...)
	report := decodeReport(t, 1, code, out, stderr)
	if len(report.Actions) != 1 || report.Actions[0].Type != "backup" || report.Actions[0].Source != source || report.Actions[0].Backup != backup || report.Summary.Changes != 1 {
		t.Fatalf("unexpected preview: %s", out)
	}
	if _, err := os.Lstat(backup); !os.IsNotExist(err) || readFile(t, target) != "home" {
		t.Fatalf("preview moved target: %v", err)
	}
	code, out, stderr = exec(t, append(common, "--json", "demo")...)
	report = decodeReport(t, 0, code, out, stderr)
	if report.Summary.Applied != 1 || readFile(t, target) != "repo" || readFile(t, backup) != "home" || readFile(t, target+".belay-bak") != "earlier backup" {
		t.Fatalf("backup failed: %s", out)
	}
	if _, err := os.Readlink(target); err != nil {
		t.Fatalf("target not linked: %v", err)
	}
	code, out, stderr = exec(t, append(common, "-n", "demo")...)
	if code != 0 {
		t.Fatalf("second run: %d, %q, %q", code, out, stderr)
	}
}

func TestBackupRejectsAdopt(t *testing.T) {
	for _, cmd := range [][]string{nil, {"diff"}} {
		code, _, stderr := exec(t, append(cmd, "--adopt", "--backup")...)
		if code != 2 || !strings.Contains(stderr, "mutually exclusive") {
			t.Fatalf("%v: exit %d, stderr %q", cmd, code, stderr)
		}
	}
}

func TestBackupDirectoryAndForeignSymlinks(t *testing.T) {
	for _, kind := range []string{"directory", "package foreign link", "config foreign link"} {
		t.Run(kind, func(t *testing.T) {
			repo, home := setupCLI(t)
			target := filepath.Join(home, ".demo")
			source := filepath.Join(repo, "demo", "dot-demo")
			args := []string{"-C", repo, "--home", home, "--backup"}
			if kind == "config foreign link" {
				source = filepath.Join(repo, "assets", "settings")
				write(t, filepath.Join(repo, ".belay", "config.toml"), "[links]\n\"~/.demo\" = \"assets/settings\"\n")
			} else {
				args = append(args, "demo")
			}
			write(t, source, "repo")
			if kind == "directory" {
				write(t, filepath.Join(target, "sub", "keep"), "home")
			} else if err := os.Symlink("dangling-relative", target); err != nil {
				t.Fatal(err)
			}
			code, out, stderr := exec(t, args...)
			if code != 0 || !strings.Contains(out, "move aside to ~/.demo.belay-bak") || readFile(t, target) != "repo" {
				t.Fatalf("apply: %d, %q, %q", code, out, stderr)
			}
			backup := target + ".belay-bak"
			if kind == "directory" {
				if got := readFile(t, filepath.Join(backup, "sub", "keep")); got != "home" {
					t.Fatalf("backed-up directory content = %q", got)
				}
			} else if dest, err := os.Readlink(backup); err != nil || dest != "dangling-relative" {
				t.Fatalf("backup link = %q, %v", dest, err)
			}
		})
	}
}

func TestBackupLeavesOtherConflictsAndMissingSourcesAlone(t *testing.T) {
	repo, home := setupCLI(t)
	write(t, filepath.Join(repo, ".belay", "config.toml"), "[links]\n\"~/.missing\" = \"assets/absent\"\n")
	write(t, filepath.Join(home, ".config"), "required parent")
	write(t, filepath.Join(home, ".missing"), "existing target")
	code, out, stderr := exec(t, "-C", repo, "--home", home, "--backup", "--json")
	report := decodeReport(t, 2, code, out, stderr)
	if len(report.Actions) != 2 || report.Actions[0].Type != "conflict" || report.Actions[1].Type != "missing" {
		t.Fatalf("unexpected plan: %s", out)
	}
	for name, content := range map[string]string{".config": "required parent", ".missing": "existing target"} {
		path := filepath.Join(home, name)
		if _, err := os.Lstat(path + ".belay-bak"); !os.IsNotExist(err) || readFile(t, path) != content {
			t.Fatalf("moved %s: %v", name, err)
		}
	}
}

func TestBackupTemplateAndReservedName(t *testing.T) {
	repo, home := setupCLI(t)
	write(t, filepath.Join(repo, "demo", "dot-demo.tmpl"), "generated")
	write(t, filepath.Join(repo, "demo", "dot-demo.belay-bak"), "reserved")
	target := filepath.Join(home, ".demo")
	write(t, target, "home")
	code, out, stderr := exec(t, "diff", "-C", repo, "--home", home, "--backup", "demo")
	if code != 0 || !strings.Contains(out, "move aside to ~/.demo.belay-bak.1") {
		t.Fatalf("diff: %d, %q, %q", code, out, stderr)
	}
	code, out, stderr = exec(t, "-C", repo, "--home", home, "--backup", "demo")
	if code != 0 || readFile(t, target) != "generated" || readFile(t, target+".belay-bak") != "reserved" || readFile(t, target+".belay-bak.1") != "home" {
		t.Fatalf("apply: %d, %q, %q", code, out, stderr)
	}
}
