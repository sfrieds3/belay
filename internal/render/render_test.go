package render_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sfrieds3/belay/internal/render"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func ctx() render.Context {
	return render.Context{
		OS:       "darwin",
		Arch:     "arm64",
		Hostname: "box",
		User:     "demo",
		Home:     "/home/demo",
		Vars: map[string]map[string]any{
			"personal": {"email": "demo@example.com", "count": int64(3), "tags": []any{"a", "b"}},
		},
	}
}

func TestRenderText(t *testing.T) {
	text := "{{ .OS }}/{{ .Arch }} {{ .Vars.personal.email }}\n" +
		"{{ if eq .OS \"darwin\" }}mac{{ else }}other{{ end }}\n" +
		"{{ range .Vars.personal.tags }}{{ . }}{{ end }} {{ .Vars.personal.count }}"
	got, err := render.RenderText("demo.tmpl", text, ctx())
	if err != nil {
		t.Fatal(err)
	}
	want := "darwin/arm64 demo@example.com\nmac\nab 3"
	if string(got) != want {
		t.Fatalf("rendered %q, want %q", got, want)
	}
}

func TestRenderIsDeterministic(t *testing.T) {
	text := "{{ .Hostname }} {{ .Vars.personal.email }}"
	first, err := render.RenderText("demo.tmpl", text, ctx())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		next, err := render.RenderText("demo.tmpl", text, ctx())
		if err != nil {
			t.Fatal(err)
		}
		if string(next) != string(first) {
			t.Fatalf("run %d rendered %q, want %q", i, next, first)
		}
	}
}

func TestRenderMissingKeyIsAnError(t *testing.T) {
	_, err := render.RenderText("demo.tmpl", "{{ .Vars.personal.nope }}", ctx())
	if err == nil || !strings.Contains(err.Error(), `map has no entry for key "nope"`) {
		t.Fatalf("error = %v, want a missing key error", err)
	}
}

func TestRenderParseError(t *testing.T) {
	if _, err := render.RenderText("demo.tmpl", "{{ .OS", ctx()); err == nil {
		t.Fatal("expected a parse error")
	}
}

func TestRenderFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dot-conf.tmpl")
	write(t, path, "{{ .OS }}={{ .Vars.personal.email }}")
	got, err := render.Render(path, ctx())
	if err != nil {
		t.Fatal(err)
	}
	if want := "darwin=demo@example.com"; string(got) != want {
		t.Fatalf("rendered %q, want %q", got, want)
	}
}

func TestLoadVarsMerge(t *testing.T) {
	root := t.TempDir()
	repo, local := filepath.Join(root, "repo"), filepath.Join(root, "local")
	write(t, filepath.Join(repo, "personal.toml"), `
email = "repo@example.com"
name = "repo"
tags = ["repo"]
[git]
email = "git@example.com"
signing = true
`)
	write(t, filepath.Join(local, "personal.toml"), `
email = "local@example.com"
tags = ["local"]
[git]
email = "local-git@example.com"
`)
	write(t, filepath.Join(local, "work.toml"), `email = "work@example.com"`)
	write(t, filepath.Join(local, "notes.txt"), "ignored")

	sets, err := render.LoadVars(filepath.Join(root, "missing"), repo, local)
	if err != nil {
		t.Fatal(err)
	}
	personal := sets["personal"]
	if personal["email"] != "local@example.com" {
		t.Fatalf("email = %v, want the local override", personal["email"])
	}
	if personal["name"] != "repo" {
		t.Fatalf("name = %v, want the repo default", personal["name"])
	}
	if got := personal["tags"].([]any); len(got) != 1 || got[0] != "local" {
		t.Fatalf("tags = %v, want the local array to replace the repo one", got)
	}
	git, _ := personal["git"].(map[string]any)
	if git["email"] != "local-git@example.com" || git["signing"] != true {
		t.Fatalf("git = %v, want a deep merge of both tables", git)
	}
	if sets["work"]["email"] != "work@example.com" {
		t.Fatalf("work = %v, want a local-only set", sets["work"])
	}
	if _, ok := sets["notes"]; ok {
		t.Fatal("non-.toml files must be ignored")
	}
}

func TestLoadVarsMissingDirsAreEmpty(t *testing.T) {
	sets, err := render.LoadVars(filepath.Join(t.TempDir(), "nope"))
	if err != nil {
		t.Fatal(err)
	}
	if len(sets) != 0 {
		t.Fatalf("vars = %v, want none", sets)
	}
}

func TestLoadVarsMalformedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "personal.toml")
	write(t, path, "email = ")
	_, err := render.LoadVars(dir)
	if err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("error = %v, want one naming %s", err, path)
	}
}
