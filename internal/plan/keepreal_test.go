package plan_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sfrieds3/belay/internal/plan"
)

func keepRealFixture(t *testing.T, files map[string]string) (string, string) {
	t.Helper()
	repo, home := t.TempDir(), t.TempDir()
	for name, body := range files {
		path := filepath.Join(repo, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return repo, home
}

func planActions(t *testing.T, opts plan.Options) map[string]plan.ActionType {
	t.Helper()
	p, err := plan.Build(opts)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]plan.ActionType{}
	for _, a := range p.Actions {
		rel, err := filepath.Rel(opts.Home, a.Target)
		if err != nil {
			t.Fatal(err)
		}
		got[filepath.ToSlash(rel)] = a.Type
	}
	return got
}

func TestRealDirectoryIsKeptWhenEveryFileCanBeLinked(t *testing.T) {
	repo, home := keepRealFixture(t, map[string]string{
		"demo/dot-demo/one":       "1",
		"demo/dot-demo/sub/two":   "2",
		"demo/dot-demo/clash/new": "3",
	})
	if err := os.MkdirAll(filepath.Join(home, ".demo/clash"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".demo/clash/state"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".demo/state"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := planActions(t, plan.Options{Home: home, Converge: true, Repos: []plan.RepoSpec{{Root: repo}}})
	want := map[string]plan.ActionType{".demo/one": plan.Create, ".demo/sub": plan.Create, ".demo/clash/new": plan.Create}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for target, action := range want {
		if got[target] != action {
			t.Errorf("%s: got %q, want %q", target, got[target], action)
		}
	}
}

func TestRealDirectoryStaysAConflictWhenAFileIsInTheWay(t *testing.T) {
	repo, home := keepRealFixture(t, map[string]string{"demo/dot-demo/one": "1", "demo/dot-demo/two": "2"})
	if err := os.MkdirAll(filepath.Join(home, ".demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".demo/two"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := planActions(t, plan.Options{Home: home, Converge: true, Repos: []plan.RepoSpec{{Root: repo}}})
	if len(got) != 1 || got[".demo"] != plan.Conflict {
		t.Fatalf("got %v, want only a conflict at .demo", got)
	}
}

func TestLeftOutReposStillShapeTheLayout(t *testing.T) {
	first, home := keepRealFixture(t, map[string]string{"demo/dot-demo/one": "1"})
	second, _ := keepRealFixture(t, map[string]string{"demo/dot-demo/two": "2"})
	got := planActions(t, plan.Options{
		Home: home, Converge: true,
		Repos:   []plan.RepoSpec{{Root: first}},
		Folding: []plan.RepoSpec{{Root: second}},
	})
	if got[".demo"] != plan.Create || got[".demo/one"] != plan.Create || len(got) != 2 {
		t.Fatalf("got %v, want a real .demo holding only the first repo's file", got)
	}
}
