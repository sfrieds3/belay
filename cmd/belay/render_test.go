package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSecretsAreRedactedInDiffs(t *testing.T) {
	repo, home := setupCLI(t)
	common := []string{"-C", repo, "--home", home}
	vars := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "belay", "vars")
	// The secret file wins over the plain one beside it.
	write(t, filepath.Join(vars, "demo.toml"), "name = \"box\"\ntoken = \"placeholder\"\n")
	write(t, filepath.Join(vars, "demo.secret.toml"), "token = \"new-secret\"\n")
	tmpl := filepath.Join(repo, "git", "dot-demorc.tmpl")
	write(t, tmpl, "name = {{ .Vars.demo.name }}\ntoken = {{ .Vars.demo.token }}\n")
	if code, _, errs := exec(t, common...); code != 0 {
		t.Fatalf("deploy = %d %q", code, errs)
	}
	target := filepath.Join(home, ".demorc")
	// An older value, reformatted, as a tool that rewrites the file leaves it.
	write(t, target, "name = box\n\ttoken=old-secret\ncopy = new-secret\n")

	for _, args := range [][]string{nil, {"-n"}, {"status"}, {"diff"}, {"render", "--diff", "git"}} {
		_, out, _ := exec(t, append(common, args...)...)
		if strings.Contains(out, "old-secret") || strings.Contains(out, "new-secret") {
			t.Fatalf("%v printed a secret: %q", args, out)
		}
		if !strings.Contains(out, "-\ttoken=<redacted>") || !strings.Contains(out, "+token = <redacted>") || !strings.Contains(out, "name = box") {
			t.Fatalf("%v = %q", args, out)
		}
		_, out, _ = exec(t, append(append(common, "--show"), args...)...)
		if !strings.Contains(out, "old-secret") || !strings.Contains(out, "new-secret") {
			t.Fatalf("%v --show = %q", args, out)
		}
	}

	_, out, _ := exec(t, append(common, "render", "~/.demorc")...)
	if !strings.Contains(out, "token = new-secret") {
		t.Fatalf("render = %q", out)
	}

	// Transformed secrets, and templates that no longer say where they are.
	for name, text := range map[string]string{
		"transformed": "name = {{ .Vars.demo.name }}\n{{ if eq .Vars.demo.token \"new-secret\" }}key = new-{{ \"secret\" }}{{ end }}\n",
		"broken":      "{{ slice .Vars.demo.token 0 20 }}\n",
		"gone":        "",
	} {
		// A dropped line's old value is unrecognizable, so start over.
		if name == "transformed" {
			write(t, target, "name = box\nkey = edited\n")
		} else {
			write(t, target, "token=old-secret\n")
		}
		if text == "" {
			if err := os.Remove(tmpl); err != nil {
				t.Fatal(err)
			}
		} else {
			write(t, tmpl, text)
		}
		_, out, errs := exec(t, append(common, "diff")...)
		if strings.Contains(out+errs, "old-secret") || strings.Contains(out+errs, "new-secret") {
			t.Fatalf("%s template leaked: %q %q", name, out, errs)
		}
	}
}

