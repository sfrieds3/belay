package main

import (
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sfrieds3/belay/internal/digest"
)

type templateRepo struct {
	t                 *testing.T
	repo, home        string
	tmpl, gen, ignore string
}

func setupTemplate(t *testing.T) templateRepo {
	t.Helper()
	repo, home := setupCLI(t)
	r := templateRepo{
		t: t, repo: repo, home: home,
		tmpl:   filepath.Join(repo, "git", "dot-gitconfig.tmpl"),
		gen:    filepath.Join(repo, "git", ".belay", "generated", "dot-gitconfig"),
		ignore: filepath.Join(repo, "git", ".belay", ".gitignore"),
	}
	write(t, r.tmpl, "name = one\n")
	return r
}

func (r templateRepo) run(args ...string) (int, string) {
	r.t.Helper()
	code, out, errs := exec(r.t, append(args, "-C", r.repo, "--home", r.home)...)
	return code, out + errs
}

func (r templateRepo) ok(args ...string) {
	r.t.Helper()
	if code, out := r.run(args...); code != 0 {
		r.t.Fatalf("belay %v = %d\n%s", args, code, out)
	}
}

func (r templateRepo) content(path, want string) {
	r.t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		r.t.Fatalf("%s = %q, %v; want %q", path, got, err, want)
	}
}

func needDigests(t *testing.T) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "probe")
	write(t, path, "x")
	if err := digest.Record(path, []byte("x"), 0o644); err != nil {
		t.Skipf("extended attributes unavailable: %v", err)
	}
}

// replaceByRename writes path the way most tools do, dropping its attributes.
func replaceByRename(t *testing.T, path, content string) {
	t.Helper()
	write(t, path+".new", content)
	if err := os.Rename(path+".new", path); err != nil {
		t.Fatal(err)
	}
}

func TestEditedGeneratedFileConflicts(t *testing.T) {
	needDigests(t)
	edits := map[string]func(*testing.T, string, string){
		"in place":  write,
		"by rename": replaceByRename,
	}
	for name, edit := range edits {
		t.Run(name, func(t *testing.T) {
			r := setupTemplate(t)
			other := filepath.Join(r.repo, "app", "dot-apprc.tmpl")
			write(t, other, "v1\n")
			r.ok()
			edit(t, filepath.Join(r.home, ".gitconfig"), "name = mine\n")
			if name == "by rename" {
				// The rename replaced the home link, not the generated file.
				os.Remove(filepath.Join(r.home, ".gitconfig"))
				r.ok()
				edit(t, r.gen, "name = mine\n")
			}
			write(t, r.tmpl, "name = two\n")
			write(t, other, "v2\n")

			for _, args := range [][]string{{"-n"}, {"status"}, {"diff"}, {}, {"--json"}} {
				code, out := r.run(args...)
				if code != 2 || !strings.Contains(out, r.tmpl) || !strings.Contains(out, "delete "+r.gen) {
					t.Fatalf("belay %v = %d\n%s", args, code, out)
				}
				r.content(r.gen, "name = mine\n")
			}
			r.content(filepath.Join(r.home, ".apprc"), "v2\n")
			r.content(filepath.Join(r.home, ".gitconfig"), "name = mine\n")

			if err := os.Remove(r.gen); err != nil {
				t.Fatal(err)
			}
			r.ok()
			r.content(filepath.Join(r.home, ".gitconfig"), "name = two\n")
		})
	}
}

func TestEditMatchingNewRenderIsNotAConflict(t *testing.T) {
	needDigests(t)
	r := setupTemplate(t)
	r.ok()
	replaceByRename(t, r.gen, "name = two\n")
	write(t, r.tmpl, "name = two\n")
	r.ok()
	write(t, r.tmpl, "name = three\n")
	r.ok()
	r.content(r.gen, "name = three\n")
}

func TestReadOnlyTemplate(t *testing.T) {
	needDigests(t)
	r := setupTemplate(t)
	if err := os.Chmod(r.tmpl, 0o444); err != nil {
		t.Fatal(err)
	}
	r.ok()
	if !digest.Matches(r.gen, []byte("name = one\n")) {
		t.Fatal("no digest recorded on a read-only file")
	}
	if info, err := os.Stat(r.gen); err != nil || info.Mode().Perm() != 0o444 {
		t.Fatalf("mode = %v, %v", info.Mode(), err)
	}
}

