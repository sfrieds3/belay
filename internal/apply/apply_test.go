package apply

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sfrieds3/belay/internal/plan"
)

// Build the run's ownership index, then substitute the actions under test.
func runActions(t *testing.T, actions []plan.Action, roots []string) Result {
	t.Helper()
	p := &plan.Plan{}
	if len(roots) > 0 {
		repos := make([]plan.RepoSpec, 0, len(roots))
		for _, root := range roots {
			repos = append(repos, plan.RepoSpec{Root: root})
		}
		var err error
		p, err = plan.Build(plan.Options{Repos: repos, Home: t.TempDir(), NoPrune: true})
		if err != nil {
			t.Fatal(err)
		}
	}
	p.Actions = actions
	return Run(p, roots)
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func symlink(t *testing.T, dest, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dest, link); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func TestAdoptDirDropsOwnLinks(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	source := filepath.Join(repo, "pkg", "dot-app")
	target := filepath.Join(root, "home", ".app")

	write(t, filepath.Join(source, "kept"), "repo kept")
	write(t, filepath.Join(source, "sub", "deep"), "repo deep")
	// Our links mirror repo files, absolute and relative, at two depths; one
	// is dangling. A foreign link and real files are adopted as usual.
	symlink(t, filepath.Join(source, "kept"), filepath.Join(target, "kept"))
	symlink(t, "../../../repo/pkg/dot-app/sub/deep", filepath.Join(target, "sub", "deep"))
	symlink(t, filepath.Join(repo, "gone"), filepath.Join(target, "dangling"))
	foreign := filepath.Join(root, "elsewhere")
	write(t, foreign, "foreign")
	symlink(t, foreign, filepath.Join(target, "foreign"))
	write(t, filepath.Join(target, "sub", "new"), "home new")

	res := runActions(t, []plan.Action{{Type: plan.Adopt, Target: target, Source: source}}, []string{repo})
	if len(res.Errors) > 0 {
		t.Fatalf("apply errors: %v", res.Errors)
	}

	if got := readFile(t, filepath.Join(source, "kept")); got != "repo kept" {
		t.Fatalf("kept = %q, want repo content", got)
	}
	if got := readFile(t, filepath.Join(source, "sub", "deep")); got != "repo deep" {
		t.Fatalf("sub/deep = %q, want repo content", got)
	}
	for _, rel := range []string{"kept", filepath.Join("sub", "deep")} {
		if info, err := os.Lstat(filepath.Join(source, rel)); err != nil || !info.Mode().IsRegular() {
			t.Fatalf("%s is not a regular file: %v %v", rel, info, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(source, "dangling")); !os.IsNotExist(err) {
		t.Fatalf("dangling link was adopted: %v", err)
	}
	if got := readFile(t, filepath.Join(source, "foreign")); got != "foreign" {
		t.Fatalf("foreign = %q, want it adopted", got)
	}
	if got := readFile(t, filepath.Join(source, "sub", "new")); got != "home new" {
		t.Fatalf("sub/new = %q, want it adopted", got)
	}
	if info, err := os.Lstat(target); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("target is not a link: %v %v", info, err)
	}
}

func TestAdoptOwnLinkSkipsTypeCheck(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	source := filepath.Join(repo, "pkg", "dot-app")
	target := filepath.Join(root, "home", ".app")

	// A file in the repo where the target holds our link to a directory: the
	// link is dropped, so it is not a type mismatch.
	write(t, filepath.Join(source, "x"), "repo x")
	write(t, filepath.Join(repo, "other", "dot-f"), "other")
	symlink(t, filepath.Join(repo, "other", "dot-f"), filepath.Join(target, "x"))
	write(t, filepath.Join(target, "real"), "home real")

	res := runActions(t, []plan.Action{{Type: plan.Adopt, Target: target, Source: source}}, []string{repo})
	if len(res.Errors) > 0 {
		t.Fatalf("apply errors: %v", res.Errors)
	}
	if got := readFile(t, filepath.Join(source, "x")); got != "repo x" {
		t.Fatalf("x = %q, want repo content", got)
	}
}

func TestPruneRefusesForeignAndReal(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	write(t, filepath.Join(repo, "demo", "dot-f"), "f")
	real := filepath.Join(root, "home", "real")
	write(t, real, "real")
	foreign := filepath.Join(root, "home", "foreign")
	symlink(t, filepath.Join(root, "elsewhere"), foreign)
	ours := filepath.Join(root, "home", "ours")
	symlink(t, filepath.Join(repo, "demo", "dot-f"), ours)

	res := runActions(t, []plan.Action{
		{Type: plan.Prune, Target: real},
		{Type: plan.Prune, Target: foreign},
		{Type: plan.Prune, Target: ours},
	}, []string{repo})
	if len(res.Errors) != 2 || res.Applied != 1 {
		t.Fatalf("result = %+v, want 2 errors and 1 applied", res)
	}
	for _, path := range []string{real, foreign} {
		if _, err := os.Lstat(path); err != nil {
			t.Fatalf("%s was removed: %v", path, err)
		}
	}
	if _, err := os.Lstat(ours); !os.IsNotExist(err) {
		t.Fatalf("our link survived: %v", err)
	}
}

func TestReplaceRefusesRealFiles(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	source := filepath.Join(repo, "pkg", "dot-app")
	write(t, filepath.Join(source, "a"), "a")
	target := filepath.Join(root, "home", ".app")
	symlink(t, filepath.Join(source, "a"), filepath.Join(target, "a"))
	write(t, filepath.Join(target, "user"), "user")

	res := runActions(t, []plan.Action{{Type: plan.Replace, Target: target, Source: source}}, []string{repo})
	if len(res.Errors) != 1 {
		t.Fatalf("result = %+v, want 1 error", res)
	}
	if got := readFile(t, filepath.Join(target, "user")); got != "user" {
		t.Fatalf("user file = %q, want it kept", got)
	}
}

func TestLinkRelativeInsideRepo(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	write(t, filepath.Join(repo, "pkg", "dot-a"), "a")
	outside := filepath.Join(root, "outside")
	write(t, outside, "o")
	home := filepath.Join(root, "home")

	res := runActions(t, []plan.Action{
		{Type: plan.Create, Target: filepath.Join(home, ".a"), Source: filepath.Join(repo, "pkg", "dot-a")},
		{Type: plan.Create, Target: filepath.Join(home, ".o"), Source: outside},
	}, []string{repo})
	if len(res.Errors) > 0 {
		t.Fatalf("apply errors: %v", res.Errors)
	}
	if dest, _ := os.Readlink(filepath.Join(home, ".a")); dest != filepath.Join("..", "repo", "pkg", "dot-a") {
		t.Fatalf("repo link = %q, want relative", dest)
	}
	if dest, _ := os.Readlink(filepath.Join(home, ".o")); dest != outside {
		t.Fatalf("outside link = %q, want absolute", dest)
	}
}

func TestRelink(t *testing.T) {
	for _, tc := range []struct {
		name, source, want string
		stale, fails       bool
	}{
		{name: "repo source", source: "repo/new", want: "../repo/new"},
		{name: "invalid source", source: "repo/bad\x00name", want: "../repo/old", fails: true},
		{name: "stale target", source: "repo/new", stale: true, fails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			home := filepath.Join(root, "home")
			write(t, filepath.Join(root, "repo", "demo", "dot-f"), "f")
			target := filepath.Join(home, ".demo")
			if tc.stale {
				write(t, target, "keep me")
			} else {
				symlink(t, filepath.FromSlash("../repo/old"), target)
			}

			res := runActions(t, []plan.Action{{Type: plan.Relink, Target: target, Source: filepath.Join(root, tc.source)}}, []string{filepath.Join(root, "repo")})
			if (len(res.Errors) != 0) != tc.fails {
				t.Fatalf("relink = %+v, want failure: %t", res, tc.fails)
			}
			if tc.stale {
				if got := readFile(t, target); got != "keep me" {
					t.Fatalf("target = %q, want original file", got)
				}
			} else if dest, err := os.Readlink(target); err != nil || dest != filepath.FromSlash(tc.want) {
				t.Fatalf("readlink = %q, %v; want %q", dest, err, tc.want)
			}
			entries, err := os.ReadDir(home)
			if err != nil || len(entries) != 1 {
				t.Fatalf("home entries = %v, %v; want only the target", entries, err)
			}
		})
	}
}

func TestMissingIsNoop(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "home", ".m")
	res := runActions(t, []plan.Action{{Type: plan.Missing, Target: target, Source: filepath.Join(root, "nope")}}, nil)
	if len(res.Errors) > 0 {
		t.Fatalf("apply errors: %v", res.Errors)
	}
	if res.Applied != 0 {
		t.Fatalf("applied = %d, want 0: a missing source is not a link that was made", res.Applied)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatalf("missing action created %s: %v", target, err)
	}
}

