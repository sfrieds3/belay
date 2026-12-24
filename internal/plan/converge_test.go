package plan_test

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/sfrieds3/belay/internal/apply"
	"github.com/sfrieds3/belay/internal/manageddir"
	"github.com/sfrieds3/belay/internal/manifest"
	"github.com/sfrieds3/belay/internal/plan"
)

func TestConvergeSwitchesContestedTargetsAndRemovesOldGroup(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "first", "demo", "dot-choice"), "first")
	write(t, filepath.Join(repo, "first", "demo", "dot-extra"), "first extra")
	write(t, filepath.Join(repo, "second", "other", "dot-choice"), "second")
	cfg, err := manifest.Parse("[optional.first]\n[optional.second]\n")
	if err != nil {
		t.Fatal(err)
	}
	opts := plan.Options{Home: home, Converge: true, Repos: []plan.RepoSpec{{Root: repo, Config: cfg, With: []string{"first"}}}}
	deploy := func() {
		t.Helper()
		p, err := plan.Build(opts)
		if err != nil {
			t.Fatal(err)
		}
		run(t, p, repo)
	}
	deploy()
	opts.Repos[0].With = []string{"second"}
	report, err := plan.Status(opts)
	if err != nil {
		t.Fatal(err)
	}
	want(t, names(&plan.Plan{Actions: report.Actions}, home), []string{"relink ~/.choice", "prune ~/.extra"})
	if report.Actions[1].Detail != "not in the current selection" {
		t.Fatalf("no removal reason: %+v", report.Actions[1])
	}
	deploy()
	if data, err := os.ReadFile(filepath.Join(home, ".choice")); err != nil || string(data) != "second" {
		t.Fatalf("choice = %q %v", data, err)
	}
	if _, err := os.Lstat(filepath.Join(home, ".extra")); !os.IsNotExist(err) {
		t.Fatalf("extra survived: %v", err)
	}
}

func TestConvergeFindsDanglingLinksInFormerMarkedLayout(t *testing.T) {
	repo, home := setup(t)
	pkg := filepath.Join(repo, "demo")
	write(t, filepath.Join(pkg, "dot-config", "demo", "dot-item"), "demo")
	run(t, build(t, repo, home, ""), repo)
	old := filepath.Join(home, ".config", "demo")
	if !manageddir.IsMarked(old) {
		t.Skip("requires directory markers")
	}
	if err := os.RemoveAll(pkg); err != nil {
		t.Fatal(err)
	}
	// Identical dangling links in unrelated or symlinked directories must not
	// be discovered, even when a directory behind the symlink is marked.
	for _, dir := range []string{filepath.Join(home, "unrelated"), t.TempDir()} {
		symlink(t, filepath.Join(pkg, "missing"), filepath.Join(dir, "keep"))
		if filepath.Dir(dir) != home {
			manageddir.Mark(dir)
			symlink(t, dir, filepath.Join(home, "alias"))
		}
	}
	opts := plan.Options{Home: home, Converge: true, Repos: []plan.RepoSpec{{Root: repo}}}
	report, err := plan.Status(opts)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(old, ".item")
	if !slices.ContainsFunc(report.Links, func(l plan.ObservedLink) bool { return l.Target == path && l.Dangling && l.Managed() }) {
		t.Fatalf("not inventoried: %+v", report.Links)
	}
	doctor := plan.Doctor(opts, func(err error) { t.Error(err) })
	if !slices.ContainsFunc(doctor.Links, func(l plan.ObservedLink) bool { return l.Target == path && l.Dangling && l.Managed() }) {
		t.Fatalf("doctor missed dangling link: %+v", doctor.Links)
	}
	p := build(t, repo, home, "")
	want(t, names(p, home), []string{"prune ~/.config/demo/.item"})
	run(t, p, repo)
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("dangling link survived: %v", err)
	}
	for _, rel := range []string{"unrelated/keep", "alias/keep"} {
		if _, err := os.Readlink(filepath.Join(home, rel)); err != nil {
			t.Errorf("%s touched: %v", rel, err)
		}
	}
}

