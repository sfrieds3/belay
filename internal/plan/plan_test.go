package plan_test

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/sfrieds3/belay/internal/apply"
	"github.com/sfrieds3/belay/internal/manifest"
	"github.com/sfrieds3/belay/internal/plan"
)

// setup returns an empty repo and home under one temp dir.
func setup(t *testing.T) (repo, home string) {
	t.Helper()
	root := t.TempDir()
	repo, home = filepath.Join(root, "repo"), filepath.Join(root, "home")
	for _, d := range []string{repo, home} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return repo, home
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

func mkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(filepath.Dir(link), target)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(rel, link); err != nil {
		t.Fatal(err)
	}
}

// buildOpts collects the selection knobs used by the test helpers.
type buildOpts struct {
	With     []string
	Packages []string
	NoPrune  bool
	Adopt    bool
	Vars     map[string]map[string]any
}

func buildPlan(repo, home string, cfg *manifest.Config, opts ...func(*plan.RepoSpec)) (*plan.Plan, error) {
	spec := plan.RepoSpec{Root: repo, Config: cfg}
	for _, f := range opts {
		f(&spec)
	}
	return plan.Build(plan.Options{Repos: []plan.RepoSpec{spec}, Home: home})
}

func build(t *testing.T, repo, home, text string, opts ...func(*buildOpts)) *plan.Plan {
	t.Helper()
	cfg, err := manifest.Parse(text)
	if err != nil {
		t.Fatalf("parse config: %v", err)
	}
	o := buildOpts{}
	for _, f := range opts {
		f(&o)
	}
	spec := plan.RepoSpec{Root: repo, Config: cfg, With: o.With}
	p, err := plan.Build(plan.Options{Repos: []plan.RepoSpec{spec}, Home: home, Packages: o.Packages, Converge: len(o.Packages) == 0, NoPrune: o.NoPrune, Adopt: o.Adopt, Vars: o.Vars})
	if err != nil {
		t.Fatalf("build plan: %v", err)
	}
	return p
}

func names(p *plan.Plan, home string) []string {
	var out []string
	for _, a := range p.Actions {
		out = append(out, string(a.Type)+" "+plan.Abbrev(a.Target, home))
	}
	return out
}

func run(t *testing.T, p *plan.Plan, repos ...string) apply.Result {
	t.Helper()
	res := apply.Run(p, repos)
	if len(res.Errors) > 0 {
		t.Fatalf("apply errors: %v", res.Errors)
	}
	return res
}

func readlink(t *testing.T, path string) string {
	t.Helper()
	dest, err := os.Readlink(path)
	if err != nil {
		t.Fatalf("readlink %s: %v", path, err)
	}
	return dest
}

func resolved(t *testing.T, path string) string {
	t.Helper()
	dest, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("resolve %s: %v", path, err)
	}
	return dest
}

func want(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("actions:\n got %v\nwant %v", got, want)
	}
}

func TestFolding(t *testing.T) {
	tests := []struct {
		name  string
		files []string // repo-relative
		dirs  []string
		cfg   string
		with  []string
		want  []string
	}{
		{
			name:  "single package links whole",
			files: []string{"nvim/dot-demo/nvim/init.lua"},
			want:  []string{"create ~/.demo"},
		},
		{
			name:  "two packages fold the shared parent",
			files: []string{"nvim/dot-config/nvim/init.lua", "git/dot-config/git/config"},
			want:  []string{"create ~/.config", "create ~/.config/git", "create ~/.config/nvim"},
		},
		{
			name:  "ancestor of a real dir is real",
			files: []string{"a/dot-config/deep/a/f", "b/dot-config/deep/b/g"},
			want: []string{
				"create ~/.config", "create ~/.config/deep",
				"create ~/.config/deep/a", "create ~/.config/deep/b",
			},
		},
		{
			name:  "marker file makes a directory real",
			files: []string{"ssh/dot-ssh/.belay-shared", "ssh/dot-ssh/id_rsa"},
			want:  []string{"create ~/.ssh", "create ~/.ssh/id_rsa"},
		},
		{
			name:  "config shared by package",
			files: []string{"cfg/dot-config/a/x", "cfg/dot-config/b/y"},
			cfg:   `shared = ["cfg"]`,
			want: []string{
				"create ~/.config", "create ~/.config/a", "create ~/.config/b",
				"create ~/.config/a/x", "create ~/.config/b/y",
			},
		},
		{
			name:  "config shared by home path",
			files: []string{"tool/dot-local/bin/tool"},
			cfg:   `shared = ["~/.local/bin"]`,
			want: []string{
				"create ~/.local", "create ~/.local/bin", "create ~/.local/bin/tool",
			},
		},
		{
			name:  "optional package participates in folding when unselected",
			files: []string{"a/dot-config/a/x", "personal/mine/dot-config/mine/y"},
			cfg:   "[optional.personal]",
			want:  []string{"create ~/.config", "create ~/.config/a"},
		},
		{
			name:  "optional package deploys with --with",
			files: []string{"a/dot-config/a/x", "personal/mine/dot-config/mine/y"},
			cfg:   "[optional.personal]",
			with:  []string{"personal"},
			want:  []string{"create ~/.config", "create ~/.config/a", "create ~/.config/mine"},
		},
		{
			name:  "multiple groups deploy together",
			files: []string{"a/dot-config/a/x", "work/mine/dot-config/mine/y", "extra/tool/dot-config/tool/z"},
			cfg:   "[optional.work]\n[optional.extra]",
			with:  []string{"work", "extra"},
			want: []string{
				"create ~/.config", "create ~/.config/a",
				"create ~/.config/mine", "create ~/.config/tool",
			},
		},
		{
			name:  "--with all deploys every group",
			files: []string{"work/mine/dot-config/mine/y", "extra/tool/dot-config/tool/z"},
			cfg:   "[optional.work]\n[optional.extra]",
			with:  []string{"all"},
			want:  []string{"create ~/.config", "create ~/.config/mine", "create ~/.config/tool"},
		},
		{
			name:  "optional group directory is configurable",
			files: []string{"a/dot-config/a/x", "personal/mine/dot-config/mine/y"},
			cfg:   "[optional.work]\ndir = \"personal\"",
			with:  []string{"work"},
			want:  []string{"create ~/.config", "create ~/.config/a", "create ~/.config/mine"},
		},
		{
			name:  "dot rename at depth forces real directories",
			files: []string{"nvim/dot-config/nvim/dot-lua/x.lua"},
			want: []string{
				"create ~/.config", "create ~/.config/nvim", "create ~/.config/nvim/.lua",
			},
		},
		{
			// Junk is ignored state; it must not split an otherwise whole link.
			name:  "junk does not force real directories",
			files: []string{"nvim/dot-demo/nvim/.DS_Store", "nvim/dot-demo/nvim/__pycache__/x.pyc", "nvim/dot-demo/nvim/init.lua"},
			want:  []string{"create ~/.demo"},
		},
		{
			name:  "non-dot names keep their name",
			files: []string{"nvim/dot-demo/nvim/lua/x.lua"},
			want:  []string{"create ~/.demo"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, home := setup(t)
			for _, f := range tt.files {
				write(t, filepath.Join(repo, f), "x")
			}
			for _, d := range tt.dirs {
				mkdir(t, filepath.Join(repo, d))
			}
			var opts []func(*buildOpts)
			if len(tt.with) > 0 {
				opts = append(opts, func(o *buildOpts) { o.With = tt.with })
			}
			p := build(t, repo, home, tt.cfg, opts...)
			want(t, names(p, home), tt.want)
		})
	}
}