func TestAdoptMissingSourceMovesWhole(t *testing.T) {
	root := t.TempDir()
	repo, home := filepath.Join(root, "repo"), filepath.Join(root, "home")
	target := filepath.Join(home, ".config", "demo")
	source := filepath.Join(repo, "demo", "dot-config", "demo")
	write(t, filepath.Join(target, "a.conf"), "a")

	res := runActions(t, []plan.Action{{Type: plan.Adopt, Target: target, Source: source}}, []string{repo})
	if len(res.Errors) > 0 || res.Applied != 1 {
		t.Fatalf("adopt = %+v", res)
	}
	if readFile(t, filepath.Join(source, "a.conf")) != "a" {
		t.Fatal("target not moved into the missing source")
	}
	if info, err := os.Lstat(target); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("target not linked: %v %v", info, err)
	}
}

func TestUnlinkRevalidatesPlannedDestinationAndParent(t *testing.T) {
	root := t.TempDir()
	repo, home := filepath.Join(root, "repo"), filepath.Join(root, "home")
	source := filepath.Join(repo, "demo", "dot-item")
	target := filepath.Join(home, ".config", "item")
	newDest := filepath.Join(repo, "other", "dot-item")
	symlink(t, newDest, target)
	action := plan.Action{Type: plan.UnlinkLink, Target: target, Source: source, Home: home}
	res := runActions(t, []plan.Action{action}, []string{repo})
	if len(res.Errors) != 1 {
		t.Fatalf("wanted refusal to unlink a different package's link: %+v", res)
	}
	if dest, err := os.Readlink(target); err != nil || dest != newDest {
		t.Fatalf("changed link was touched: %q %v", dest, err)
	}
	if err := os.RemoveAll(filepath.Dir(target)); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "outside")
	symlink(t, source, filepath.Join(outside, "item"))
	symlink(t, outside, filepath.Dir(target))
	res = runActions(t, []plan.Action{action}, []string{repo})
	if len(res.Errors) != 1 {
		t.Fatalf("wanted refusal to traverse a symlinked parent: %+v", res)
	}
	if _, err := os.Readlink(filepath.Join(outside, "item")); err != nil {
		t.Fatalf("link outside home was touched: %v", err)
	}
}