func TestRenderCommand(t *testing.T) {
	repo, home := setupCLI(t)
	write(t, filepath.Join(repo, "git", "dot-gitconfig.tmpl"), "email = {{ .Vars.personal.email }}\n")
	write(t, filepath.Join(repo, ".belay", "vars", "personal.toml"), "email = \"repo@example.com\"\n")
	common := []string{"-C", repo, "--home", home}

	code, out, errs := exec(t, append([]string{"render"}, append(common, "~/.gitconfig")...)...)
	if code != 0 || out != "email = repo@example.com\n" {
		t.Fatalf("render = %d %q %q", code, out, errs)
	}

	// A package name renders every template it deploys.
	code, out, _ = exec(t, append([]string{"render"}, append(common, "git")...)...)
	if code != 0 || out != "email = repo@example.com\n" {
		t.Fatalf("render git = %d %q", code, out)
	}

	// Before deploying there is no generated file, so the diff is all additions.
	code, out, _ = exec(t, append([]string{"render", "--diff"}, append(common, "~/.gitconfig")...)...)
	if code != 0 || !strings.Contains(out, "+email = repo@example.com") {
		t.Fatalf("render --diff = %d %q", code, out)
	}

	// -n shows the pending render but writes nothing.
	if code, out, _ := exec(t, append(common, "-n")...); code != 1 || !strings.Contains(out, "~ "+filepath.Join(repo, "git", ".belay", "generated")) {
		t.Fatalf("-n = %d %q, want a pending render", code, out)
	}
	if _, err := os.Lstat(filepath.Join(repo, "git", ".belay", "generated")); !os.IsNotExist(err) {
		t.Fatalf("-n wrote the generated directory: %v", err)
	}
	if code, _, _ := exec(t, common...); code != 0 {
		t.Fatalf("deploy = %d", code)
	}
	// After deploying, rendering matches the generated file: no diff.
	code, out, _ = exec(t, append([]string{"render", "--diff"}, append(common, "~/.gitconfig")...)...)
	if code != 0 || out != "" {
		t.Fatalf("render --diff after deploy = %d %q, want no diff", code, out)
	}

	// An edit through the link shows in diff, under its conflict.
	target := filepath.Join(home, ".gitconfig")
	write(t, target, "email = local@example.com\n")
	code, out, _ = exec(t, append([]string{"diff"}, common...)...)
	if code != 2 || !strings.Contains(out, "-email = local@example.com\n+email = repo@example.com") {
		t.Fatalf("diff after edit = %d %q", code, out)
	}
	code, out, _ = exec(t, append([]string{"diff", "-q"}, common...)...)
	if code != 2 || out != "" {
		t.Fatalf("diff -q after edit = %d %q, want silence", code, out)
	}

	// Deploy, check and status show the same diff, unless quiet.
	for _, args := range [][]string{nil, {"-n"}, {"status"}} {
		code, out, _ = exec(t, append(args, common...)...)
		if code != 2 || !strings.Contains(out, "-email = local@example.com\n+email = repo@example.com") {
			t.Fatalf("%v after edit = %d %q", args, code, out)
		}
		_, out, _ = exec(t, append(append(args, "-q"), common...)...)
		if strings.Contains(out, "@@") {
			t.Fatalf("%v -q after edit printed a diff: %q", args, out)
		}
	}

	// An edit of only the final newline is still visible.
	write(t, target, "email = repo@example.com")
	_, out, _ = exec(t, append([]string{"diff"}, common...)...)
	if !strings.Contains(out, "\\ No newline at end of file") {
		t.Fatalf("diff after newline edit = %q", out)
	}
	write(t, target, "email = local@example.com\n")

	// A file saved over the link is what render --diff compares.
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	write(t, target, "email = replaced@example.com\n")
	code, out, _ = exec(t, append([]string{"render", "--diff"}, append(common, "~/.gitconfig")...)...)
	if code != 0 || !strings.Contains(out, "-email = replaced@example.com") {
		t.Fatalf("render --diff with a replaced link = %d %q", code, out)
	}

	// With the template gone, diff shows the edit that would be lost.
	if err := os.Remove(filepath.Join(repo, "git", "dot-gitconfig.tmpl")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(repo, "git", "dot-other"), "")
	code, out, _ = exec(t, append([]string{"diff"}, common...)...)
	if code != 2 || !strings.Contains(out, "-email = local@example.com") {
		t.Fatalf("diff with the template gone = %d %q", code, out)
	}
	write(t, filepath.Join(repo, "git", "dot-gitconfig.tmpl"), "email = {{ .Vars.personal.email }}\n")

	code, _, errs = exec(t, append([]string{"render"}, append(common, "~/.nope")...)...)
	if code != 2 || !strings.Contains(errs, "no template deploys to") {
		t.Fatalf("render unknown = %d %q", code, errs)
	}
}

func TestRenderIgnoresUnrelatedBrokenTemplate(t *testing.T) {
	repo, home := setupCLI(t)
	write(t, filepath.Join(repo, "git", "dot-gitconfig.tmpl"), "email = {{ .Vars.personal.email }}\n")
	write(t, filepath.Join(repo, ".belay", "vars", "personal.toml"), "email = \"repo@example.com\"\n")
	write(t, filepath.Join(repo, "nvim", "dot-broken.tmpl"), "{{ .Vars.nope.key }}")
	code, out, errs := exec(t, "render", "-C", repo, "--home", home, "~/.gitconfig")
	if code != 0 || out != "email = repo@example.com\n" {
		t.Fatalf("render with an unrelated broken template = %d %q %q", code, out, errs)
	}
}

func TestVarsDirs(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/cfg")
	got := varsDirs([]string{"/a", "/b"}, "", false)
	want := []string{"/a/.belay/vars", "/b/.belay/vars", "/cfg/belay/vars"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("varsDirs = %v, want %v (repos in run order, then local)", got, want)
	}
	got = varsDirs([]string{"/a"}, "/custom/config.toml", true)
	if len(got) != 1 || got[0] != "/a/.belay/vars" {
		t.Fatalf("varsDirs with --no-local = %v, want only the repo dir", got)
	}
	got = varsDirs(nil, "/custom/config.toml", false)
	if len(got) != 1 || got[0] != "/custom/vars" {
		t.Fatalf("varsDirs with --local-config = %v, want the file's dir", got)
	}
}

func TestVarsCommand(t *testing.T) {
	repo, home := setupCLI(t)
	write(t, filepath.Join(repo, ".belay", "vars", "personal.toml"), "email = \"repo@example.com\"\nname = \"Repo\"\n")
	write(t, filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "belay", "vars", "personal.toml"), "email = \"local@example.com\"\n")
	common := []string{"-C", repo, "--home", home}

	code, out, errs := exec(t, append([]string{"vars"}, common...)...)
	if code != 0 || out != "personal: email, name\n" {
		t.Fatalf("vars = %d %q %q", code, out, errs)
	}
	code, out, _ = exec(t, append([]string{"vars", "--show"}, common...)...)
	if code != 0 || out != "personal: email=local@example.com, name=Repo\n" {
		t.Fatalf("vars --show = %d %q", code, out)
	}
	code, out, _ = exec(t, append([]string{"vars", "--json"}, common...)...)
	if code != 0 || !strings.Contains(out, `"email":"\u003credacted\u003e"`) {
		t.Fatalf("vars --json = %d %q", code, out)
	}
}