func TestAlternates(t *testing.T) {
	goos := runtime.GOOS
	host, _ := os.Hostname()
	otherOS := "darwin"
	if goos == "darwin" {
		otherOS = "linux"
	}
	tests := []struct {
		name  string
		files []string
		cfg   string
		want  []string          // actions
		links map[string]string // home-relative target -> repo-relative source
	}{
		{
			name:  "host beats os and plain",
			files: []string{"p/dot-conf", "p/dot-conf##os." + goos, "p/dot-conf##host." + host},
			want:  []string{"create ~/.conf"},
			links: map[string]string{".conf": "p/dot-conf##host." + host},
		},
		{
			name:  "os beats plain",
			files: []string{"p/dot-conf", "p/dot-conf##os." + goos},
			want:  []string{"create ~/.conf"},
			links: map[string]string{".conf": "p/dot-conf##os." + goos},
		},
		{
			name:  "plain when nothing matches",
			files: []string{"p/dot-conf", "p/dot-conf##os." + otherOS, "p/dot-conf##host.no-such-host"},
			want:  []string{"create ~/.conf"},
			links: map[string]string{".conf": "p/dot-conf"},
		},
		{
			name:  "no match deploys nothing",
			files: []string{"p/dot-conf##os.no-such-os"},
		},
		{
			name:  "a directory alternate is selected whole",
			files: []string{"p/dot-conf##os." + goos + "/x", "p/dot-conf##os." + otherOS + "/y"},
			want:  []string{"create ~/.conf"},
			links: map[string]string{".conf": "p/dot-conf##os." + goos},
		},
		{
			// A whole-directory link would expose the ## names, so the
			// directory stays real even when no variant wins.
			name:  "a directory holding alternates is never linked whole",
			files: []string{"p/dot-ssh/config##os.no-such-os", "p/dot-ssh/known_hosts"},
			want:  []string{"create ~/.ssh", "create ~/.ssh/known_hosts"},
			links: map[string]string{".ssh/known_hosts": "p/dot-ssh/known_hosts"},
		},
		{
			name:  "alternates apply at depth",
			files: []string{"p/dot-config/app/config##os." + goos, "p/dot-config/app/config##os.no-such-os"},
			want:  []string{"create ~/.config", "create ~/.config/app", "create ~/.config/app/config"},
			links: map[string]string{".config/app/config": "p/dot-config/app/config##os." + goos},
		},
		{
			// Skip patterns see the deploy name, not the selector.
			name:  "skip uses the deploy name",
			files: []string{"p/dot-conf.bak##os." + goos},
			cfg:   `skip = ["*.bak"]`,
		},
		{
			// Skip patterns also see the name as written, so a repo can opt
			// out of template rendering.
			name:  "skip can opt out of templates",
			files: []string{"p/dot-conf.tmpl"},
			cfg:   `skip = ["*.tmpl"]`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, home := setup(t)
			for _, f := range tt.files {
				write(t, filepath.Join(repo, f), "x")
			}
			p := build(t, repo, home, tt.cfg)
			want(t, names(p, home), tt.want)
			run(t, p, repo)
			for target, source := range tt.links {
				got, wantPath := resolved(t, filepath.Join(home, target)), resolved(t, filepath.Join(repo, source))
				if got != wantPath {
					t.Fatalf("%s resolves to %s, want %s", target, got, wantPath)
				}
			}
		})
	}
}

func TestTemplateRendersAndLinks(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "git", "dot-gitconfig.tmpl"), "os = {{ .OS }}\nemail = {{ .Vars.personal.email }}\n")
	vars := func(o *buildOpts) {
		o.Vars = map[string]map[string]any{"personal": {"email": "demo@example.com"}}
	}
	run(t, build(t, repo, home, "", vars), repo)
	generated := filepath.Join(repo, "git", ".belay", "generated", "dot-gitconfig")
	got, err := os.ReadFile(generated)
	if err != nil {
		t.Fatal(err)
	}
	if want := "os = " + runtime.GOOS + "\nemail = demo@example.com\n"; string(got) != want {
		t.Fatalf("generated %q, want %q", got, want)
	}
	if got, want := resolved(t, filepath.Join(home, ".gitconfig")), resolved(t, generated); got != want {
		t.Fatalf("~/.gitconfig resolves to %s, want %s", got, want)
	}
	ignore := filepath.Join(repo, "git", ".belay", ".gitignore")
	if data, err := os.ReadFile(ignore); err != nil || string(data) != "generated/\n" {
		t.Fatalf(".belay/.gitignore = %q, %v", data, err)
	}
	// A second run has nothing left to do.
	want(t, names(build(t, repo, home, "", vars), home), nil)
}

func TestTemplateRenderErrorIsAConflict(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "bad", "dot-broken.tmpl"), "{{ .Vars.nope.value }}\n")
	write(t, filepath.Join(repo, "good", "dot-good.tmpl"), "ok\n")

	p := build(t, repo, home, "")
	if !p.HasConflicts() {
		t.Fatalf("expected a conflict, got %v", names(p, home))
	}
	genDir := filepath.Join(repo, "bad", ".belay", "generated")
	var detail string
	found := false
	for _, a := range p.Actions {
		if a.IsConflict() && a.Target == genDir {
			found, detail = true, a.Detail
		}
	}
	if !found {
		t.Fatalf("no conflict on %s, got %v", genDir, names(p, home))
	}
	if !strings.Contains(detail, "dot-broken.tmpl") {
		t.Fatalf("conflict detail %q does not name the template", detail)
	}
	// The unrelated package still renders, and nothing links into the
	// generated tree that was never written.
	goodGen := filepath.Join(repo, "good", ".belay", "generated")
	var renders int
	for _, a := range p.Actions {
		if a.Type == plan.Render && a.Target == goodGen {
			renders++
		}
		if a.Type == plan.Create && a.Source != "" && strings.Contains(a.Source, filepath.Join("bad", ".belay", "generated")) {
			t.Fatalf("planned a link into a generated tree that failed to render: %v", a)
		}
	}
	if renders != 1 {
		t.Fatalf("render actions for %s = %d, want 1", goodGen, renders)
	}
}

func TestTemplateRenderErrorKeepsTheRestOfThePlan(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "bad", "dot-broken.tmpl"), "{{ .Vars.nope.value }}\n")
	write(t, filepath.Join(repo, "good", "dot-good.tmpl"), "ok\n")

	p := build(t, repo, home, "")
	res := run(t, p, repo)
	if res.Conflicts != 1 {
		t.Fatalf("conflicts = %d, want 1", res.Conflicts)
	}
	if data, err := os.ReadFile(filepath.Join(home, ".good")); err != nil || string(data) != "ok\n" {
		t.Fatalf("~/.good = %q, %v; want the other package applied", data, err)
	}
}

func TestTemplateRenderErrorDefersFoldedMigration(t *testing.T) {
	repo, home := setup(t)
	source := filepath.Join(repo, "demo", "dot-demo", "demo")
	write(t, filepath.Join(source, "settings"), "plain")
	write(t, filepath.Join(source, "sibling", "extra"), "extra")
	run(t, build(t, repo, home, ""), repo)
	folded := filepath.Join(home, ".demo")
	before := readlink(t, folded)

	template := filepath.Join(source, "settings##os."+runtime.GOOS+".tmpl")
	write(t, template, "{{ .Vars.nope.value }}")
	p := build(t, repo, home, "")
	if p.HasChanges() || !p.HasConflicts() {
		t.Fatalf("expected only a render conflict, got %v", names(p, home))
	}
	run(t, p, repo)
	if got := readlink(t, folded); got != before {
		t.Fatalf("folded link changed from %q to %q", before, got)
	}
	target := filepath.Join(folded, "demo", "settings")
	if data, err := os.ReadFile(target); err != nil || string(data) != "plain" {
		t.Fatalf("settings = %q, %v; want the original file", data, err)
	}

	write(t, template, "rendered")
	run(t, build(t, repo, home, ""), repo)
	if data, err := os.ReadFile(target); err != nil || string(data) != "rendered" {
		t.Fatalf("settings after recovery = %q, %v; want rendered", data, err)
	}
}

func TestTemplateRenderErrorDefersPruneAfterRename(t *testing.T) {
	repo, home := setup(t)
	pkg := filepath.Join(repo, "demo")
	oldTemplate, newTemplate := filepath.Join(pkg, "dot-demo.tmpl"), filepath.Join(pkg, "dot-demo.conf.tmpl")
	oldTarget, newTarget := filepath.Join(home, ".demo"), filepath.Join(home, ".demo.conf")
	write(t, oldTemplate, "old output")
	run(t, build(t, repo, home, ""), repo)
	if err := os.Rename(oldTemplate, newTemplate); err != nil {
		t.Fatal(err)
	}
	write(t, newTemplate, "{{ .Vars.nope.value }}")
	stale := filepath.Join(home, ".stale")
	symlink(t, filepath.Join(pkg, "dot-stale"), stale)
	p := build(t, repo, home, "")
	run(t, p, repo)
	if data, err := os.ReadFile(oldTarget); err != nil || string(data) != "old output" {
		t.Fatalf("old deployment = %q, %v; want the last good output", data, err)
	}
	for _, target := range []string{newTarget, stale} {
		if _, err := os.Lstat(target); !os.IsNotExist(err) {
			t.Fatalf("%s should be absent: %v", target, err)
		}
	}

	write(t, newTemplate, "new output")
	run(t, build(t, repo, home, ""), repo)
	if _, err := os.Lstat(oldTarget); !os.IsNotExist(err) {
		t.Fatalf("old link should be pruned after recovery: %v", err)
	}
	if data, err := os.ReadFile(newTarget); err != nil || string(data) != "new output" {
		t.Fatalf("new deployment = %q, %v; want the new output", data, err)
	}
}

