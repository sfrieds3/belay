package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// setupInit makes an isolated $HOME with a repo inside it and returns the
// repo and the local config path init writes.
func setupInit(t *testing.T) (home, repo, config string) {
	t.Helper()
	root := t.TempDir()
	home = filepath.Join(root, "home")
	repo = filepath.Join(home, "demo-dotfiles")
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	mkdir(t, filepath.Join(repo, ".git"))
	write(t, filepath.Join(repo, "demo", "dot-demorc"), "demo")
	t.Chdir(home)
	return home, repo, filepath.Join(home, ".config", "belay", "config.toml")
}

func assertNotDeployed(t *testing.T, home string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(home, ".demorc")); !os.IsNotExist(err) {
		t.Fatalf("init deployed: %v", err)
	}
}

func TestInitFirstRun(t *testing.T) {
	home, repo, config := setupInit(t)
	t.Chdir(filepath.Join(repo, "demo"))

	code, out, stderr := exec(t, "init", "-n")
	if code != 1 || !strings.Contains(out, `repos = ["~/demo-dotfiles"]`) {
		t.Fatalf("init -n = %d (out=%q stderr=%q)", code, out, stderr)
	}
	if exists(filepath.Dir(config)) {
		t.Fatal("init -n wrote")
	}

	code, out, stderr = exec(t, "init")
	if code != 0 || !strings.Contains(out, "next: belay -n") {
		t.Fatalf("init = %d (out=%q stderr=%q)", code, out, stderr)
	}
	if got := readFile(t, config); got != "repos = [\"~/demo-dotfiles\"]\n" {
		t.Fatalf("config = %q", got)
	}
	assertNotDeployed(t, home)

	// A bare run now works from anywhere.
	t.Chdir(t.TempDir())
	if code, out, stderr := exec(t, "-n"); code != 1 || !strings.Contains(out, "+ ~/.demorc") {
		t.Fatalf("belay -n after init = %d (out=%q stderr=%q)", code, out, stderr)
	}

	// Rerunning changes nothing, with or without -n.
	for _, args := range [][]string{{"init", repo}, {"init", "-n", "~/demo-dotfiles"}} {
		before := readFile(t, config)
		code, out, stderr := exec(t, args...)
		if code != 0 || !strings.Contains(out, "already") || readFile(t, config) != before {
			t.Errorf("%v = %d (out=%q stderr=%q)", args, code, out, stderr)
		}
	}
}

func TestInitKeepsExistingConfig(t *testing.T) {
	_, repo, config := setupInit(t)
	const existing = "# my machine\nskip = ['*.swp']   # keep me\n\n[links]\n\"~/.tool\"   =   \"~/tool\"\n"
	write(t, config, existing)
	if err := os.Chmod(config, 0o600); err != nil {
		t.Fatal(err)
	}

	code, out, stderr := exec(t, "init", repo)
	if code != 0 {
		t.Fatalf("init = %d (out=%q stderr=%q)", code, out, stderr)
	}
	if got, want := readFile(t, config), "repos = [\"~/demo-dotfiles\"]\n"+existing; got != want {
		t.Fatalf("config = %q, want %q", got, want)
	}
	if info, err := os.Stat(config); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v %v", info.Mode(), err)
	}
}

func TestInitFollowsConfigSymlink(t *testing.T) {
	home, repo, config := setupInit(t)
	real := filepath.Join(home, "private", "belay.toml")
	write(t, real, "# linked\n")
	symlink(t, real, config)

	if code, out, stderr := exec(t, "init", repo); code != 0 {
		t.Fatalf("init = %d (out=%q stderr=%q)", code, out, stderr)
	}
	if !isLink(config) || readFile(t, real) != "repos = [\"~/demo-dotfiles\"]\n# linked\n" {
		t.Fatalf("symlinked config not kept: %q", readFile(t, real))
	}
}

// When an edit would need existing lines rewritten, init prints it instead.
func TestInitPrintsWhatItCannotAppend(t *testing.T) {
	for name, tt := range map[string]struct {
		config string
		args   []string
		want   []string
	}{
		"other repos": {
			config: "repos = [\n  \"~/other\", # keep\n]\n",
			want:   []string{`repos = ["~/other", "~/demo-dotfiles"]`},
		},
		"other repo key": {
			config: "repo = \"~/other\"\n",
			want:   []string{`repos = ["~/other", "~/demo-dotfiles"]`},
		},
		"profile repos": {
			config: "profile = 'work'\n[profiles.work]\nrepos = ['~/other']\n",
			want:   []string{"[profiles.work]", `repos = ["~/other", "~/demo-dotfiles"]`},
		},
		"other profile": {
			config: "profile = 'work'\n[profiles.work]\n[profiles.play]\n",
			args:   []string{"-p", "play"},
			want:   []string{`profile = "play"`, `repos = ["~/demo-dotfiles"]`},
		},
		"byte order mark": {
			config: "\ufeff# windows\n",
			want:   []string{`repos = ["~/demo-dotfiles"]`},
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, repo, config := setupInit(t)
			write(t, config, tt.config)
			for _, check := range [][]string{nil, {"-n"}} {
				args := append(append([]string{"init", repo}, tt.args...), check...)
				code, out, stderr := exec(t, args...)
				if code != 2 {
					t.Fatalf("%v = %d, want 2 (out=%q stderr=%q)", args, code, out, stderr)
				}
				for _, want := range tt.want {
					if !strings.Contains(out, want) {
						t.Errorf("%v output missing %q: %q", args, want, out)
					}
				}
				if got := readFile(t, config); got != tt.config {
					t.Fatalf("config rewritten: %q", got)
				}
			}
		})
	}
}

