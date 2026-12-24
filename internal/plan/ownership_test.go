package plan_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/sfrieds3/belay/internal/apply"
	"github.com/sfrieds3/belay/internal/plan"
)

func TestOwnershipDistinguishesRepoDocsFromDeployments(t *testing.T) {
	repo, home := setup(t)
	source := filepath.Join(repo, "demo", "dot-keep")
	write(t, source, "keep")
	docs := filepath.Join(repo, "docs", "intro")
	write(t, docs, "docs")
	paths := map[string]string{".keep": source, "copy": source, "gone": filepath.Join(repo, "gone"), "notes": docs, "dots": repo}
	for name, dest := range paths {
		symlink(t, dest, filepath.Join(home, name))
	}
	alias := filepath.Join(filepath.Dir(repo), "alias")
	symlink(t, repo, alias)
	opts := plan.Options{Home: home, Converge: true, Repos: []plan.RepoSpec{{Root: alias}}}
	status, err := plan.Status(opts)
	if err != nil {
		t.Fatal(err)
	}
	want(t, names(&plan.Plan{Actions: status.Actions}, home), []string{"prune ~/copy", "prune ~/gone"})
	for _, l := range status.Links {
		name := filepath.Base(l.Target)
		if _, ok := paths[name]; !ok {
			t.Fatalf("unexpected link: %+v", l)
		}
		delete(paths, name)
		if managed := name != "notes" && name != "dots"; l.Managed() != managed {
			t.Errorf("%s: managed=%v, want %v", name, l.Managed(), managed)
		}
	}
	if len(paths) != 0 {
		t.Errorf("unreported links: %v", paths)
	}
	p, err := plan.Build(opts)
	if err != nil {
		t.Fatal(err)
	}
	run(t, p, alias)
	for _, name := range []string{"copy", "gone"} {
		if _, err := os.Lstat(filepath.Join(home, name)); !os.IsNotExist(err) {
			t.Errorf("%s survived: %v", name, err)
		}
	}
	opts.Packages = []string{"demo"}
	p, err = plan.Unlink(opts)
	if err != nil {
		t.Fatal(err)
	}
	want(t, names(p, home), []string{"unlink ~/.keep"})
	run(t, p, alias)
}

func TestRepoConfigLinkRefusesForeignSymlink(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "wanted"), "wanted")
	write(t, filepath.Join(repo, "docs", "existing"), "existing")
	symlink(t, filepath.Join(repo, "docs", "existing"), filepath.Join(home, ".item"))
	p := build(t, repo, home, "[links]\n\"~/.item\" = \"wanted\"")
	want(t, names(p, home), []string{"conflict ~/.item"})
	run(t, p, repo)
	if data, err := os.ReadFile(filepath.Join(home, ".item")); err != nil || string(data) != "existing" {
		t.Fatalf("foreign link changed: %q %v", data, err)
	}
}

func TestOwnershipDoesNotCleanAwaySymlinkTraversal(t *testing.T) {
	repo, home := setup(t)
	dot := filepath.Join(repo, "demo", "dot-file")
	write(t, dot, "repo copy")
	other := filepath.Join(filepath.Dir(repo), "other")
	write(t, filepath.Join(other, "dot-file"), "foreign copy")
	mkdir(t, filepath.Join(other, "sub"))
	symlink(t, filepath.Join(other, "sub"), filepath.Join(repo, "demo", "alias"))
	// Lexically inside the package, but the actual destination is foreign.
	target := filepath.Join(home, ".file")
	if err := os.Symlink(filepath.Dir(dot)+"/alias/../dot-file", target); err != nil {
		t.Fatal(err)
	}
	p := build(t, repo, home, "")
	want(t, names(p, home), []string{"conflict ~/.file"})
}

func TestApplyRechecksOwnershipAfterPlanning(t *testing.T) {
	for _, mode := range []string{"relink", "migrate", "prune", "replace"} {
		t.Run(mode, func(t *testing.T) {
			repo, home := setup(t)
			source := filepath.Join(repo, "demo", "dot-config", "app")
			old := filepath.Join(source, "a")
			write(t, old, "repo a")
			doc := filepath.Join(repo, "docs", "readme")
			write(t, doc, "keep")
			target := filepath.Join(home, ".config")
			link := target
			dest := filepath.Dir(source)
			cfg := ""
			switch mode {
			case "relink":
				dest = old
			case "migrate":
				cfg = "shared = ['~/.config']"
			case "prune":
				link = filepath.Join(home, "stale")
			case "replace":
				link = filepath.Join(target, "app", "a")
				dest = old
			}
			symlink(t, dest, link)
			p := build(t, repo, home, cfg)
			if !slices.ContainsFunc(p.Actions, func(a plan.Action) bool { return string(a.Type) == mode }) {
				t.Fatalf("no %s action: %v", mode, names(p, home))
			}
			if err := os.Remove(link); err != nil {
				t.Fatal(err)
			}
			symlink(t, doc, link)
			r := apply.Run(p, []string{repo})
			if len(r.Errors) == 0 {
				t.Fatalf("apply accepted changed %s", mode)
			}
			if got, err := os.ReadFile(link); err != nil || string(got) != "keep" {
				t.Fatalf("foreign link changed: %q %v", got, err)
			}
		})
	}
}

func TestConfigSourcesDoNotStealPackageOwnership(t *testing.T) {
	repo, home := setup(t)
	nested := filepath.Join(repo, "demo", "dot-config", "demo", "file")
	extra := filepath.Join(repo, "tools", "script")
	write(t, nested, "package")
	write(t, extra, "extra")
	symlink(t, nested, filepath.Join(home, "package-copy"))
	symlink(t, extra, filepath.Join(home, "source-copy"))
	symlink(t, extra, filepath.Join(home, ".external"))
	opts := plan.Options{
		Home: home, Repos: []plan.RepoSpec{{Root: repo}},
		LocalLinks: map[string]string{"~/.override": nested, "~/.external": extra},
	}
	// The config sources are owned, but a configured source nested in a
	// deployable entry doesn't override that package's source attribution.
	report, err := plan.Status(opts)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"package-copy": "demo", "source-copy": "repo", ".external": "local"} {
		idx := slices.IndexFunc(report.Links, func(l plan.ObservedLink) bool { return filepath.Base(l.Target) == name })
		if idx < 0 {
			t.Errorf("%s was not inventoried", name)
			continue
		}
		link := report.Links[idx]
		got := link.Package
		if link.Local {
			got = "local"
		} else if link.Repo == repo && got == "" {
			got = "repo"
		}
		if got != want {
			t.Errorf("%s: owner=%q, want %q", name, got, want)
		}
	}
}
