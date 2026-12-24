package plan_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sfrieds3/belay/internal/manifest"
	"github.com/sfrieds3/belay/internal/plan"
)

func isRealDir(t *testing.T, path string) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		t.Fatalf("%s = %v, %v; want a real directory", path, info, err)
	}
}

func TestParentDirsAreAlwaysReal(t *testing.T) {
	repo, home := setup(t)
	for _, f := range []string{
		"p/dot-config/demo/x",
		"p/dot-local/bin/demo",
		"p/dot-local/share/demo/x",
		"p/dot-local/state/demo/x",
		"p/dot-ssh/config",
		"p/dot-gnupg/gpg.conf",
		"p/dot-other/x",
	} {
		write(t, filepath.Join(repo, f), "x")
	}
	p := build(t, repo, home, "")
	want(t, names(p, home), []string{
		"create ~/.config", "create ~/.gnupg", "create ~/.local", "create ~/.ssh",
		"create ~/.local/bin", "create ~/.local/share", "create ~/.local/state",
		"create ~/.config/demo", "create ~/.gnupg/gpg.conf", "create ~/.local/bin/demo",
		"create ~/.local/share/demo", "create ~/.local/state/demo", "create ~/.other",
		"create ~/.ssh/config",
	})
	run(t, p, repo)
	for _, dir := range []string{".config", ".local", ".local/bin", ".local/share", ".local/state", ".ssh", ".gnupg"} {
		isRealDir(t, filepath.Join(home, dir))
	}
	for _, dir := range []string{".ssh", ".gnupg"} {
		info, err := os.Stat(filepath.Join(home, dir))
		if err != nil || info.Mode().Perm() != 0o700 {
			t.Fatalf("~/%s mode = %v, %v; want 0700", dir, info.Mode(), err)
		}
	}
	want(t, names(build(t, repo, home, ""), home), nil)
}

func TestExistingParentModeIsLeftAlone(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "p", "dot-ssh", "config"), "x")
	ssh := filepath.Join(home, ".ssh")
	mkdir(t, ssh)
	if err := os.Chmod(ssh, 0o750); err != nil {
		t.Fatal(err)
	}
	p := build(t, repo, home, "")
	want(t, names(p, home), []string{"create ~/.ssh/config"})
	run(t, p, repo)
	info, err := os.Stat(ssh)
	if err != nil || info.Mode().Perm() != 0o750 {
		t.Fatalf("mode = %v, %v", info.Mode(), err)
	}
}

func TestListedDirsAreNotCreatedForNothing(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "p", "dot-demorc"), "x")
	write(t, filepath.Join(repo, "personal", "mine", "dot-ssh", "config"), "x")
	want(t, names(build(t, repo, home, "[optional.personal]"), home), []string{"create ~/.demorc"})
}

func TestWholeParentLinkMigratesKeepingAppFiles(t *testing.T) {
	for _, dir := range []string{"config", "ssh"} {
		t.Run(dir, func(t *testing.T) {
			repo, home := setup(t)
			src := filepath.Join(repo, "p", "dot-"+dir)
			write(t, filepath.Join(src, "demo"), "mine")
			target := filepath.Join(home, "."+dir)
			symlink(t, src, target)
			// An app writes through the old link, into the repo.
			write(t, filepath.Join(target, "app", "token"), "secret")
			write(t, filepath.Join(target, ".state"), "state")

			p := build(t, repo, home, "")
			want(t, names(p, home), []string{
				"migrate ~/." + dir, "create ~/." + dir + "/.state", "create ~/." + dir + "/app", "create ~/." + dir + "/demo",
			})
			run(t, p, repo)
			isRealDir(t, target)
			for path, content := range map[string]string{"demo": "mine", "app/token": "secret", ".state": "state"} {
				for _, root := range []string{src, target} {
					got, err := os.ReadFile(filepath.Join(root, path))
					if err != nil || string(got) != content {
						t.Fatalf("%s = %q, %v", filepath.Join(root, path), got, err)
					}
				}
			}
			info, err := os.Stat(target)
			if err != nil {
				t.Fatal(err)
			}
			if dir == "ssh" && info.Mode().Perm() != 0o700 {
				t.Fatalf("migrated mode = %v", info.Mode())
			}
		})
	}
}

func TestListedSharedEntriesStayValid(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "p", "dot-config", "demo", "x"), "x")
	write(t, filepath.Join(repo, "cfg", "tool"), "x")
	cfg := `shared = ["~/.config", "~/.ssh", "~/Library"]
[links]
"~/Library/Application Support/demo/tool" = "cfg/tool"`
	p := build(t, repo, home, cfg)
	want(t, names(p, home), []string{
		"create ~/.config", "create ~/Library", "create ~/Library/Application Support",
		"create ~/Library/Application Support/demo", "create ~/.config/demo",
		"create ~/Library/Application Support/demo/tool",
	})
}

func TestExplicitLinkMayReplaceListedDir(t *testing.T) {
	repo, home := setup(t)
	write(t, filepath.Join(repo, "keys", "config"), "x")
	p := build(t, repo, home, `links = { "~/.ssh" = "keys" }`)
	want(t, names(p, home), []string{"create ~/.ssh"})
	run(t, p, repo)
	if readlink(t, filepath.Join(home, ".ssh")) == "" {
		t.Fatal("not linked")
	}
}

func TestParentDirsRealAcrossRepos(t *testing.T) {
	repo, home := setup(t)
	other := filepath.Join(filepath.Dir(repo), "other")
	write(t, filepath.Join(repo, "p", "dot-config", "demo", "x"), "x")
	write(t, filepath.Join(other, "q", "dot-local", "share", "demo", "x"), "x")
	for _, repos := range [][]string{{repo}, {repo, other}} {
		var specs []plan.RepoSpec
		for _, root := range repos {
			specs = append(specs, plan.RepoSpec{Root: root, Config: manifest.Default()})
		}
		p, err := plan.Build(plan.Options{Repos: specs, Home: home})
		if err != nil {
			t.Fatal(err)
		}
		run(t, p, repos...)
		isRealDir(t, filepath.Join(home, ".config"))
	}
	isRealDir(t, filepath.Join(home, ".local", "share"))
}
