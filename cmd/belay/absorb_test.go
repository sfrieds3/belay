package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAbsorbEdit(t *testing.T) {
	const tmpl = "a\nname = {{ .N }}\nb\nc\n{{ if .X }}\nd\n{{ end }}\n"
	const rendered = "a\nname = demo\nb\nc\n\nd\n\n"
	for _, tc := range []struct {
		name, edited, want string
	}{
		{"replace", "a\nname = demo\nB\nc\n\nd\n\n", "a\nname = {{ .N }}\nB\nc\n{{ if .X }}\nd\n{{ end }}\n"},
		{"insert", "a\nname = demo\nb\nnew\nc\n\nd\n\n", "a\nname = {{ .N }}\nb\nnew\nc\n{{ if .X }}\nd\n{{ end }}\n"},
		{"delete", "a\nname = demo\nc\n\nd\n\n", "a\nname = {{ .N }}\nc\n{{ if .X }}\nd\n{{ end }}\n"},
		{"two changes", "A\nname = demo\nb\nC\n\nd\n\n", "A\nname = {{ .N }}\nb\nC\n{{ if .X }}\nd\n{{ end }}\n"},
		{"prepend", "new\n" + rendered, "new\n" + tmpl},
		{"templated line", "a\nname = other\nb\nc\n\nd\n\n", ""},
		{"beside templated line", "a\nnew\nname = demo\nb\nc\n\nd\n\n", ""},
		{"after directive", rendered + "new\n", ""},
	} {
		got, ok := absorbEdit(tmpl, rendered, tc.edited)
		if got != tc.want || ok != (tc.want != "") {
			t.Errorf("%s: absorbEdit = %q %v, want %q", tc.name, got, ok, tc.want)
		}
	}
	if got, ok := absorbEdit("a\nb\n", "a\nb\n", "a\nb"); !ok || got != "a\nb" {
		t.Errorf("dropped final newline: absorbEdit = %q %v", got, ok)
	}
}

func TestAbsorbCommand(t *testing.T) {
	repo, home := setupCLI(t)
	source := filepath.Join(repo, "git", "dot-gitconfig.tmpl")
	const tmpl = "name = {{ .Vars.personal.name }}\n[core]\neditor = vi\n"
	write(t, source, tmpl)
	write(t, filepath.Join(repo, ".belay", "vars", "personal.toml"), "name = \"demo\"\n")
	common := []string{"-C", repo, "--home", home}
	absorb := func(extra ...string) (int, string, string) {
		return exec(t, append(append([]string{"absorb"}, common...), append(extra, "~/.gitconfig")...)...)
	}
	target := filepath.Join(home, ".gitconfig")

	// A file that was there before the first deploy is not an edit.
	write(t, target, "other\n")
	if code, _, errs := absorb(); code != 2 || !strings.Contains(errs, "not been rendered") {
		t.Fatalf("absorb before deploy = %d %q", code, errs)
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := exec(t, common...); code != 0 {
		t.Fatalf("deploy = %d %q", code, errs)
	}

	write(t, target, "name = demo\n[core]\neditor = nano\n")
	if code, out, _ := absorb("-n"); code != 1 || !strings.Contains(out, "+editor = nano") || readFile(t, source) != tmpl {
		t.Fatalf("absorb -n = %d %q", code, out)
	}
	if code, out, errs := absorb(); code != 0 || !strings.Contains(out, "+editor = nano") {
		t.Fatalf("absorb = %d %q %q", code, out, errs)
	}
	if got := readFile(t, source); got != "name = {{ .Vars.personal.name }}\n[core]\neditor = nano\n" {
		t.Fatalf("template = %q", got)
	}
	if code, out, errs := exec(t, append(common, "-n")...); code != 0 {
		t.Fatalf("-n after absorb = %d %q %q, want in sync", code, out, errs)
	}
	if code, out, _ := absorb(); code != 0 || out != "" {
		t.Fatalf("second absorb = %d %q, want nothing", code, out)
	}

	write(t, target, "name = other\n[core]\neditor = nano\n")
	if code, out, errs := absorb(); code != 2 || !strings.Contains(errs, "by hand") || !strings.Contains(out, "+name = other") {
		t.Fatalf("absorb of a templated line = %d %q %q", code, out, errs)
	}

	// A template changed since the render would be reverted.
	write(t, target, "name = demo\n[core]\neditor = ed\n")
	write(t, source, "name = {{ .Vars.personal.name }}\n[core]\neditor = nano\npager = less\n")
	if code, _, errs := absorb(); code != 2 || !strings.Contains(errs, "changed since") {
		t.Fatalf("absorb with a changed template = %d %q", code, errs)
	}
	write(t, source, "name = {{ .Vars.personal.name }}\n[core]\neditor = nano\n")

	// A real file saved over the link is absorbed too.
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	write(t, target, "name = demo\n[core]\neditor = emacs\n")
	if code, out, errs := absorb(); code != 0 || !strings.Contains(out, "--backup") {
		t.Fatalf("absorb of a replaced link = %d %q %q", code, out, errs)
	}
	if got := readFile(t, source); !strings.Contains(got, "editor = emacs") {
		t.Fatalf("template = %q", got)
	}
}