func TestRenderWritesAndPrunes(t *testing.T) {
	root := t.TempDir()
	gen := filepath.Join(root, "pkg", ".belay", "generated")
	write(t, filepath.Join(gen, "stale", "old"), "old")
	write(t, filepath.Join(gen, "keep"), "before")

	res := runActions(t, []plan.Action{{
		Type:   plan.Render,
		Target: gen,
		Files: map[string]plan.RenderFile{
			"keep":         {Content: []byte("after"), Mode: 0o600},
			"dot-config/x": {Content: []byte("x"), Mode: 0o644},
		},
	}}, []string{filepath.Join(root, "pkg")})
	if len(res.Errors) != 0 || res.Applied != 1 {
		t.Fatalf("render result: %+v", res)
	}
	if got := readFile(t, filepath.Join(gen, "keep")); got != "after" {
		t.Fatalf("keep = %q, want the new content", got)
	}
	if info, err := os.Stat(filepath.Join(gen, "keep")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("keep mode = %v, %v; want 0600", info.Mode(), err)
	}
	if got := readFile(t, filepath.Join(gen, "dot-config", "x")); got != "x" {
		t.Fatalf("dot-config/x = %q", got)
	}
	if _, err := os.Lstat(filepath.Join(gen, "stale")); !os.IsNotExist(err) {
		t.Fatalf("stale output survived: %v", err)
	}
	if got := readFile(t, filepath.Join(root, "pkg", ".belay", ".gitignore")); got != "generated/\n" {
		t.Fatalf(".belay/.gitignore = %q", got)
	}
}