func TestTemplateAlternatesSelectOne(t *testing.T) {
	goos := runtime.GOOS
	otherOS := "darwin"
	if goos == "darwin" {
		otherOS = "linux"
	}
	repo, home := setup(t)
	write(t, filepath.Join(repo, "p", "dot-conf"), "plain\n")
	write(t, filepath.Join(repo, "p", "dot-conf##os."+goos+".tmpl"), "match\n")
	write(t, filepath.Join(repo, "p", "dot-conf##os."+otherOS+".tmpl"), "other\n")
	run(t, build(t, repo, home, ""), repo)
	got, err := os.ReadFile(filepath.Join(home, ".conf"))
	if err != nil || string(got) != "match\n" {
		t.Fatalf("~/.conf = %q, %v; want the matching variant", got, err)
	}
	entries, err := os.ReadDir(filepath.Join(repo, "p", ".belay", "generated"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "dot-conf" {
		t.Fatalf("generated entries = %v, want only the winning variant", entries)
	}
}

func TestTemplateSymlinkUsesTargetMode(t *testing.T) {
	repo, home := setup(t)
	real := filepath.Join(repo, "real.tmpl")
	write(t, real, "x")
	if err := os.Chmod(real, 0o600); err != nil {
		t.Fatal(err)
	}
	symlink(t, real, filepath.Join(repo, "p", "dot-a.tmpl"))
	run(t, build(t, repo, home, ""), repo)
	info, err := os.Stat(filepath.Join(repo, "p", ".belay", "generated", "dot-a"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("generated mode = %v, %v; want the target's 0600", info.Mode(), err)
	}
}

func TestTemplateDirStaysReal(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "p", "dot-ssh", "config.tmpl"), "x")
	write(t, filepath.Join(repo, "p", "dot-ssh", "known_hosts"), "x")
	run(t, build(t, repo, home, ""), repo)
	if info, err := os.Lstat(filepath.Join(home, ".ssh")); err != nil || !info.IsDir() {
		t.Fatalf("~/.ssh = %v, %v; want a real directory", info, err)
	}
}

func TestTemplateRemovalCleansGenerated(t *testing.T) {
	repo, home := setup(t)
	tmpl := filepath.Join(repo, "p", "dot-a.tmpl")
	write(t, tmpl, "a")
	run(t, build(t, repo, home, ""), repo)
	if err := os.Remove(tmpl); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(repo, "p", "dot-b"), "b")
	run(t, build(t, repo, home, ""), repo)
	if _, err := os.Lstat(filepath.Join(repo, "p", ".belay", "generated")); !os.IsNotExist(err) {
		t.Fatalf("generated dir still exists: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(home, ".a")); !os.IsNotExist(err) {
		t.Fatalf("~/.a still exists: %v", err)
	}
}

func TestEntryErrors(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		links map[string]string // symlink below the repo -> directory it points at
		want  string
	}{
		{name: "empty selector", files: map[string]string{"p/dot-a##": "x"}, want: "want ##os.NAME"},
		{name: "missing value", files: map[string]string{"p/dot-a##os": "x"}, want: "want ##os.NAME"},
		{name: "unknown kind", files: map[string]string{"p/dot-a##class.work": "x"}, want: "unknown selector"},
		{name: "two selectors", files: map[string]string{"p/dot-a##os.darwin##host.x": "x"}, want: "more than one"},
		{name: "template on a directory", files: map[string]string{"p/dot-a.tmpl/x": "x"}, want: ".tmpl applies to files only"},
		{name: "static and template deploy the same target", files: map[string]string{"p/dot-a": "a", "p/dot-a.tmpl": "{{ .OS }}"}, want: "both deploy as dot-a"},
		{name: "symlinked generated dir", files: map[string]string{"p/dot-conf.tmpl": "x"}, links: map[string]string{"p/.belay": "repo"}, want: "not a directory"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, home := setup(t)
			for file, content := range tt.files {
				write(t, filepath.Join(repo, file), content)
			}
			for link, target := range tt.links {
				symlink(t, filepath.Join(repo, target), filepath.Join(repo, link))
			}
			_, err := buildPlan(repo, home, nil)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want one containing %q", err, tt.want)
			}
		})
	}
}

func TestDiscoveryIgnoresNonPackages(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "README.md"), "readme")
	write(t, filepath.Join(repo, ".gitignore"), "bin/")
	write(t, filepath.Join(repo, "tests", "x_test.go"), "test")
	write(t, filepath.Join(repo, "notes", "todo.md"), "notes") // no dot- entry
	write(t, filepath.Join(repo, ".hidden", "dot-demo", "x"), "hidden")
	write(t, filepath.Join(repo, "nvim", "dot-demo", "nvim", "init.lua"), "vim")
	p := build(t, repo, home, "")
	want(t, names(p, home), []string{"create ~/.demo"})
}

func TestOptionalDirConfigurable(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "a", "dot-config", "a", "x"), "x")
	write(t, filepath.Join(repo, "work", "mine", "dot-config", "mine", "y"), "y")
	p := build(t, repo, home, `[optional.work]`, func(o *buildOpts) { o.With = []string{"work"} })
	want(t, names(p, home), []string{"create ~/.config", "create ~/.config/a", "create ~/.config/mine"})
}

func TestPositionalSelection(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "a", "dot-config", "a", "x"), "x")
	write(t, filepath.Join(repo, "b", "dot-config", "b", "y"), "y")
	p := build(t, repo, home, "", func(o *buildOpts) { o.Packages = []string{"a"} })
	// b still counts for folding, but only a is deployed.
	want(t, names(p, home), []string{"create ~/.config", "create ~/.config/a"})

	// A package in an optional group selects just that package.
	write(t, filepath.Join(repo, "personal", "mine", "dot-config", "mine", "z"), "z")
	p = build(t, repo, home, "[optional.personal]", func(o *buildOpts) { o.Packages = []string{"mine"} })
	want(t, names(p, home), []string{"create ~/.config", "create ~/.config/mine"})

	// A group name selects every package of the group.
	write(t, filepath.Join(repo, "personal", "other", "dot-config", "other", "w"), "w")
	p = build(t, repo, home, "[optional.personal]", func(o *buildOpts) { o.Packages = []string{"personal"} })
	want(t, names(p, home), []string{"create ~/.config", "create ~/.config/mine", "create ~/.config/other"})
}

func TestOptionalDirIsNotAPackage(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "a", "dot-config", "a", "x"), "x")
	// A dot- entry directly in an optional group dir must be ignored.
	write(t, filepath.Join(repo, "personal", "dot-config", "x"), "x")
	write(t, filepath.Join(repo, "personal", "mine", "dot-config", "mine", "y"), "y")
	p := build(t, repo, home, "[optional.personal]", func(o *buildOpts) { o.With = []string{"personal"} })
	var pkgs []string
	for _, pkg := range p.Packages {
		pkgs = append(pkgs, pkg.Name)
	}
	want(t, pkgs, []string{"a", "mine"})
	want(t, names(p, home), []string{"create ~/.config", "create ~/.config/a", "create ~/.config/mine"})
}

func TestGroupNameCollision(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "work", "dot-config", "work", "x"), "x")
	cfg, err := manifest.Parse("[optional.work]\ndir = \"personal\"")
	if err != nil {
		t.Fatal(err)
	}
	_, err = buildPlan(repo, home, cfg)
	if err == nil || !strings.Contains(err.Error(), "optional group") {
		t.Fatalf("expected a group name collision, got %v", err)
	}
}

func TestReservedPackageNames(t *testing.T) {
	for _, parent := range []string{"", "demo"} {
		for _, name := range []string{"links", "optional.demo"} {
			t.Run(filepath.Join(parent, name), func(t *testing.T) {
				repo, _ := setup(t)
				write(t, filepath.Join(repo, parent, name, "dot-example"), "example")
				cfg := &manifest.Config{Optional: map[string]manifest.Group{"demo": {}}}
				_, err := plan.Discover(repo, cfg)
				if err == nil || !strings.Contains(err.Error(), `package "`+name+`" is reserved for config links`) {
					t.Fatalf("expected reserved package error, got %v", err)
				}
			})
		}
	}
}

func TestDiscoveryAllowsUnreservedNames(t *testing.T) {
	repo, _ := setup(t)
	for _, name := range []string{"all", "optional", "links-extra"} {
		write(t, filepath.Join(repo, name, "dot-example"), "example")
	}
	mkdir(t, filepath.Join(repo, "links")) // Not a package without a dot-* entry.
	got, err := plan.Names(repo, manifest.Default())
	if err != nil {
		t.Fatal(err)
	}
	want(t, got, []string{"all", "links-extra", "optional"})
}

func TestDiscoveryRejectsReservedGroupName(t *testing.T) {
	repo, _ := setup(t)
	cfg := &manifest.Config{Optional: map[string]manifest.Group{"all": {}}}
	_, err := plan.Discover(repo, cfg)
	if err == nil || !strings.Contains(err.Error(), `optional group "all" is reserved for --with all`) {
		t.Fatalf("expected reserved group error, got %v", err)
	}
}

