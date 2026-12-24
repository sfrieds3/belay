package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A removed setting stops every command that reads it, before anything changes.
func TestRemovedSettingsChangeNothing(t *testing.T) {
	for _, tc := range []struct {
		name, repoConfig, local, setting string
	}{
		{"repo config", "[profiles.demo]\npackages = ['pa']\n", "", "profiles.demo.packages:"},
		{"local config", "", "[profiles.demo]\n", "profiles:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, _, home := setupTwo(t)
			local := localConfig(t, fmt.Sprintf("repos = [%q]\n", repo))
			if code, out, stderr := exec(t, "--home", home); code != 0 {
				t.Fatalf("deploy = %d %q %q", code, out, stderr)
			}
			// Pending work: a new file to link and a stale link to prune.
			write(t, filepath.Join(repo, "pa", "dot-new"), "new")
			linked := filepath.Join(home, ".config", "common")
			write(t, filepath.Join(home, ".real"), "real")

			file := local
			if tc.repoConfig != "" {
				file = filepath.Join(repo, ".belay", "config.toml")
				write(t, file, tc.repoConfig)
			}
			text := fmt.Sprintf("repos = [%q]\n%s", repo, tc.local)
			localConfig(t, text)

			for _, args := range [][]string{
				{"--home", home},
				{"--home", home, "pa"},
				{"--home", home, "--adopt"},
				{"status", "--home", home},
				{"diff", "--home", home},
				{"unlink", "--home", home, "pa"},
				{"add", "--home", home, filepath.Join(home, ".real"), "pa"},
				{"render", "--home", home, "pa"},
				{"vars", "--home", home},
				{"init", repo},
				{"--names"},
			} {
				code, out, stderr := exec(t, args...)
				if code != 2 || out != "" || !strings.Contains(stderr, file) || !strings.Contains(stderr, tc.setting) {
					t.Errorf("%v = (%d, %q, %q), want exit 2 naming %s and %s", args, code, out, stderr, file, tc.setting)
				}
			}
			if !isLink(linked) || exists(filepath.Join(home, ".new")) || readFile(t, local) != text {
				t.Error("a refused run changed something")
			}
			if info, err := os.Lstat(filepath.Join(home, ".real")); err != nil || !info.Mode().IsRegular() {
				t.Errorf("add moved the file: %v", err)
			}
		})
	}
}

// Doctor reports the finding and does not inspect a layout that ignores it.
func TestDoctorRemovedSettings(t *testing.T) {
	a, b, home := setupTwo(t)
	// A foreign link at a planned target would be a finding if doctor went on.
	symlink(t, filepath.Join(a, "elsewhere"), filepath.Join(home, ".config", "common", "a.conf"))
	for _, root := range []string{a, b} {
		write(t, filepath.Join(root, ".belay", "config.toml"), "[optional.demo]\nwhen = { hostname = 'box' }\n")
	}
	localConfig(t, fmt.Sprintf("repos = [%q, %q]\nprofile = 'demo'\n", a, b))
	code, out, stderr := exec(t, "doctor", "--home", home)
	if code != 1 || out != "" || strings.Count(stderr, "optional.demo.when.hostname:") != 2 ||
		strings.Count(stderr, "belay: ") != 2 {
		t.Fatalf("repo configs: doctor = (%d, %q, %q), want only the two findings", code, out, stderr)
	}

	local := localConfig(t, fmt.Sprintf("repo = %q\n", a))
	t.Chdir(a)
	for _, args := range [][]string{{"doctor", "--home", home}, {"doctor", "--home", home, "-C", a}} {
		code, out, stderr := exec(t, args...)
		if code != 1 || out != "" || !strings.Contains(stderr, local) || !strings.Contains(stderr, "repo:") ||
			strings.Count(stderr, "belay: ") != 1 {
			t.Errorf("%v = (%d, %q, %q), want only the local finding", args, code, out, stderr)
		}
	}
}
