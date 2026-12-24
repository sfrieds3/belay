package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// setupHome makes an isolated $HOME holding a link that points inside it, which
// a run treating home as a repo would prune.
func setupHome(t *testing.T) (root, home, link string) {
	t.Helper()
	root = t.TempDir()
	home = filepath.Join(root, "home")
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "xdg"))
	write(t, filepath.Join(home, "extras", "vimrc"), "mine")
	link = filepath.Join(home, ".vimrc")
	symlink(t, filepath.Join(home, "extras", "vimrc"), link)
	return root, home, link
}

func symlink(t *testing.T, dest, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dest, path); err != nil {
		t.Fatal(err)
	}
}

func mkdir(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// everyCommand is one invocation of each command that resolves repos.
func everyCommand(home string) [][]string {
	return [][]string{
		nil,
		{"-n"},
		{"--names"},
		{"status"},
		{"diff"},
		{"unlink", "demo"},
		{"doctor"},
		{"vars"},
		{"render", "demo"},
		{"add", filepath.Join(home, ".demorc"), "demo"},
	}
}

func assertRefused(t *testing.T, home, link, want string, extra ...string) {
	t.Helper()
	write(t, filepath.Join(home, ".demorc"), "demo")
	for _, command := range everyCommand(home) {
		var args []string
		if len(command) > 0 && !strings.HasPrefix(command[0], "-") {
			args = append(append([]string{command[0]}, extra...), command[1:]...)
		} else {
			args = append(append(args, extra...), command...)
		}
		code, out, stderr := exec(t, args...)
		if code != 2 || !strings.Contains(stderr, want) {
			t.Errorf("belay %v = %d, want 2 with %q (out=%q stderr=%q)", args, code, want, out, stderr)
		}
	}
	if !isLink(link) {
		t.Fatal("a refused run removed a link in home")
	}
	if isLink(filepath.Join(home, ".demorc")) {
		t.Fatal("a refused run added a file")
	}
}

func TestNoRepoIsRefused(t *testing.T) {
	root, home, link := setupHome(t)
	for _, dir := range []string{home, mkdir(t, filepath.Join(root, "elsewhere"))} {
		t.Chdir(dir)
		assertRefused(t, home, link, "no dotfiles repo found; name one with -C DIR, or record one with belay init DIR")
	}
}

func TestHomeIsNeverARepo(t *testing.T) {
	const want = "is home or a parent of it"
	for name, setup := range map[string]func(t *testing.T, root, home string) []string{
		"-C home": func(t *testing.T, root, home string) []string {
			return []string{"-C", home}
		},
		"-C parent": func(t *testing.T, root, home string) []string {
			return []string{"-C", root}
		},
		"-C filesystem root": func(t *testing.T, root, home string) []string {
			return []string{"-C", string(filepath.Separator)}
		},
		"-C symlink to home": func(t *testing.T, root, home string) []string {
			symlink(t, home, filepath.Join(root, "alias"))
			return []string{"-C", filepath.Join(root, "alias")}
		},
		"--home is a symlink into the repo": func(t *testing.T, root, home string) []string {
			repo := filepath.Join(root, "repo")
			mkdir(t, filepath.Join(repo, "nested"))
			symlink(t, filepath.Join(repo, "nested"), filepath.Join(root, "other", "alias"))
			return []string{"-C", repo, "--home", filepath.Join(root, "other", "alias")}
		},
		"--home does not exist below a symlink": func(t *testing.T, root, home string) []string {
			repo := filepath.Join(root, "repo")
			mkdir(t, filepath.Join(repo, "nested"))
			symlink(t, filepath.Join(repo, "nested"), filepath.Join(root, "other", "alias"))
			return []string{"-C", repo, "--home", filepath.Join(root, "other", "alias", "new")}
		},
		"--home inside -C": func(t *testing.T, root, home string) []string {
			repo := filepath.Join(root, "repo")
			return []string{"-C", repo, "--home", mkdir(t, filepath.Join(repo, "home"))}
		},
		"local repos": func(t *testing.T, root, home string) []string {
			localConfig(t, `repos = ["~"]`)
			return nil
		},
		"local profile repos": func(t *testing.T, root, home string) []string {
			localConfig(t, "profile = 'base'\n[profiles.base]\nrepos = ['~']\n")
			return nil
		},
		"local repo": func(t *testing.T, root, home string) []string {
			localConfig(t, `repo = "~"`)
			return nil
		},
		"repo config found walking up": func(t *testing.T, root, home string) []string {
			write(t, filepath.Join(home, ".belay", "config.toml"), "")
			t.Chdir(mkdir(t, filepath.Join(home, "extras")))
			return nil
		},
		"git root": func(t *testing.T, root, home string) []string {
			mkdir(t, filepath.Join(home, ".git"))
			write(t, filepath.Join(home, "demo", "dot-demo"), "x")
			t.Chdir(filepath.Join(home, "demo"))
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			root, home, link := setupHome(t)
			t.Chdir(home)
			assertRefused(t, home, link, want, setup(t, root, home)...)
		})
	}
}

func TestGitRootWithoutPackagesIsRefused(t *testing.T) {
	root, home, _ := setupHome(t)
	project := filepath.Join(root, "project")
	mkdir(t, filepath.Join(project, ".git"))
	write(t, filepath.Join(project, "src", "tool"), "x")
	link := filepath.Join(home, ".tool")
	symlink(t, filepath.Join(project, "src", "tool"), link)
	t.Chdir(filepath.Join(project, "src"))

	assertRefused(t, home, link, "no .belay/config.toml and no packages")

	// A repo config or a package makes the git root a repo.
	write(t, filepath.Join(project, ".belay", "config.toml"), "")
	if code, out, stderr := exec(t, "-n"); code == 2 {
		t.Fatalf("with a repo config = %d (out=%q stderr=%q)", code, out, stderr)
	}
}

func TestExplicitEmptyRepo(t *testing.T) {
	root, home, _ := setupHome(t)
	repo := mkdir(t, filepath.Join(root, "repo"))
	write(t, filepath.Join(home, ".demorc"), "demo")
	code, out, stderr := exec(t, "add", "-C", repo, filepath.Join(home, ".demorc"), "demo")
	if code != 0 || !isLink(filepath.Join(home, ".demorc")) {
		t.Fatalf("add to an empty repo = %d (out=%q stderr=%q)", code, out, stderr)
	}
}

func TestUnusableRepoPaths(t *testing.T) {
	root, home, link := setupHome(t)
	t.Chdir(home)
	// An empty -C (an unset shell variable) must not mean the current directory.
	assertRefused(t, home, link, "empty repo path", "-C", "")

	// A missing repo key would otherwise prune everything linked from it.
	missing := filepath.Join(root, "missing")
	localConfig(t, fmt.Sprintf("repo = %q", missing))
	assertRefused(t, home, link, missing)
}