// A generated directory from an older version has no marks: it is re-rendered
// as before, and only an applying run starts tracking it.
func TestUntrackedGeneratedDirectory(t *testing.T) {
	needDigests(t)
	r := setupTemplate(t)
	dir := filepath.Dir(r.gen)
	write(t, r.gen, "name = old\n")
	write(t, r.ignore, "generated/\n")
	r.ok()
	r.content(r.gen, "name = one\n")

	digest.Track(dir, false)
	for _, args := range [][]string{{"-n"}, {"status"}, {"diff"}, {"doctor"}, {"render", "git"}} {
		r.run(args...)
		if digest.Tracks(dir) {
			t.Fatalf("belay %v marked the directory", args)
		}
	}
	// Already in sync: nothing to report, but the run starts tracking.
	r.ok("-n")
	r.ok()
	if !digest.Tracks(dir) {
		t.Fatal("in-sync directory not marked")
	}
	write(t, r.gen, "name = mine\n")
	if code, out := r.run(); code != 2 {
		t.Fatalf("edit after upgrade = %d\n%s", code, out)
	}
}

func TestRemovedTemplateKeepsEditedOutput(t *testing.T) {
	needDigests(t)
	for name, edit := range map[string]func(*testing.T, string, string){"in place": write, "by rename": replaceByRename} {
		t.Run(name, func(t *testing.T) {
			r := setupTemplate(t)
			write(t, filepath.Join(r.repo, "git", "dot-other"), "x")
			r.ok()
			write(t, filepath.Join(filepath.Dir(r.gen), ".DS_Store"), "junk")
			edit(t, r.gen, "name = mine\n")
			if err := os.Remove(r.tmpl); err != nil {
				t.Fatal(err)
			}
			if code, out := r.run(); code != 2 || !strings.Contains(out, "template is gone") || strings.Contains(out, ".DS_Store") {
				t.Fatalf("belay = %d\n%s", code, out)
			}
			r.content(filepath.Join(r.home, ".gitconfig"), "name = mine\n")
		})
	}

	r := setupTemplate(t)
	write(t, filepath.Join(r.repo, "git", "dot-other"), "x")
	r.ok()
	if err := os.Remove(r.tmpl); err != nil {
		t.Fatal(err)
	}
	r.ok()
	if _, err := os.Lstat(r.gen); !os.IsNotExist(err) {
		t.Fatalf("unedited output not removed: %v", err)
	}
}

func TestGeneratedIgnoreRule(t *testing.T) {
	cases := map[string]struct{ before, after string }{
		"appended":         {"# mine\n*.bak\n", "# mine\n*.bak\ngenerated/\n"},
		"no final newline": {"*.bak", "*.bak\ngenerated/\n"},
		"empty":            {"", "generated/\n"},
		"negated later":    {"generated/\n!generated/\n", "generated/\n!generated/\ngenerated/\n"},
		"negate all":       {"/generated\n!*\n", "/generated\n!*\ngenerated/\n"},
		"already there":    {"!keep\r\n/generated/\r\n", "!keep\r\n/generated/\r\n"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := setupTemplate(t)
			write(t, r.ignore, c.before)
			r.ok()
			r.content(r.ignore, c.after)
			r.ok("-n")
		})
	}
}

// An up-to-date directory still gains a missing rule.
func TestGeneratedIgnoreRuleRestored(t *testing.T) {
	r := setupTemplate(t)
	r.ok()
	write(t, r.ignore, "*.bak\n")
	if code, out := r.run("-n"); code != 1 || !strings.Contains(out, "ignore rule") {
		t.Fatalf("-n = %d\n%s", code, out)
	}
	r.content(r.ignore, "*.bak\n")
	r.ok()
	r.content(r.ignore, "*.bak\ngenerated/\n")
}

func TestGeneratedIgnoreSymlink(t *testing.T) {
	r := setupTemplate(t)
	shared := filepath.Join(r.repo, "shared-ignore")
	write(t, shared, "*.bak\n")
	if err := os.MkdirAll(filepath.Dir(r.ignore), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(shared, r.ignore); err != nil {
		t.Fatal(err)
	}
	if code, out := r.run(); code != 2 || !strings.Contains(out, "not a regular file") {
		t.Fatalf("belay = %d\n%s", code, out)
	}
	r.content(shared, "*.bak\n")
	if _, err := os.Lstat(r.gen); !os.IsNotExist(err) {
		t.Fatalf("rendered unignored: %v", err)
	}
}

func TestGeneratedOutputTrackedByGit(t *testing.T) {
	git, err := osexec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	r := setupTemplate(t)
	r.ok() // no repository is fine
	gitRun := func(args ...string) {
		t.Helper()
		out, err := osexec.Command(git, append([]string{"-C", r.repo}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	gitRun("init", "-q")
	write(t, r.tmpl, "name = two\n")
	r.ok() // untracked is fine
	gitRun("add", "-f", r.gen)
	write(t, r.tmpl, "name = three\n")
	if code, out := r.run(); code != 2 || !strings.Contains(out, "git tracks generated output") {
		t.Fatalf("belay = %d\n%s", code, out)
	}
	r.content(r.gen, "name = two\n")

	t.Run("git missing", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		r.ok()
		r.content(r.gen, "name = three\n")
	})
}