func TestConvergeMigratesOrRemovesUnselectedFold(t *testing.T) {
	for _, deployNew := range []bool{false, true} {
		t.Run(fmt.Sprint(deployNew), func(t *testing.T) {
			repo, home := setup(t)
			write(t, filepath.Join(repo, "extras", "old", "dot-config", "old", "file"), "old")
			run(t, build(t, repo, home, "[optional.extras]", func(o *buildOpts) { o.With = []string{"extras"} }), repo)
			target := filepath.Join(home, ".config")
			_ = readlink(t, target)
			if deployNew {
				write(t, filepath.Join(repo, "base", "dot-config", "new", "file"), "new")
			}
			const cfg = "shared = ['~/.config']\n[optional.extras]"
			if deployNew {
				p := build(t, repo, home, cfg, func(o *buildOpts) { o.Packages = []string{"base"} })
				want(t, names(p, home), []string{"conflict ~/.config"})
				_ = readlink(t, target)
			}
			run(t, build(t, repo, home, cfg), repo)
			if _, err := os.Lstat(filepath.Join(target, "old")); !os.IsNotExist(err) {
				t.Fatalf("unselected fold survived: %v", err)
			}
			if deployNew {
				if data, err := os.ReadFile(filepath.Join(target, "new", "file")); err != nil || string(data) != "new" {
					t.Fatalf("new fold = %q %v", data, err)
				}
			} else if _, err := os.Lstat(target); !os.IsNotExist(err) {
				t.Fatalf("empty selection left folded symlink: %v", err)
			}
		})
	}
}

func TestConvergeKeepsWorkingLinksUntilTemplatesRender(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "old", "dot-choice"), "old")
	write(t, filepath.Join(repo, "old", "dot-extra"), "old extra")
	tmpl := filepath.Join(repo, "new", "dot-choice.tmpl")
	write(t, tmpl, "{{ .Vars.missing.value }}")
	const cfg = "[optional.old]\n[optional.new]"
	run(t, build(t, repo, home, cfg, func(o *buildOpts) { o.With = []string{"old"} }), repo)
	parsed, err := manifest.Parse(cfg)
	if err != nil {
		t.Fatal(err)
	}
	opts := plan.Options{Home: home, Converge: true, Repos: []plan.RepoSpec{{Root: repo, Config: parsed, With: []string{"new"}}}}
	p, err := plan.Build(opts)
	if err != nil {
		t.Fatal(err)
	}
	if p.HasChanges() || !p.HasConflicts() {
		t.Fatalf("failed render planned changes: %v", names(p, home))
	}
	write(t, tmpl, "new")
	p, err = plan.Build(opts)
	if err != nil {
		t.Fatal(err)
	}
	// Force an apply-time write failure after the plan has already succeeded.
	symlink(t, t.TempDir(), filepath.Join(repo, "new", ".belay", "generated"))
	r := apply.Run(p, []string{repo})
	if len(r.Errors) != 1 || r.Applied != 0 {
		t.Fatalf("render failure did not stop removal: %+v", r)
	}
	for _, name := range []string{".choice", ".extra"} {
		_ = readlink(t, filepath.Join(home, name))
	}
}

func TestConvergeRejectsOverlappingAutomaticGroups(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "first", "demo", "dot-choice"), "first")
	write(t, filepath.Join(repo, "second", "other", "dot-choice"), "second")
	config := fmt.Sprintf("[optional.first]\nwhen = {os = %q}\n[optional.second]\n", runtime.GOOS)
	run(t, build(t, repo, home, config), repo)
	cfg, err := manifest.Parse(config + fmt.Sprintf("when = {os = %q}\n", runtime.GOOS))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := buildPlan(repo, home, cfg); err == nil || !strings.Contains(err.Error(), "duplicate target") {
		t.Fatalf("expected duplicate target, got %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(home, ".choice")); err != nil || string(data) != "first" {
		t.Fatalf("existing choice changed: %q %v", data, err)
	}
}

func TestRefoldRejectsNewManagedLinkAfterPlanning(t *testing.T) {
	repo, home := setup(t)
	src := filepath.Join(repo, "demo", "dot-config", "app", "item")
	write(t, src, "repo item")
	target := filepath.Join(home, ".config")
	mkdir(t, target)
	p := build(t, repo, home, "")
	want(t, names(p, home), []string{"replace ~/.config"})
	// A newly installed link is not authorized by the already-previewed plan.
	path := filepath.Join(target, "app", "item")
	symlink(t, src, path)
	if r := apply.Run(p, []string{repo}); r.Applied != 0 || len(r.Errors) != 1 {
		t.Fatalf("stale fold succeeded: %+v", r)
	}
	_ = readlink(t, path)
}
