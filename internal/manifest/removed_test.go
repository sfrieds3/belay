package manifest_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sfrieds3/belay/internal/manifest"
)

func TestRemovedSettings(t *testing.T) {
	for _, tc := range []struct {
		name, text  string
		repo, local bool // which parsers must reject it
		want        []string
	}{
		{"hostname", "[optional.demo]\nwhen = { os = 'linux', hostname = 'box' }", true, true,
			[]string{"optional.demo.when.hostname:", "whole when", `profile = "NAME"`}},
		{"hostname table", "[optional.demo.when]\nhostname = 'box'", true, true,
			[]string{"optional.demo.when.hostname:"}},
		{"hostname case", "[optional.demo.when]\nHostname = 'box'", true, true,
			[]string{"optional.demo.when.Hostname:", "with = ["}},
		{"project hostname", "[projects.demo.optional.extra.when]\nhostname = 'box'", false, true,
			[]string{"projects.demo.optional.extra.when.hostname:", "with = ["}},
		{"profile packages", "[profiles.demo]\npackages = []", true, true,
			[]string{"profiles.demo.packages:", "[optional.GROUP]", "with = ["}},
		{"profile repos", "profiles = { demo = { repos = ['~/x'] } }", true, true,
			[]string{"profiles.demo.repos:", `repos = ["PATH", ...]`, "-C PATH"}},
		{"local profiles", "[profiles.demo]\nwith = ['work']", false, true,
			[]string{"profiles:", ".belay/config.toml", `profile = "NAME"`}},
		{"dotted local profile", "profiles.demo.with = ['work']", false, true, []string{"profiles:"}},
		{"local profiles case", "[Profiles.demo]", false, true, []string{"Profiles:"}},
		{"repo key", "repo = '~/x'", true, true, []string{"repo:", `repos = ["PATH"]`}},
		{"repo key case", "Repo = '~/x'", true, true, []string{"Repo:", `repos = ["PATH"]`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, p := range []struct {
				reject bool
				load   func(string) (*manifest.Config, error)
			}{{tc.repo, manifest.Load}, {tc.local, manifest.LoadLocal}} {
				if !p.reject {
					continue
				}
				path := filepath.Join(t.TempDir(), "config.toml")
				if err := os.WriteFile(path, []byte(tc.text), 0o644); err != nil {
					t.Fatal(err)
				}
				cfg, err := p.load(path)
				if cfg != nil || !errors.Is(err, manifest.ErrRemoved) {
					t.Fatalf("got %+v, %v; want ErrRemoved", cfg, err)
				}
				for _, want := range append(tc.want, path) {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("error missing %q: %v", want, err)
					}
				}
			}
		})
	}
}

// Every removed setting in a file is reported at once, ahead of other errors.
func TestRemovedSettingsReportedTogether(t *testing.T) {
	_, err := manifest.ParseLocal(`repo = "~/x"
bogus = 1
[profiles.a]
packages = ["p"]
repos = ["~/x"]
[profiles.b]
with = []
[optional.one]
when = { hostname = "box" }
[optional.two]
when = { hostname = "box" }
`)
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{"\n  repo:", "\n  profiles:", "\n  profiles.a.packages:", "\n  profiles.a.repos:",
		"\n  optional.one.when.hostname:", "\n  optional.two.when.hostname:"} {
		if strings.Count(err.Error(), want) != 1 {
			t.Errorf("want one %q line: %v", want, err)
		}
	}
}

func TestKeptSettings(t *testing.T) {
	cfg, err := manifest.ParseLocal(`repos = ["~/x"]
profile = "work"
[optional.demo]
when = { os = "linux" }
[optional.repo]
[optional.hostname]
[optional.packages]
`)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Optional["demo"].When.Matches("linux") || cfg.Optional["demo"].When.Matches("darwin") {
		t.Fatal("when.os no longer matches")
	}
	if _, err := manifest.Parse("[profiles.work]\nwith = ['demo']\n[profiles.repos]\n[profiles.packages]"); err != nil {
		t.Fatal(err)
	}
}
