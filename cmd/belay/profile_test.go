package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// onlyDeprecations lets compatibility tests check that legacy configs still
// succeed without accepting unrelated stderr output.
func onlyDeprecations(stderr string, count int) bool {
	if stderr == "" {
		return count == 0
	}
	lines := strings.Split(strings.TrimSuffix(stderr, "\n"), "\n")
	if len(lines) != count {
		return false
	}
	for _, line := range lines {
		if !strings.HasPrefix(line, "belay: warning: ") || !strings.Contains(line, " is deprecated;") {
			return false
		}
	}
	return true
}

func TestProfileDeprecations(t *testing.T) {
	a, b, home := setupTwo(t)
	repoConfig := "[profiles.demo]\nwith = []\n"
	write(t, filepath.Join(a, ".belay/config.toml"), repoConfig)
	localConfig(t, fmt.Sprintf("repos = [%q, %q]\nprofile = 'demo'\n", a, b))
	base := []string{"--home", home, "--check", "--json", "--quiet"}
	wantCode, wantOut, wantErr := exec(t, base...)
	if wantCode != 1 || wantErr != "" {
		t.Fatalf("canonical check = (%d, %q), want pending changes without warnings", wantCode, wantErr)
	}

	legacy := repoConfig + `packages = []
[optional.demo]
when = { hostname = 'box' }
`
	for _, root := range []string{a, b} {
		write(t, filepath.Join(root, ".belay/config.toml"), legacy)
	}
	localConfig(t, fmt.Sprintf(`repo = %q
repos = [%q, %q]
profile = 'demo'
[profiles.demo]
repos = [%q, %q]
[projects.%q.optional.demo]
when = { hostname = 'box' }
`, a, a, b, a, b, a))
	code, out, stderr := exec(t, base...)
	if code != wantCode || out != wantOut {
		t.Fatalf("deprecations changed result: (%d, %q), want (%d, %q)", code, out, wantCode, wantOut)
	}
	for _, want := range []struct{ old, replacement string }{
		{"when.hostname", `profile = "NAME"`},
		{"profile packages", "with = ["},
		{"profile repos", "top-level repos"},
		{"local [profiles.NAME]", ".belay/config.toml"},
		{"local repo key", "repos = ["},
	} {
		var matches []string
		for _, line := range strings.Split(stderr, "\n") {
			if strings.Contains(line, want.old+" is deprecated") {
				matches = append(matches, line)
			}
		}
		if len(matches) != 1 || !strings.Contains(matches[0], want.replacement) {
			t.Errorf("want one warning for %s naming %s; got %q", want.old, want.replacement, stderr)
		}
	}
	for _, args := range [][]string{{"--names"}, {"unlink", "--names"}} {
		code, out, stderr := exec(t, args...)
		if code != 0 || out != "demo\npa\npb\n" || stderr != "" {
			t.Errorf("%v = (%d, %q, %q), want just the names", args, code, out, stderr)
		}
	}
	for _, tc := range []struct {
		args []string
		code int
	}{
		{[]string{"doctor", "--home", home}, 0},
		{[]string{"add", "--home", home, "--check", filepath.Join(home, ".missing"), "pa"}, 2},
	} {
		code, _, stderr := exec(t, tc.args...)
		if code != tc.code || strings.Count(stderr, "when.hostname is deprecated") != 1 {
			t.Errorf("%v = (%d, %q), want exit %d and one warning", tc.args, code, stderr, tc.code)
		}
	}
}

func TestExplicitRepoProfileAndShared(t *testing.T) {
	a, b, home := setupTwo(t)
	write(t, filepath.Join(a, "bonus", "dot-bonus"), "bonus")
	write(t, filepath.Join(a, ".belay/config.toml"), "[optional.bonus]\n[profiles.demo]\nwith = ['bonus']\n")
	localConfig(t, fmt.Sprintf("repos = [%q]\nprofile = 'demo'\nshared = ['pa', '~/.config/common']\n", a))

	code, out, stderr := exec(t, "-C", a, "--home", home, "-n")
	if code != 1 || !strings.Contains(out, "~/.bonus") || !strings.Contains(out, "a.conf") || stderr != "" {
		t.Fatalf("matching explicit repo = (%d, %q, %q)", code, out, stderr)
	}
	code, out, stderr = exec(t, "-C", b, "--home", home, "-n")
	if code != 1 || !strings.Contains(out, "b.conf") || strings.Contains(out, "~/.bonus") || stderr != "" {
		t.Fatalf("other explicit repo = (%d, %q, %q)", code, out, stderr)
	}
	code, _, stderr = exec(t, "doctor", "-C", b, "--home", home)
	if code != 0 || stderr != "" {
		t.Fatalf("doctor in other repo = (%d, %q)", code, stderr)
	}

	code, _, stderr = exec(t, "-C", b, "--home", home, "-p", "demo", "-n")
	if code != 2 || !strings.Contains(stderr, "available profiles: none") {
		t.Fatalf("explicit unknown profile = (%d, %q)", code, stderr)
	}

	// Explicit repo selection does not forgive unrelated typos in repo or
	// project-scoped shared settings, including duplicates of local entries.
	write(t, filepath.Join(b, ".belay/config.toml"), "shared = ['pa']\n")
	code, _, stderr = exec(t, "-C", b, "--home", home, "-n")
	if code != 2 || !strings.Contains(stderr, `shared entry "pa"`) {
		t.Fatalf("strict repo shared = (%d, %q)", code, stderr)
	}
	localConfig(t, fmt.Sprintf("repos = [%q]\nprofile = 'demo'\nshared = ['pb']\n", a))
	code, _, stderr = exec(t, "--home", home, "-n")
	if code != 2 || !strings.Contains(stderr, `shared entry "pb"`) {
		t.Fatalf("strict local shared without -C = (%d, %q)", code, stderr)
	}
}

func TestUnknownProfileSourceAndChoices(t *testing.T) {
	a, b, home := setupTwo(t)
	write(t, filepath.Join(a, ".belay/config.toml"), "[profiles.zulu]\n[profiles.alpha]\n")
	write(t, filepath.Join(b, ".belay/config.toml"), "[profiles.demo]\n[profiles.alpha]\n")
	local := localConfig(t, fmt.Sprintf("repos = [%q, %q]\nprofile = 'typo'\n[profiles.legacy]\n", a, b))
	for _, tc := range []struct {
		args          []string
		code          int
		from, choices string
	}{
		{[]string{"--home", home, "-n"}, 2, local, `"alpha", "demo", "legacy", "zulu"`},
		{[]string{"-C", b, "--home", home, "-p", "typo", "-n"}, 2, "-p/--profile", `"alpha", "demo", "legacy"`},
		{[]string{"-C", b, "--home", home, "--no-local", "--profile", "typo", "--names"}, 2, "-p/--profile", `"alpha", "demo"`},
		{[]string{"doctor", "-C", b, "--home", home, "-p", "typo"}, 1, "-p/--profile", `"alpha", "demo", "legacy"`},
		{[]string{"add", "-C", b, "--home", home, "-p", "typo", "-n", filepath.Join(home, ".missing"), "pb"}, 2, "-p/--profile", `"alpha", "demo", "legacy"`},
	} {
		code, _, stderr := exec(t, tc.args...)
		for _, want := range []string{`unknown profile "typo"`, tc.from, "available profiles: " + tc.choices} {
			if code != tc.code || !strings.Contains(stderr, want) {
				t.Errorf("%v = (%d, %q), want %d and %q", tc.args, code, stderr, tc.code, want)
			}
		}
	}
}
