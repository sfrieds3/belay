package plan_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"strings"
	"testing"

	"github.com/sfrieds3/belay/internal/apply"
)

func adoptGitFixture(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=Demo", "-c", "user.email=demo@example.com", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}, args...)...)
	cmd.Dir = dir
	cmd.Env = []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "GIT_") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
}

func commitAdoptFixture(t *testing.T, repo string) {
	t.Helper()
	adoptGitFixture(t, repo, "init", "-q")
	adoptGitFixture(t, repo, "add", "--all")
	adoptGitFixture(t, repo, "commit", "-qm", "Demo fixture")
}

func TestAdoptGitStates(t *testing.T) {
	for _, tc := range []struct {
		name, repoCopy, homeCopy string
		prepare                  func(t *testing.T, repo, source string)
		adopt                    bool
	}{
		{"no git repo", "repo", "home", nil, false},
		{"identical without Git", "same", "same", func(t *testing.T, _, _ string) { t.Setenv("PATH", t.TempDir()) }, true},
		{"differing without Git", "repo", "home", func(t *testing.T, repo, _ string) {
			commitAdoptFixture(t, repo)
			t.Setenv("PATH", t.TempDir())
		}, false},
		{"untracked", "repo", "home", func(t *testing.T, repo, source string) {
			adoptGitFixture(t, repo, "init", "-q")
			adoptGitFixture(t, repo, "commit", "--allow-empty", "-qm", "Demo fixture")
		}, false},
		{"ignored", "repo", "home", func(t *testing.T, repo, source string) {
			write(t, filepath.Join(repo, ".gitignore"), filepath.Base(source)+"\n")
			commitAdoptFixture(t, repo)
		}, false},
		{"unstaged", "repo", "home", func(t *testing.T, repo, source string) {
			commitAdoptFixture(t, repo)
			write(t, source, "edit")
		}, false},
		{"staged with HEAD bytes in worktree", "repo", "home", func(t *testing.T, repo, source string) {
			commitAdoptFixture(t, repo)
			write(t, source, "edit")
			adoptGitFixture(t, repo, "add", "--all")
			write(t, source, "repo")
		}, false},
		{"assume unchanged", "repo", "home", func(t *testing.T, repo, source string) {
			commitAdoptFixture(t, repo)
			adoptGitFixture(t, filepath.Dir(source), "update-index", "--assume-unchanged", "--", filepath.Base(source))
			write(t, source, "edit")
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, home := setup(t)
			source := filepath.Join(repo, "pkg", "dot-demo")
			write(t, source, tc.repoCopy)
			write(t, filepath.Join(home, ".demo"), tc.homeCopy)
			if tc.prepare != nil {
				tc.prepare(t, repo, source)
			}
			p := build(t, repo, home, "", adoptOpt)
			if tc.adopt {
				want(t, names(p, home), []string{"adopt ~/.demo"})
				run(t, p, repo)
			} else if !p.HasConflicts() || !strings.Contains(p.Actions[0].Detail, "dot-demo") {
				t.Fatalf("expected conflict naming repo file, got %+v", p.Actions)
			}
		})
	}
}

func TestAdoptGitDiscovery(t *testing.T) {
	for _, kind := range []string{"subdirectory", "submodule"} {
		t.Run(kind, func(t *testing.T) {
			outer, home := setup(t)
			repo := filepath.Join(outer, "dotfiles")
			name := filepath.Join("pkg", "dot-demo", "- file with spaces")
			if kind == "submodule" {
				upstream := t.TempDir()
				write(t, filepath.Join(upstream, name), "repo")
				commitAdoptFixture(t, upstream)
				adoptGitFixture(t, outer, "init", "-q")
				adoptGitFixture(t, outer, "-c", "protocol.file.allow=always", "submodule", "add", upstream, "dotfiles")
			} else {
				write(t, filepath.Join(repo, name), "repo")
				commitAdoptFixture(t, outer)
			}
			target := filepath.Join(home, ".demo", filepath.Base(name))
			write(t, target, "home")
			alias := filepath.Join(t.TempDir(), "repo-alias")
			symlink(t, repo, alias)
			for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY"} {
				t.Setenv(key, filepath.Join(outer, "wrong"))
			}
			p := build(t, alias, home, "", adoptOpt)
			want(t, names(p, home), []string{"adopt ~/.demo"})
			run(t, p, alias)
			if data, err := os.ReadFile(filepath.Join(repo, name)); err != nil || string(data) != "home" {
				t.Fatalf("repo copy = %q, %v", data, err)
			}
		})
	}
}