func TestDuplicatePackageAcrossGroups(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "x", "demo", "dot-config", "demo", "a"), "a")
	write(t, filepath.Join(repo, "y", "demo", "dot-config", "demo", "b"), "b")
	cfg, err := manifest.Parse("[optional.x]\n[optional.y]")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := buildPlan(repo, home, cfg); err == nil {
		t.Fatal("expected a duplicate package error")
	}
}

func TestDuplicateTarget(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "a", "dot-gitconfig"), "a")
	write(t, filepath.Join(repo, "b", "dot-gitconfig"), "b")
	cfg, err := manifest.Parse("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := buildPlan(repo, home, cfg); err == nil {
		t.Fatal("expected a duplicate target error")
	}
}

func TestUnknownPackage(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "a", "dot-config", "a", "x"), "x")
	cfg, err := manifest.Parse("")
	if err != nil {
		t.Fatal(err)
	}
	_, err = plan.Build(plan.Options{Repos: []plan.RepoSpec{{Root: repo, Config: cfg}}, Home: home, Packages: []string{"nope"}})
	if err == nil {
		t.Fatal("expected an error for an unknown package")
	}
}

func TestConfigErrors(t *testing.T) {
	tests := []struct{ name, cfg string }{
		{"unknown key", "groups = []"},
		{"unmatched shared package", `shared = ["nope"]`},
		{"unmatched shared path", `shared = ["~/.nope"]`},
		{"bare shared path", `shared = [".nope"]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, home := setup(t)
			write(t, filepath.Join(repo, "a", "dot-config", "a", "x"), "x")
			cfg, err := manifest.Parse(tt.cfg)
			if err == nil {
				_, err = buildPlan(repo, home, cfg)
			}
			if err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestJunkSkipped(t *testing.T) {
	repo, home := setup(t)
	dir := filepath.Join(repo, "nvim", "dot-config", "nvim")
	write(t, filepath.Join(dir, "init.lua"), "vim")
	write(t, filepath.Join(dir, ".DS_Store"), "junk")
	write(t, filepath.Join(dir, "__pycache__", "x.pyc"), "junk")
	write(t, filepath.Join(dir, "x.pyc"), "junk")
	write(t, filepath.Join(dir, ".belay-shared"), "")
	write(t, filepath.Join(dir, "swap.swp"), "junk")
	p := build(t, repo, home, `skip = ["*.swp"]`)
	want(t, names(p, home), []string{"create ~/.config", "create ~/.config/nvim", "create ~/.config/nvim/init.lua"})
}

func TestApplyIdempotent(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "nvim", "dot-config", "nvim", "init.lua"), "vim")
	write(t, filepath.Join(repo, "git", "dot-config", "git", "config"), "git")
	p := build(t, repo, home, "")
	run(t, p, repo)
	p = build(t, repo, home, "")
	if p.HasChanges() || p.HasConflicts() {
		t.Fatalf("second run is not a no-op: %v", names(p, home))
	}
	if got, want := resolved(t, filepath.Join(home, ".config", "nvim")), resolved(t, filepath.Join(repo, "nvim", "dot-config", "nvim")); got != want {
		t.Fatalf("nvim resolves to %s, want %s", got, want)
	}
	if got, want := resolved(t, filepath.Join(home, ".config", "git")), resolved(t, filepath.Join(repo, "git", "dot-config", "git")); got != want {
		t.Fatalf("git resolves to %s, want %s", got, want)
	}
}

func TestMigrationFoldedToReal(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "nvim", "dot-config", "nvim", "init.lua"), "vim")
	write(t, filepath.Join(repo, "git", "dot-config", "git", "config"), "git")
	write(t, filepath.Join(repo, "shell", "dot-shellrc"), "shell")
	// Old layout: ~/.config was one link to the nvim package.
	source := filepath.Join(repo, "nvim", "dot-config")
	target := filepath.Join(home, ".config")
	symlink(t, source, target)

	// Neither .config contributor is selected, so leave the old link working.
	p := build(t, repo, home, "", func(o *buildOpts) { o.Packages = []string{"shell"} })
	run(t, p, repo)
	if got, want := resolved(t, target), resolved(t, source); got != want {
		t.Fatalf("subset run changed folded link: resolves to %s, want %s", got, want)
	}

	p = build(t, repo, home, "")
	if !slices.Contains(names(p, home), "migrate ~/.config") {
		t.Fatalf("expected a migration, got %v", names(p, home))
	}
	run(t, p, repo)
	info, err := os.Lstat(filepath.Join(home, ".config"))
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("~/.config is not a real dir: %v %v", info, err)
	}
	if got, want := resolved(t, filepath.Join(home, ".config", "nvim")), resolved(t, filepath.Join(repo, "nvim", "dot-config", "nvim")); got != want {
		t.Fatalf("nvim resolves to %s, want %s", got, want)
	}
}

func TestMigrationRealToLink(t *testing.T) {
	repo, home := setup(t)
	source := filepath.Join(repo, "nvim", "dot-config", "nvim")
	write(t, filepath.Join(source, "init.lua"), "vim")
	write(t, filepath.Join(source, "lua", "a.lua"), "lua")
	write(t, filepath.Join(repo, "git", "dot-config", "git", "config"), "git")
	target := filepath.Join(home, ".config", "nvim")
	symlink(t, filepath.Join(source, "init.lua"), filepath.Join(target, "init.lua"))
	mkdir(t, filepath.Join(target, "empty"))
	symlink(t, filepath.Join(source, "lua", "a.lua"), filepath.Join(target, "lua", "a.lua"))

	p := build(t, repo, home, "")
	if !slices.Contains(names(p, home), "replace ~/.config/nvim") {
		t.Fatalf("expected a replacement, got %v", names(p, home))
	}
	run(t, p, repo)
	info, err := os.Lstat(target)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("~/.config/nvim is not a link: %v %v", info, err)
	}
}

func TestRefoldAfterPackageRemoval(t *testing.T) {
	repo, home := setup(t)
	source := filepath.Join(repo, "a", "dot-demo")
	removed := filepath.Join(repo, "b")
	write(t, filepath.Join(source, "app", "a.conf"), "a")
	write(t, filepath.Join(source, "other", "keep.conf"), "keep")
	write(t, filepath.Join(removed, "dot-demo", "app", "b.conf"), "b")
	run(t, build(t, repo, home, ""), repo)
	if err := os.RemoveAll(removed); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(home, ".demo")
	stale := filepath.Join(target, "app", "b.conf")
	// An unplanned link need not be dangling to be stale.
	unplanned := filepath.Join(target, "app", "old.conf")
	symlink(t, filepath.Join(source, "app", "a.conf"), unplanned)

	// --no-prune keeps the stale links, so the directory stays as it is.
	p := build(t, repo, home, "", func(o *buildOpts) { o.NoPrune = true })
	want(t, names(p, home), nil)
	p = build(t, repo, home, "")
	want(t, names(p, home), []string{"replace ~/.demo"})
	for _, part := range []string{"not in the current selection", "~/.demo/app/b.conf", "~/.demo/app/old.conf"} {
		if !strings.Contains(p.Actions[0].Detail, part) {
			t.Errorf("re-fold preview doesn't include %q: %s", part, p.Actions[0].Detail)
		}
	}

	run(t, p, repo)
	if got, want := resolved(t, target), resolved(t, source); got != want {
		t.Fatalf(".demo resolves to %s, want %s", got, want)
	}
	for _, path := range []string{stale, unplanned} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("expected stale link %s to be gone, got %v", path, err)
		}
	}
	want(t, names(build(t, repo, home, ""), home), nil)
}

func TestRefoldRejectsForeignLink(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "a", "dot-demo", "app", "a.conf"), "a")
	target := filepath.Join(home, ".demo")
	mkdir(t, target)
	p := build(t, repo, home, "")
	want(t, names(p, home), []string{"replace ~/.demo"})

	// A dangling link into a repo not in this run is still foreign, even
	// when its path has no planned node.
	foreign := filepath.Join(target, "app", "foreign.conf")
	dest := filepath.Join(t.TempDir(), "other-repo", "missing.conf")
	symlink(t, dest, foreign)
	// A new plan links inside the directory and leaves the foreign link alone.
	want(t, names(build(t, repo, home, ""), home), []string{"create ~/.demo/app/a.conf"})
	res := apply.Run(p, []string{repo})
	if res.Applied != 0 || len(res.Errors) != 1 {
		t.Fatalf("expected stale replacement to be refused, got %+v", res)
	}
	if got := filepath.Join(filepath.Dir(foreign), readlink(t, foreign)); got != dest {
		t.Fatalf("foreign link changed: got %s, want %s", got, dest)
	}
}

func TestRealDirectoryWithOtherFilesKeepsPerFileLinks(t *testing.T) {
	repo, home := setup(t)
	source := filepath.Join(repo, "nvim", "dot-config", "nvim")
	write(t, filepath.Join(source, "init.lua"), "vim")
	write(t, filepath.Join(source, "lua", "a.lua"), "lua")
	write(t, filepath.Join(repo, "git", "dot-config", "git", "config"), "git")
	target := filepath.Join(home, ".config", "nvim")
	symlink(t, filepath.Join(source, "init.lua"), filepath.Join(target, "init.lua"))
	write(t, filepath.Join(target, "keep.txt"), "keep")

	p := build(t, repo, home, "")
	got := names(p, home)
	if slices.Contains(got, "conflict ~/.config/nvim") || !slices.Contains(got, "create ~/.config/nvim/lua") {
		t.Fatalf("expected links inside the directory, got %v", got)
	}
	run(t, p, repo)
	if data, err := os.ReadFile(filepath.Join(target, "keep.txt")); err != nil || string(data) != "keep" {
		t.Fatalf("unrelated file changed: %q %v", data, err)
	}
	want(t, names(build(t, repo, home, ""), home), nil)
}

func TestConflictUntouched(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "git", "dot-gitconfig"), "repo")
	target := filepath.Join(home, ".gitconfig")
	write(t, target, "keep")

	p := build(t, repo, home, "")
	if !p.HasConflicts() {
		t.Fatalf("expected a conflict, got %v", names(p, home))
	}
	run(t, p, repo)
	if data, err := os.ReadFile(target); err != nil || string(data) != "keep" {
		t.Fatalf("conflicting file changed: %q %v", data, err)
	}
}

func TestPrune(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "nvim", "dot-config", "nvim", "init.lua"), "vim")
	write(t, filepath.Join(repo, "git", "dot-config", "git", "config"), "git")
	p := build(t, repo, home, `shared = ["nvim"]`)
	run(t, p, repo)

	// A dangling link: its source is gone.
	dangling := filepath.Join(home, ".config", "nvim", "gone.lua")
	symlink(t, filepath.Join(repo, "nvim", "dot-config", "nvim", "gone.lua"), dangling)
	// A link into a non-package repo path at home level.
	symlink(t, filepath.Join(repo, "justfile"), filepath.Join(home, "justfile"))
	// Foreign links are never touched.
	foreignTarget := filepath.Join(t.TempDir(), "foreign")
	write(t, foreignTarget, "x")
	symlink(t, foreignTarget, filepath.Join(home, "foreign"))

	p = build(t, repo, home, `shared = ["nvim"]`)
	got := names(p, home)
	if !slices.Contains(got, "prune ~/.config/nvim/gone.lua") {
		t.Fatalf("dangling link not pruned: %v", got)
	}
	if !slices.Contains(got, "prune ~/justfile") {
		t.Fatalf("non-package repo link not pruned: %v", got)
	}
	if slices.Contains(got, "prune ~/foreign") {
		t.Fatalf("foreign link pruned: %v", got)
	}
	run(t, p, repo)
	if _, err := os.Lstat(filepath.Join(home, "foreign")); err != nil {
		t.Fatalf("foreign link removed: %v", err)
	}
}

func TestPrunePreservesOtherPackagesWhenSubset(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "nvim", "dot-config", "nvim", "init.lua"), "vim")
	write(t, filepath.Join(repo, "git", "dot-config", "git", "config"), "git")
	p := build(t, repo, home, "")
	run(t, p, repo)

	p = build(t, repo, home, "", func(o *buildOpts) { o.Packages = []string{"nvim"} })
	if slices.Contains(names(p, home), "prune ~/.config/git") {
		t.Fatalf("other package's link pruned: %v", names(p, home))
	}
	run(t, p, repo)
	if _, err := os.Lstat(filepath.Join(home, ".config", "git")); err != nil {
		t.Fatalf("git link removed: %v", err)
	}
}

func TestPruneKeepsRealFiles(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "nvim", "dot-config", "nvim", "init.lua"), "vim")
	p := build(t, repo, home, `shared = ["nvim"]`)
	run(t, p, repo)
	keep := filepath.Join(home, ".config", "nvim", "keep.txt")
	write(t, keep, "keep")
	p = build(t, repo, home, `shared = ["nvim"]`)
	if slices.Contains(names(p, home), "prune ~/.config/nvim/keep.txt") {
		t.Fatalf("real file planned for prune: %v", names(p, home))
	}
}

func TestNoPrune(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "nvim", "dot-config", "nvim", "init.lua"), "vim")
	p := build(t, repo, home, `shared = ["nvim"]`)
	run(t, p, repo)
	symlink(t, filepath.Join(repo, "nvim", "dot-config", "nvim", "gone.lua"), filepath.Join(home, ".config", "nvim", "gone.lua"))
	p = build(t, repo, home, `shared = ["nvim"]`, func(o *buildOpts) { o.NoPrune = true })
	if p.HasChanges() {
		t.Fatalf("--no-prune still planned changes: %v", names(p, home))
	}
}

// buildMerged builds a plan from a repo config and a local config.
func buildMerged(t *testing.T, repo, home, repoText, localText string, opts ...func(*buildOpts)) *plan.Plan {
	t.Helper()
	cfg, err := manifest.Parse(repoText)
	if err != nil {
		t.Fatalf("parse repo config: %v", err)
	}
	local, err := manifest.ParseLocal(localText)
	if err != nil {
		t.Fatalf("parse local config: %v", err)
	}
	cfg.Merge(local)
	o := buildOpts{}
	for _, f := range opts {
		f(&o)
	}
	spec := plan.RepoSpec{Root: repo, Config: cfg, With: o.With}
	p, err := plan.Build(plan.Options{Repos: []plan.RepoSpec{spec}, Home: home, Packages: o.Packages, Converge: len(o.Packages) == 0, NoPrune: o.NoPrune, Adopt: o.Adopt, Vars: o.Vars})
	if err != nil {
		t.Fatalf("build plan: %v", err)
	}
	return p
}

func TestConfigLinkCreate(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "extras", "tool.conf"), "x")
	p := build(t, repo, home, "[links]\n\"~/.tool.conf\" = \"extras/tool.conf\"")
	want(t, names(p, home), []string{"create ~/.tool.conf"})
	run(t, p, repo)
	if got := readlink(t, filepath.Join(home, ".tool.conf")); filepath.IsAbs(got) {
		t.Fatalf("repo-sourced config link is absolute: %q", got)
	}
	if got, want := resolved(t, filepath.Join(home, ".tool.conf")), resolved(t, filepath.Join(repo, "extras", "tool.conf")); got != want {
		t.Fatalf("link resolves to %s, want %s", got, want)
	}
}

func TestConfigLinkAbsoluteSource(t *testing.T) {
	repo, home := setup(t)
	ext := filepath.Join(t.TempDir(), "outside.conf")
	write(t, ext, "x")
	p := build(t, repo, home, "[links]\n\"~/.outside.conf\" = \""+ext+"\"")
	want(t, names(p, home), []string{"create ~/.outside.conf"})
	run(t, p, repo)
	if got := readlink(t, filepath.Join(home, ".outside.conf")); got != ext {
		t.Fatalf("outside-repo config link = %q, want the absolute %q", got, ext)
	}
}

func TestConfigLinkConflictReal(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "extras", "tool.conf"), "x")
	target := filepath.Join(home, ".tool.conf")
	write(t, target, "keep")

	p := build(t, repo, home, "[links]\n\"~/.tool.conf\" = \"extras/tool.conf\"")
	if !p.HasConflicts() {
		t.Fatalf("expected a conflict, got %v", names(p, home))
	}
	run(t, p, repo)
	if data, err := os.ReadFile(target); err != nil || string(data) != "keep" {
		t.Fatalf("conflicting file changed: %q %v", data, err)
	}
}

func TestConfigLinkMissingSource(t *testing.T) {
	repo, home := setup(t)
	p := build(t, repo, home, "[links]\n\"~/.tool.conf\" = \"extras/gone.conf\"")
	want(t, names(p, home), []string{"missing ~/.tool.conf"})
	if p.HasChanges() || p.HasConflicts() {
		t.Fatalf("missing source counts as a change or error: %v", names(p, home))
	}
	run(t, p, repo)
	if _, err := os.Lstat(filepath.Join(home, ".tool.conf")); err == nil {
		t.Fatal("missing source created a link")
	}
}

func TestConfigLinkForcesParentReal(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "a", "dot-config", "a", "x"), "x")
	write(t, filepath.Join(repo, "extras", "extra.conf"), "x")
	p := build(t, repo, home, "[links]\n\"~/.config/a/extra.conf\" = \"extras/extra.conf\"")
	want(t, names(p, home), []string{
		"create ~/.config", "create ~/.config/a",
		"create ~/.config/a/extra.conf", "create ~/.config/a/x",
	})
}

func TestGroupConfigLinks(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "work.conf"), "x")
	cfg := "[optional.work.links]\n\"~/.work.conf\" = \"work.conf\""

	// An unselected group's link is not deployed, but still folds.
	p := build(t, repo, home, cfg)
	want(t, names(p, home), nil)

	p = build(t, repo, home, cfg, func(o *buildOpts) { o.With = []string{"work"} })
	want(t, names(p, home), []string{"create ~/.work.conf"})

	// Naming the group deploys its links; naming a package does not.
	p = build(t, repo, home, cfg, func(o *buildOpts) { o.Packages = []string{"work"} })
	want(t, names(p, home), []string{"create ~/.work.conf"})
	write(t, filepath.Join(repo, "work", "mine", "dot-config", "mine", "x"), "x")
	p = build(t, repo, home, cfg, func(o *buildOpts) { o.Packages = []string{"mine"} })
	want(t, names(p, home), []string{"create ~/.config", "create ~/.config/mine"})
}

func TestTopLevelLinksOnlyWithoutPositionals(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "a", "dot-config", "a", "x"), "x")
	write(t, filepath.Join(repo, "tool.conf"), "x")
	cfg := "[links]\n\"~/.tool.conf\" = \"tool.conf\""

	p := build(t, repo, home, cfg)
	want(t, names(p, home), []string{"create ~/.config", "create ~/.config/a", "create ~/.tool.conf"})

	p = build(t, repo, home, cfg, func(o *buildOpts) { o.Packages = []string{"a"} })
	want(t, names(p, home), []string{"create ~/.config", "create ~/.config/a"})
}

func TestLocalConfigLinkOverride(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "repo.conf"), "repo")
	write(t, filepath.Join(repo, "local.conf"), "local")

	p := buildMerged(t, repo, home,
		"[links]\n\"~/.tool.conf\" = \"repo.conf\"",
		"[links]\n\"~/.tool.conf\" = \"local.conf\"")
	want(t, names(p, home), []string{"create ~/.tool.conf"})
	run(t, p, repo)
	if got, want := resolved(t, filepath.Join(home, ".tool.conf")), resolved(t, filepath.Join(repo, "local.conf")); got != want {
		t.Fatalf("link resolves to %s, want the local override %s", got, want)
	}
}

func TestOptionalConfigLinkMayOverlapDefaultLink(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "a.conf"), "a")
	write(t, filepath.Join(repo, "b.conf"), "b")
	cfg, err := manifest.Parse("[links]\n\"~/.tool.conf\" = \"a.conf\"\n\n[optional.work.links]\n\"~/.tool.conf\" = \"b.conf\"\n[optional.work]")
	if err != nil {
		t.Fatal(err)
	}
	p, err := buildPlan(repo, home, cfg)
	if err != nil {
		t.Fatal(err)
	}
	want(t, names(p, home), []string{"create ~/.tool.conf"})
	if got := p.Actions[0].Source; got != filepath.Join(repo, "a.conf") {
		t.Fatalf("source = %q, want a.conf", got)
	}
	_, err = buildPlan(repo, home, cfg, func(s *plan.RepoSpec) { s.With = []string{"work"} })
	if err == nil || !strings.Contains(err.Error(), "links") || !strings.Contains(err.Error(), "optional.work") {
		t.Fatalf("duplicate target error = %v, want both owners", err)
	}
}

func TestConfigLinkDuplicatePackageTarget(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "a", "dot-tool.conf"), "a")
	write(t, filepath.Join(repo, "b.conf"), "b")
	cfg, err := manifest.Parse("[links]\n\"~/.tool.conf\" = \"b.conf\"")
	if err != nil {
		t.Fatal(err)
	}
	_, err = buildPlan(repo, home, cfg)
	if err == nil || !strings.Contains(err.Error(), "links") || !strings.Contains(err.Error(), "a") {
		t.Fatalf("duplicate target error = %v, want both owners", err)
	}
}

func TestConfigLinkPrune(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "tool.conf"), "x")
	ext := filepath.Join(t.TempDir(), "outside.conf")
	write(t, ext, "x")
	cfg := "[links]\n\"~/.tool.conf\" = \"tool.conf\"\n\"~/.outside.conf\" = \"" + ext + "\""

	p := build(t, repo, home, cfg)
	run(t, p, repo)

	// Both links are in the full plan: nothing is pruned.
	p = build(t, repo, home, cfg)
	if p.HasChanges() || p.HasConflicts() {
		t.Fatalf("second run is not a no-op: %v", names(p, home))
	}

	// Dropping the outside link from the config stops managing it: prune never
	// touches a link that points outside the repo.
	p = build(t, repo, home, "[links]\n\"~/.tool.conf\" = \"tool.conf\"")
	if slices.Contains(names(p, home), "prune ~/.outside.conf") {
		t.Fatalf("outside link pruned: %v", names(p, home))
	}
	run(t, p, repo)
	if _, err := os.Lstat(filepath.Join(home, ".outside.conf")); err != nil {
		t.Fatalf("outside link removed: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(home, ".tool.conf")); err != nil {
		t.Fatalf("repo-sourced config link removed: %v", err)
	}
}

func TestConfigLinkIdempotent(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "tool.conf"), "x")
	ext := filepath.Join(t.TempDir(), "outside.conf")
	write(t, ext, "x")
	cfg := "[links]\n\"~/.tool.conf\" = \"tool.conf\"\n\"~/.outside.conf\" = \"" + ext + "\""
	run(t, build(t, repo, home, cfg), repo)
	p := build(t, repo, home, cfg)
	if p.HasChanges() || p.HasConflicts() {
		t.Fatalf("second run is not a no-op: %v", names(p, home))
	}
}

// buildRepos builds a plan over several repos, each with its own config text.
func buildRepos(t *testing.T, home string, repos map[string]string, opts ...func(*plan.RepoSpec)) *plan.Plan {
	t.Helper()
	roots := make([]string, 0, len(repos))
	for root := range repos {
		roots = append(roots, root)
	}
	sort.Strings(roots)
	var specs []plan.RepoSpec
	for _, root := range roots {
		cfg, err := manifest.Parse(repos[root])
		if err != nil {
			t.Fatalf("parse config for %s: %v", root, err)
		}
		spec := plan.RepoSpec{Root: root, Config: cfg}
		for _, f := range opts {
			f(&spec)
		}
		specs = append(specs, spec)
	}
	p, err := plan.Build(plan.Options{Repos: specs, Home: home, Converge: true})
	if err != nil {
		t.Fatalf("build plan: %v", err)
	}
	return p
}

func TestMultiRepoFoldsAcrossRepos(t *testing.T) {
	home := t.TempDir()
	repoA, repoB := t.TempDir(), t.TempDir()
	write(t, filepath.Join(repoA, "pa", "dot-config", "common", "a.conf"), "a")
	write(t, filepath.Join(repoB, "pb", "dot-config", "common", "b.conf"), "b")

	p := buildRepos(t, home, map[string]string{repoA: "", repoB: ""})
	want(t, names(p, home), []string{
		"create ~/.config",
		"create ~/.config/common",
		"create ~/.config/common/a.conf",
		"create ~/.config/common/b.conf",
	})
}

func TestMultiRepoDuplicateTarget(t *testing.T) {
	home := t.TempDir()
	repoA, repoB := t.TempDir(), t.TempDir()
	write(t, filepath.Join(repoA, "same", "dot-config", "same", "x"), "a")
	write(t, filepath.Join(repoB, "same", "dot-config", "same", "x"), "b")

	cfgA, _ := manifest.Parse("")
	cfgB, _ := manifest.Parse("")
	_, err := plan.Build(plan.Options{Repos: []plan.RepoSpec{
		{Root: repoA, Config: cfgA},
		{Root: repoB, Config: cfgB},
	}, Home: home})
	if err == nil || !strings.Contains(err.Error(), "duplicate target") {
		t.Fatalf("expected a duplicate target error, got %v", err)
	}
	// Both owners are named, with their repos, since the names collide.
	if !strings.Contains(err.Error(), "same in") {
		t.Fatalf("duplicate target error = %v, want the repo-qualified owners", err)
	}
}

func TestMultiRepoLinksStayRelative(t *testing.T) {
	home := t.TempDir()
	repoA, repoB := t.TempDir(), t.TempDir()
	write(t, filepath.Join(repoA, "pa", "dot-a", "x"), "a")
	write(t, filepath.Join(repoB, "pb", "dot-b", "y"), "b")

	p := buildRepos(t, home, map[string]string{repoA: "", repoB: ""})
	run(t, p, repoA, repoB)
	for target, want := range map[string]string{
		filepath.Join(home, ".a"): filepath.Join(repoA, "pa", "dot-a"),
		filepath.Join(home, ".b"): filepath.Join(repoB, "pb", "dot-b"),
	} {
		got := readlink(t, target)
		if filepath.IsAbs(got) {
			t.Errorf("readlink %s = %s, want a relative link", target, got)
		}
		if resolved := filepath.Join(filepath.Dir(target), got); resolved != want {
			t.Errorf("readlink %s resolves to %s, want %s", target, resolved, want)
		}
	}
}

func TestMultiRepoPrune(t *testing.T) {
	home := t.TempDir()
	repoA, repoB := t.TempDir(), t.TempDir()
	write(t, filepath.Join(repoA, "pa", "dot-keep", "x"), "a")
	write(t, filepath.Join(repoB, "pb", "dot-other", "y"), "b")

	// Deploy repo A first.
	p := buildRepos(t, home, map[string]string{repoA: ""})
	run(t, p, repoA)
	stale := filepath.Join(home, ".keep")
	if _, err := os.Lstat(stale); err != nil {
		t.Fatalf("repo A link missing: %v", err)
	}

	// A run that only knows repo B treats A's link as foreign and keeps it.
	p = buildRepos(t, home, map[string]string{repoB: ""})
	run(t, p, repoB)
	if _, err := os.Lstat(stale); err != nil {
		t.Fatalf("single-repo run pruned another repo's link: %v", err)
	}

	// Drop repo A's package: a combined run knows both roots and prunes the
	// stale link.
	if err := os.RemoveAll(filepath.Join(repoA, "pa")); err != nil {
		t.Fatal(err)
	}
	p = buildRepos(t, home, map[string]string{repoA: "", repoB: ""})
	run(t, p, repoA, repoB)
	if _, err := os.Lstat(stale); !os.IsNotExist(err) {
		t.Fatalf("combined run did not prune the stale link: %v", err)
	}
}

func TestMultiRepoSelectionIsPerRepo(t *testing.T) {
	home := t.TempDir()
	repoA, repoB := t.TempDir(), t.TempDir()
	write(t, filepath.Join(repoA, "nvim", "dot-nvimrc"), "a")
	write(t, filepath.Join(repoA, "other", "dot-other"), "a")
	write(t, filepath.Join(repoA, "work", "demo", "dot-demo"), "a")
	write(t, filepath.Join(repoB, "git", "dot-gitconfig"), "b")
	write(t, filepath.Join(repoB, "work", "extra", "dot-extra"), "b")

	cfg, _ := manifest.Parse("[optional.work]")
	p, err := plan.Build(plan.Options{Repos: []plan.RepoSpec{
		{Root: repoA, Config: cfg, With: []string{"work"}},
		{Root: repoB, Config: cfg},
	}, Home: home})
	if err != nil {
		t.Fatal(err)
	}
	// Repo A adds its work group; repo B keeps only its defaults.
	want(t, names(p, home), []string{"create ~/.demo", "create ~/.gitconfig", "create ~/.nvimrc", "create ~/.other"})
}

func adoptOpt(o *buildOpts) { o.Adopt = true }

func TestAdoptFile(t *testing.T) {
	repo, home := setup(t)
	source := filepath.Join(repo, "git", "dot-gitconfig")
	write(t, source, "repo")
	commitAdoptFixture(t, repo)
	target := filepath.Join(home, ".gitconfig")
	write(t, target, "home")

	// Without --adopt the real file stays a conflict.
	p := build(t, repo, home, "")
	want(t, names(p, home), []string{"conflict ~/.gitconfig"})

	p = build(t, repo, home, "", adoptOpt)
	want(t, names(p, home), []string{"adopt ~/.gitconfig"})
	run(t, p, repo)

	info, err := os.Lstat(target)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("~/.gitconfig is not a link: %v %v", info, err)
	}
	if got, want := resolved(t, target), resolved(t, source); got != want {
		t.Fatalf("link resolves to %s, want %s", got, want)
	}
	if data, err := os.ReadFile(source); err != nil || string(data) != "home" {
		t.Fatalf("repo source = %q %v, want the adopted home content", data, err)
	}

	// Idempotent afterwards.
	p = build(t, repo, home, "", adoptOpt)
	if p.HasChanges() || p.HasConflicts() {
		t.Fatalf("second run is not a no-op: %v", names(p, home))
	}
}

func TestAdoptDir(t *testing.T) {
	repo, home := setup(t)
	source := filepath.Join(repo, "nvim", "dot-demo")
	// A colliding file and a repo-only file.
	write(t, filepath.Join(source, "nvim", "init.lua"), "repo init")
	write(t, filepath.Join(source, "nvim", "only-repo.lua"), "repo only")
	commitAdoptFixture(t, repo)

	target := filepath.Join(home, ".demo")
	write(t, filepath.Join(target, "nvim", "init.lua"), "home init")
	write(t, filepath.Join(target, "extra.conf"), "extra")

	p := build(t, repo, home, "", adoptOpt)
	want(t, names(p, home), []string{"adopt ~/.demo"})
	run(t, p, repo)

	info, err := os.Lstat(target)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("~/.demo is not a link: %v %v", info, err)
	}
	// The home copy wins on a collision; repo-only files survive.
	if data, err := os.ReadFile(filepath.Join(source, "nvim", "init.lua")); err != nil || string(data) != "home init" {
		t.Fatalf("collision = %q %v, want the adopted home content", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(source, "nvim", "only-repo.lua")); err != nil || string(data) != "repo only" {
		t.Fatalf("repo-only file = %q %v, want it kept", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(source, "extra.conf")); err != nil || string(data) != "extra" {
		t.Fatalf("extra file = %q %v, want it adopted", data, err)
	}
}

func TestAdoptTypeMismatch(t *testing.T) {
	repo, home := setup(t)
	source := filepath.Join(repo, "nvim", "dot-config")
	write(t, filepath.Join(source, "nvim", "x"), "repo file")
	target := filepath.Join(home, ".config")
	write(t, filepath.Join(target, "nvim", "x", "nested"), "home dir")

	p := build(t, repo, home, "", adoptOpt)
	res := apply.Run(p, []string{repo})
	if res.Conflicts != 1 || len(res.Errors) != 0 {
		t.Fatalf("expected a plan-time type-mismatch conflict, got %v", res)
	}
	// Nothing moved: the repo file and the home directory are both intact.
	if info, err := os.Lstat(filepath.Join(source, "nvim", "x")); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("repo source changed: %v %v", info, err)
	}
	if info, err := os.Lstat(filepath.Join(target, "nvim", "x")); err != nil || !info.IsDir() {
		t.Fatalf("home target changed: %v %v", info, err)
	}
}

func TestAdoptNeverSymlinks(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "git", "dot-gitconfig"), "repo")
	target := filepath.Join(home, ".gitconfig")
	foreign := filepath.Join(t.TempDir(), "foreign")
	write(t, foreign, "foreign")
	symlink(t, foreign, target)

	p := build(t, repo, home, "", adoptOpt)
	want(t, names(p, home), []string{"conflict ~/.gitconfig"})
	res := run(t, p, repo)
	if res.Conflicts != 1 {
		t.Fatalf("conflicts = %d, want 1", res.Conflicts)
	}
	if got := resolved(t, target); got != resolved(t, foreign) {
		t.Fatalf("foreign link changed to %s", got)
	}
	if data, err := os.ReadFile(foreign); err != nil || string(data) != "foreign" {
		t.Fatalf("foreign source changed: %q %v", data, err)
	}

	// One of our links at the wrong place is still relinked, not adopted.
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	symlink(t, filepath.Join(repo, "other"), target)
	p = build(t, repo, home, "", adoptOpt)
	want(t, names(p, home), []string{"relink ~/.gitconfig"})
}

// A real directory left holding our own links (here after package b leaves a
// shared directory) must not have those links merged over the repo's files.
func TestAdoptSkipsOwnLinks(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "a", "dot-demo", "app", "a"), "repo a")
	write(t, filepath.Join(repo, "b", "dot-demo", "app", "b"), "repo b")
	run(t, build(t, repo, home, ""), repo)

	// Package b goes away and the user drops a real file into the real dir.
	if err := os.RemoveAll(filepath.Join(repo, "b")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(home, ".demo", "app", "extra"), "home extra")

	p := build(t, repo, home, "", adoptOpt)
	want(t, names(p, home), []string{"adopt ~/.demo"})
	run(t, p, repo)

	source := filepath.Join(repo, "a", "dot-demo", "app")
	info, err := os.Lstat(filepath.Join(source, "a"))
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("repo file replaced: %v %v", info, err)
	}
	if data, _ := os.ReadFile(filepath.Join(source, "a")); string(data) != "repo a" {
		t.Fatalf("repo file = %q, want it kept", data)
	}
	if _, err := os.Lstat(filepath.Join(source, "b")); !os.IsNotExist(err) {
		t.Fatalf("stale link b was adopted into the repo: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(source, "extra")); err != nil || string(data) != "home extra" {
		t.Fatalf("extra = %q %v, want it adopted", data, err)
	}
	if got, want := resolved(t, filepath.Join(home, ".demo")), resolved(t, filepath.Join(repo, "a", "dot-demo")); got != want {
		t.Fatalf("~/.demo resolves to %s, want %s", got, want)
	}
	p = build(t, repo, home, "")
	if p.HasChanges() || p.HasConflicts() {
		t.Fatalf("second run is not a no-op: %v", names(p, home))
	}
}

func TestPendingPlansBeforeMove(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "git", "dot-config", "git", "config"), "git")
	write(t, filepath.Join(home, ".config", "demo", "a.conf"), "a")
	target := filepath.Join(home, ".config", "demo")
	source := filepath.Join(repo, "demo", "dot-config", "demo")

	p, err := plan.Build(plan.Options{
		Repos:    []plan.RepoSpec{{Root: repo}},
		Home:     home,
		Packages: []string{"demo"},
		Pending:  &plan.Pending{Target: target, Source: source},
	})
	if err != nil {
		t.Fatal(err)
	}
	// demo shares ~/.config with git, so ~/.config is real and demo's
	// directory is adopted whole; nothing on disk changed yet.
	var adopted bool
	for _, a := range p.Actions {
		if a.IsConflict() {
			t.Fatalf("unexpected conflict: %+v", a)
		}
		if a.Type == plan.Adopt && a.Target == target && a.Source == source {
			adopted = true
		}
	}
	if !adopted {
		t.Fatalf("no adopt of %s: %+v", target, p.Actions)
	}
	if _, err := os.Lstat(filepath.Join(repo, "demo")); err == nil {
		t.Fatal("planning created the package")
	}
}

func TestOptionalGroupsMayOverlap(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "mac", "tool-mac", "dot-config", "tool", "conf"), "mac")
	write(t, filepath.Join(repo, "linux", "tool-linux", "dot-config", "tool", "conf"), "linux")
	write(t, filepath.Join(repo, "mac.conf"), "mac")
	write(t, filepath.Join(repo, "linux.conf"), "linux")
	cfg := "[optional.mac]\n[optional.mac.links]\n\"~/.tool.conf\" = \"mac.conf\"\n" +
		"[optional.linux]\n[optional.linux.links]\n\"~/.tool.conf\" = \"linux.conf\"\n"

	// Neither group selected: nothing deploys and nothing collides.
	want(t, names(build(t, repo, home, cfg), home), nil)

	run(t, build(t, repo, home, cfg, func(o *buildOpts) { o.With = []string{"linux"} }), repo)
	if got := resolved(t, filepath.Join(home, ".config", "tool", "conf")); got != resolved(t, filepath.Join(repo, "linux", "tool-linux", "dot-config", "tool", "conf")) {
		t.Fatalf("conf resolves to %s, want the linux package", got)
	}
	if got := resolved(t, filepath.Join(home, ".tool.conf")); got != resolved(t, filepath.Join(repo, "linux.conf")) {
		t.Fatalf(".tool.conf resolves to %s, want linux.conf", got)
	}
	p := build(t, repo, home, cfg, func(o *buildOpts) { o.With = []string{"linux"} })
	if p.HasChanges() || p.HasConflicts() {
		t.Fatalf("second run is not a no-op: %v", names(p, home))
	}

	// Switching groups relinks the contested targets.
	p = build(t, repo, home, cfg, func(o *buildOpts) { o.With = []string{"mac"} })
	want(t, names(p, home), []string{"relink ~/.config/tool/conf", "relink ~/.tool.conf"})

	// Selecting both is a duplicate target naming both owners.
	parsed, err := manifest.Parse(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, err = buildPlan(repo, home, parsed, func(s *plan.RepoSpec) { s.With = []string{"all"} })
	if err == nil || !strings.Contains(err.Error(), "duplicate target") {
		t.Fatalf("expected a duplicate target error, got %v", err)
	}
}

func TestOptionalGroupMayOverlapDefaultPackage(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "base", "dot-tool.conf"), "base")
	write(t, filepath.Join(repo, "work", "tool", "dot-tool.conf"), "work")
	const config = "[optional.work]"
	p := build(t, repo, home, config)
	want(t, names(p, home), []string{"create ~/.tool.conf"})
	if got := p.Actions[0].Source; got != filepath.Join(repo, "base", "dot-tool.conf") {
		t.Fatalf("source = %q, want base package", got)
	}
	cfg, err := manifest.Parse(config)
	if err != nil {
		t.Fatal(err)
	}
	_, err = buildPlan(repo, home, cfg, func(s *plan.RepoSpec) { s.With = []string{"work"} })
	if err == nil || !strings.Contains(err.Error(), "duplicate target ~/.tool.conf (from base and tool)") {
		t.Fatalf("duplicate target error = %v, want both owners", err)
	}
}

func TestInactiveOptionalGroupCannotOverlapMachineWideLink(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "work", "tool", "dot-tool.conf"), "work")
	cfg, err := manifest.Parse("[optional.work]")
	if err != nil {
		t.Fatal(err)
	}
	_, err = plan.Build(plan.Options{
		Repos:      []plan.RepoSpec{{Root: repo, Config: cfg}},
		Home:       home,
		LocalLinks: map[string]string{"~/.tool.conf": "~/source.conf"},
	})
	if err == nil || !strings.Contains(err.Error(), "duplicate target ~/.tool.conf (from tool and local [links])") {
		t.Fatalf("duplicate target error = %v, want both owners", err)
	}
}

func TestOptionalGroupMayOverlapDefaultPackageAcrossRepos(t *testing.T) {
	baseRepo, home := setup(t)
	workRepo := t.TempDir()
	base := filepath.Join(baseRepo, "base", "dot-config", "tool", "conf")
	work := filepath.Join(workRepo, "work", "tool", "dot-config", "tool", "conf")
	write(t, base, "base")
	write(t, work, "work")
	cfg, err := manifest.Parse("[optional.work]")
	if err != nil {
		t.Fatal(err)
	}
	// Discover the optional contender first. Default selection must still
	// choose the default package and fold both into real directories.
	opts := plan.Options{Home: home, Repos: []plan.RepoSpec{{Root: workRepo, Config: cfg}, {Root: baseRepo}}}
	p, err := plan.Build(opts)
	if err != nil {
		t.Fatal(err)
	}
	want(t, names(p, home), []string{"create ~/.config", "create ~/.config/tool", "create ~/.config/tool/conf"})
	run(t, p, workRepo, baseRepo)
	target := filepath.Join(home, ".config", "tool", "conf")
	if got := resolved(t, target); got != resolved(t, base) {
		t.Fatalf("default link = %q, want %q", got, base)
	}

	opts.Packages = []string{"work"}
	p, err = plan.Build(opts)
	if err != nil {
		t.Fatal(err)
	}
	want(t, names(p, home), []string{"conflict ~/.config/tool/conf"})
	// An explicit selection cannot displace the base package. Unlink it before
	// installing a different claimant at the same path.
	opts.Packages = []string{"base"}
	p, err = plan.Unlink(opts)
	if err != nil {
		t.Fatal(err)
	}
	run(t, p, workRepo, baseRepo)
	opts.Packages = []string{"work"}
	p, err = plan.Build(opts)
	if err != nil {
		t.Fatal(err)
	}
	run(t, p, workRepo, baseRepo)
	if got := resolved(t, target); got != resolved(t, work) {
		t.Fatalf("optional link = %q, want %q", got, work)
	}

	// A subset run that scans the same directory must not prune the overlap.
	write(t, filepath.Join(baseRepo, "extra", "dot-config", "tool", "extra"), "extra")
	opts.Packages = []string{"extra"}
	p, err = plan.Build(opts)
	if err != nil {
		t.Fatal(err)
	}
	want(t, names(p, home), []string{"create ~/.config/tool/extra"})

	opts.Packages = nil
	opts.With = []string{"work"}
	_, err = plan.Build(opts)
	if err == nil || !strings.Contains(err.Error(), "duplicate target ~/.config/tool/conf") ||
		!strings.Contains(err.Error(), "tool in "+workRepo) || !strings.Contains(err.Error(), "base in "+baseRepo) {
		t.Fatalf("duplicate target error = %v, want both repo-qualified owners", err)
	}
}

func TestOptionalGroupOverlapUnlink(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "a.conf"), "a")
	write(t, filepath.Join(repo, "b.conf"), "b")
	cfg := "[optional.a.links]\n\"~/.tool.conf\" = \"a.conf\"\n[optional.b.links]\n\"~/.tool.conf\" = \"b.conf\"\n"
	run(t, build(t, repo, home, cfg, func(o *buildOpts) { o.With = []string{"b"} }), repo)

	parsed, err := manifest.Parse(cfg)
	if err != nil {
		t.Fatal(err)
	}
	opts := plan.Options{Repos: []plan.RepoSpec{{Root: repo, Config: parsed}}, Home: home}
	opts.Packages = []string{"a"}
	p, err := plan.Unlink(opts)
	if err != nil {
		t.Fatal(err)
	}
	want(t, names(p, home), nil)
	opts.Packages = []string{"b"}
	if p, err = plan.Unlink(opts); err != nil {
		t.Fatal(err)
	}
	want(t, names(p, home), []string{"unlink ~/.tool.conf"})
}
