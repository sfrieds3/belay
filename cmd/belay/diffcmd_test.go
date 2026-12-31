package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/sfrieds3/belay/internal/plan"
)

func treeString(tree contentTree) string {
	rels := make([]string, 0, len(tree))
	for rel := range tree {
		rels = append(rels, rel)
	}
	sort.Strings(rels)
	var b strings.Builder
	for _, rel := range rels {
		b.WriteString(rel + "=" + string(tree[rel]) + ";")
	}
	return b.String()
}

func TestTreeDiff(t *testing.T) {
	old := contentTree{"same": []byte("x\n"), "gone": []byte("old\n"), "change": []byte("one\n")}
	new := contentTree{"same": []byte("x\n"), "add": []byte("new\n"), "change": []byte("two\n")}
	got := treeDiff("/home/demo/target", "/home/demo", old, new, nil)

	for _, want := range []string{
		"--- ~/target/change\n+++ ~/target/change\n",
		"-one\n",
		"+two\n",
		"--- ~/target/gone\n+++ ~/target/gone\n",
		"-old\n",
		"--- ~/target/add\n+++ ~/target/add\n",
		"+new\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("treeDiff missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "same") {
		t.Errorf("treeDiff included unchanged file:\n%s", got)
	}
}

func TestActionContents(t *testing.T) {
	root := t.TempDir()
	target, source := filepath.Join(root, "target"), filepath.Join(root, "source")
	write(t, filepath.Join(target, "a"), "target-a")
	write(t, filepath.Join(target, "b"), "target-b")
	write(t, filepath.Join(source, "a"), "source-a")
	write(t, filepath.Join(source, "c"), "source-c")

	old, new, ok, err := actionContents(plan.Action{Type: plan.Adopt, Target: target, Source: source})
	if err != nil || !ok {
		t.Fatalf("adopt contents = %v %v", ok, err)
	}
	// The target wins on a collision, and source-only files appear.
	if treeString(old) != "a=target-a;b=target-b;" {
		t.Errorf("adopt old = %s", treeString(old))
	}
	if treeString(new) != "a=target-a;b=target-b;c=source-c;" {
		t.Errorf("adopt new = %s", treeString(new))
	}

	old, new, ok, err = actionContents(plan.Action{Type: plan.Replace, Target: target, Source: source})
	if err != nil || !ok {
		t.Fatalf("replace contents = %v %v", ok, err)
	}
	if treeString(old) != "a=target-a;b=target-b;" || treeString(new) != "a=source-a;c=source-c;" {
		t.Errorf("replace = %s -> %s", treeString(old), treeString(new))
	}

	if _, _, ok, err = actionContents(plan.Action{Type: plan.Relink, Target: target, Source: filepath.Join(root, "missing")}); err != nil || ok {
		t.Errorf("relink to a missing source = %v %v, want skipped", ok, err)
	}
}

func TestDiffCommand(t *testing.T) {
	repo, home := setupCLI(t)
	common := []string{"-C", repo, "--home", home}
	write(t, filepath.Join(repo, "git", "dot-gitconfig.tmpl"), "one\n")

	// Before applying, the render action is diffed against nothing and the
	// command writes nothing.
	code, out, errs := exec(t, append([]string{"diff"}, common...)...)
	if code != 0 {
		t.Fatalf("diff = %d %q %q", code, out, errs)
	}
	if !strings.Contains(out, "+one") {
		t.Fatalf("diff before apply missing the rendered addition:\n%s", out)
	}
	if _, err := os.Lstat(filepath.Join(repo, "git", ".belay", "generated")); !os.IsNotExist(err) {
		t.Fatalf("diff wrote the generated directory: %v", err)
	}

	if code, _, errs := exec(t, common...); code != 0 {
		t.Fatalf("deploy = %d %q", code, errs)
	}

	// A changed template shows as a content diff and leaves the generated
	// file alone.
	write(t, filepath.Join(repo, "git", "dot-gitconfig.tmpl"), "two\n")
	code, out, errs = exec(t, append([]string{"diff"}, common...)...)
	if code != 0 {
		t.Fatalf("diff after change = %d %q %q", code, out, errs)
	}
	for _, want := range []string{"render ", "-one", "+two"} {
		if !strings.Contains(out, want) {
			t.Errorf("diff output missing %q:\n%s", want, out)
		}
	}
	if data, err := os.ReadFile(filepath.Join(repo, "git", ".belay", "generated", "dot-gitconfig")); err != nil || string(data) != "one\n" {
		t.Fatalf("diff changed the generated file: %q %v", data, err)
	}

	// A link pointing at another managed source is a relink; its old and new
	// contents are both diffed.
	target := filepath.Join(home, ".config", "nvim")
	other := filepath.Join(repo, "git", "dot-config", "git")
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, target); err != nil {
		t.Fatal(err)
	}
	code, out, _ = exec(t, append([]string{"diff"}, common...)...)
	if code != 0 {
		t.Fatalf("relink diff = %d", code)
	}
	for _, want := range []string{"relink ", "-git", "+vim"} {
		if !strings.Contains(out, want) {
			t.Errorf("relink diff missing %q:\n%s", want, out)
		}
	}
}

func TestQuietDiffReportsTemplateError(t *testing.T) {
	repo, home := setupCLI(t)
	args := []string{"diff", "--quiet", "-C", repo, "--home", home}
	write(t, filepath.Join(repo, "git", "dot-broken.tmpl"), "{{ .Vars.nope.value }}\n")

	code, out, errs := exec(t, args...)
	if code != 2 || out != "" || !strings.Contains(errs, "dot-broken.tmpl") || !strings.Contains(errs, "nope") {
		t.Fatalf("quiet diff with only a render error = %d %q %q", code, out, errs)
	}

	write(t, filepath.Join(repo, "nvim", "dot-demo.tmpl"), "unrelated output\n")
	code, out, errs = exec(t, args...)
	if code != 2 || !strings.Contains(out, "+unrelated output") || !strings.Contains(errs, "dot-broken.tmpl") {
		t.Fatalf("quiet diff with an unrelated change = %d %q %q", code, out, errs)
	}
}