func TestAdoptMergeChecksLaterCollisionAndStalePlan(t *testing.T) {
	repo, home := setup(t)
	source, target := filepath.Join(repo, "pkg", "dot-demo"), filepath.Join(home, ".demo")
	write(t, filepath.Join(source, "sub", "z"), "repo")
	commitAdoptFixture(t, repo)
	write(t, filepath.Join(target, "a"), "new")
	write(t, filepath.Join(target, "sub", "z"), "home")
	p := build(t, repo, home, "", adoptOpt)
	want(t, names(p, home), []string{"adopt ~/.demo"})

	write(t, filepath.Join(source, "sub", "z"), "edit")
	stale := apply.Run(p, []string{repo})
	if len(stale.Errors) != 1 || stale.Applied != 0 {
		t.Fatalf("stale plan did not refuse adoption: %+v", stale)
	}
	p = build(t, repo, home, "", adoptOpt)
	want(t, names(p, home), []string{"conflict ~/.demo"})
	if !strings.Contains(p.Actions[0].Detail, filepath.Join("sub", "z")) {
		t.Fatalf("conflict did not name the collision: %+v", p.Actions)
	}
	if _, err := os.Stat(filepath.Join(source, "a")); !os.IsNotExist(err) {
		t.Fatalf("earlier entry moved before refusal: %v", err)
	}
}

func TestAdoptAlternateChecksWinningSource(t *testing.T) {
	repo, home := setup(t)
	base := filepath.Join(repo, "pkg", "dot-demo")
	write(t, base, "plain")
	commitAdoptFixture(t, repo)
	alternate := base + "##os." + runtime.GOOS
	write(t, alternate, "alternate")
	write(t, filepath.Join(home, ".demo"), "home")
	p := build(t, repo, home, "", adoptOpt)
	want(t, names(p, home), []string{"conflict ~/.demo"})
	if !strings.Contains(p.Actions[0].Detail, filepath.Base(alternate)) {
		t.Fatalf("conflict did not name the alternate: %+v", p.Actions)
	}
}

func TestAdoptForeignRepoLinkCannotOverwriteUncommittedFile(t *testing.T) {
	repo, home := setup(t)
	source := filepath.Join(repo, "demo", "dot-demo", "item")
	target := filepath.Join(home, ".demo", "item")
	doc := filepath.Join(repo, "docs", "intro")
	write(t, doc, "not deployed")
	write(t, source, "committed")
	commitAdoptFixture(t, repo)
	write(t, source, "uncommitted")
	write(t, filepath.Join(home, ".demo", "extra"), "home only")
	stale := build(t, repo, home, "", adoptOpt)
	want(t, names(stale, home), []string{"adopt ~/.demo"})

	// A link to repo docs is foreign even though it points inside the repo.
	symlink(t, doc, target)
	before := readlink(t, target)
	p := build(t, repo, home, "", adoptOpt)
	want(t, names(p, home), []string{"conflict ~/.demo"})
	const reason = "not clean and committed"
	if !strings.Contains(p.Actions[0].Detail, reason) {
		t.Fatalf("conflict did not identify the uncommitted file: %+v", p.Actions)
	}
	if r := apply.Run(stale, []string{repo}); r.Applied != 0 || len(r.Errors) != 1 || !strings.Contains(r.Errors[0].Error(), reason) {
		t.Fatalf("stale plan did not refuse to overwrite the repo file: %+v", r)
	}
	if data, err := os.ReadFile(source); err != nil || string(data) != "uncommitted" {
		t.Fatalf("uncommitted file changed: %q, %v", data, err)
	}
	if got := readlink(t, target); got != before {
		t.Fatalf("home link changed: %q", got)
	}
}