func TestInitLeavesGeneratedConfigAlone(t *testing.T) {
	home, repo, config := setupInit(t)
	generated := filepath.Join(home, "other", "belay", ".belay", "generated", "config.toml")
	write(t, generated, "# rendered\n")
	symlink(t, generated, config)

	code, out, stderr := exec(t, "init", repo)
	if code != 2 || readFile(t, generated) != "# rendered\n" {
		t.Fatalf("init = %d (out=%q stderr=%q)", code, out, stderr)
	}
}

func TestInitProfiles(t *testing.T) {
	home, repo, config := setupInit(t)
	write(t, filepath.Join(repo, ".belay", "config.toml"), "[profiles.play]\n[profiles.work]\n")

	code, out, stderr := exec(t, "init", "-n", repo)
	if code != 1 || !strings.Contains(out, "profiles: play, work") || !strings.Contains(out, "-p NAME") {
		t.Fatalf("init -n = %d (out=%q stderr=%q)", code, out, stderr)
	}
	code, _, stderr = exec(t, "init", repo, "-p", "nope")
	if code != 2 || !strings.Contains(stderr, `unknown profile "nope"`) || exists(config) {
		t.Fatalf("unknown profile = %d %q", code, stderr)
	}

	if code, out, stderr := exec(t, "init", repo); code != 0 || !strings.Contains(out, "profiles: play, work") {
		t.Fatalf("init = %d (out=%q stderr=%q)", code, out, stderr)
	}
	// Picking a profile later appends it.
	if code, out, stderr := exec(t, "init", repo, "-p", "work"); code != 0 {
		t.Fatalf("init -p = %d (out=%q stderr=%q)", code, out, stderr)
	}
	want := "profile = \"work\"\nrepos = [\"~/demo-dotfiles\"]\n"
	if got := readFile(t, config); got != want {
		t.Fatalf("config = %q, want %q", got, want)
	}
	code, out, _ = exec(t, "init", repo, "-p", "work")
	if code != 0 || !strings.Contains(out, "already") || strings.Contains(out, "-p NAME") || readFile(t, config) != want {
		t.Fatalf("rerun = %d %q", code, out)
	}
	assertNotDeployed(t, home)
}

func TestInitRepoChecks(t *testing.T) {
	home, repo, config := setupInit(t)
	project := filepath.Join(home, "project")
	mkdir(t, filepath.Join(project, ".git"))
	broken := filepath.Join(home, "broken")
	write(t, filepath.Join(broken, ".belay", "config.toml"), "[broken")

	for name, tt := range map[string]struct {
		cwd, want string
		args      []string
	}{
		"home":                   {home, "is home or a parent of it", []string{home}},
		"parent of home":         {home, "is home or a parent of it", []string{filepath.Dir(home)}},
		"no git root":            {home, "not in a git repository", nil},
		"git root without files": {project, "belay init " + project, nil},
		"missing directory":      {home, "missing", []string{"missing"}},
		"empty argument":         {repo, "empty repo path", []string{""}},
		"invalid repo config":    {home, "parse", []string{broken}},
		"two directories":        {home, "usage:", []string{repo, repo}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Chdir(tt.cwd)
			code, out, stderr := exec(t, append([]string{"init"}, tt.args...)...)
			if code != 2 || !strings.Contains(strings.ToLower(stderr), strings.ToLower(tt.want)) {
				t.Errorf("init %v = %d, want 2 with %q (out=%q stderr=%q)", tt.args, code, tt.want, out, stderr)
			}
			if exists(config) {
				t.Fatal("a refused init wrote")
			}
		})
	}

	// An explicit empty directory is a new repo.
	if code, out, stderr := exec(t, "init", project); code != 0 {
		t.Fatalf("init empty repo = %d (out=%q stderr=%q)", code, out, stderr)
	}
}

func TestInitInvalidLocalConfig(t *testing.T) {
	_, repo, config := setupInit(t)
	write(t, config, "repos = [")
	code, _, stderr := exec(t, "init", repo)
	if code != 2 || !strings.Contains(stderr, config) || readFile(t, config) != "repos = [" {
		t.Fatalf("init = %d %q", code, stderr)
	}
}

func TestInitLocalConfigFlag(t *testing.T) {
	home, repo, config := setupInit(t)
	other := filepath.Join(home, "other.toml")
	code, out, stderr := exec(t, "init", repo, "--local-config", other)
	if code != 0 || !strings.Contains(out, "next: belay -n --local-config "+other) || exists(config) || !exists(other) {
		t.Fatalf("init = %d (out=%q stderr=%q)", code, out, stderr)
	}
}