func TestRenderFailureBlocksDependentLinks(t *testing.T) {
	root := t.TempDir()
	pkg := filepath.Join(root, "pkg")
	home := filepath.Join(root, "home")
	gen := filepath.Join(pkg, ".belay", "generated")
	if err := os.MkdirAll(gen, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	// A symlinked subdirectory makes the render fail.
	symlink(t, home, filepath.Join(gen, "dot-config"))
	target := filepath.Join(home, ".config")
	res := runActions(t, []plan.Action{
		{Type: plan.Render, Target: gen, Files: map[string]plan.RenderFile{"dot-config/x": {Content: []byte("x"), Mode: 0o644}}},
		{Type: plan.Create, Target: target, Source: filepath.Join(gen, "dot-config")},
	}, []string{pkg})
	if len(res.Errors) != 1 {
		t.Fatalf("wanted one render error: %+v", res)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatalf("linked to a failed render: %v", err)
	}
}

func TestRenderRefusesSymlinks(t *testing.T) {
	tests := []struct {
		name string
		link string // symlink below the package
		file string // desired file, relative to the generated dir
	}{
		{"generated dir", ".belay/generated", "x"},
		{"belay dir", ".belay", "x"},
		{"subdirectory", ".belay/generated/dot-config", "dot-config/x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			pkg := filepath.Join(root, "pkg")
			outside := filepath.Join(root, "outside")
			if err := os.MkdirAll(outside, 0o755); err != nil {
				t.Fatal(err)
			}
			symlink(t, outside, filepath.Join(pkg, tt.link))
			res := runActions(t, []plan.Action{{
				Type:   plan.Render,
				Target: filepath.Join(pkg, ".belay", "generated"),
				Files:  map[string]plan.RenderFile{tt.file: {Content: []byte("x"), Mode: 0o644}},
			}}, []string{pkg})
			if len(res.Errors) != 1 {
				t.Fatalf("wanted a refusal for a symlinked %s: %+v", tt.name, res)
			}
			if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
				t.Fatalf("wrote through the symlink: %v, %v", entries, err)
			}
		})
	}
}

func TestAdoptRechecksUnrecoverableSource(t *testing.T) {
	for _, name := range []string{"pkg/dot-demo", "pkg/.belay/generated/dot-demo"} {
		t.Run(name, func(t *testing.T) {
			repo := t.TempDir()
			source, target := filepath.Join(repo, name), filepath.Join(t.TempDir(), ".demo")
			write(t, target, "home")
			// The source appeared since the action was planned.
			write(t, source, "repo")
			a := plan.Action{Type: plan.Adopt, Target: target, Source: source}
			if res := runActions(t, []plan.Action{a}, []string{repo}); len(res.Errors) != 1 {
				t.Fatalf("wanted safety refusal, got %+v", res)
			}
			if readFile(t, target) != "home" || readFile(t, source) != "repo" {
				t.Fatal("adopt touched the target or source")
			}
		})
	}
}

func TestAdoptRefusesOverlappingDirectories(t *testing.T) {
	target := filepath.Join(t.TempDir(), ".demo")
	write(t, filepath.Join(target, "keep"), "home")
	res := runActions(t, []plan.Action{{Type: plan.Adopt, Target: target, Source: target}}, nil)
	if len(res.Errors) != 1 || readFile(t, filepath.Join(target, "keep")) != "home" {
		t.Fatalf("overlapping adoption did not leave target alone: %+v", res)
	}
}
