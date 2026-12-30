package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConflictsNameSourcesAndClashes(t *testing.T) {
	repo, home := setupCLI(t)
	write(t, filepath.Join(repo, "nvim", "dot-config", "nvim", "lua", "same.lua"), "same")
	write(t, filepath.Join(home, ".config", "nvim", "init.lua"), "mine")
	write(t, filepath.Join(home, ".config", "nvim", "lua", "same.lua"), "same")
	// A file where belay needs a directory.
	write(t, filepath.Join(repo, "data", "dot-local", "share", "demo"), "demo")
	write(t, filepath.Join(home, ".local"), "file")

	code, out, stderr := exec(t, "-C", repo, "--home", home, "-n")
	if code != 2 {
		t.Fatalf("code = %d, out=%q stderr=%q", code, out, stderr)
	}
	source := filepath.Join(repo, "nvim", "dot-config", "nvim")
	for _, want := range []string{
		"! ~/.config/nvim\n    wants:  link to " + source + "/  (directory)\n    found:  real directory\n",
		"    clash:  init.lua  (real file here, differs from the repo's)\n" +
			"            lua/same.lua  (real file here, same as the repo's)\n",
		"! ~/.local\n    wants:  directory here, to link inside it\n    found:  real file\n",
		"    holds:  share/demo -> " + filepath.Join(repo, "data", "dot-local", "share", "demo") + "\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if data, err := os.ReadFile(filepath.Join(home, ".config", "nvim", "init.lua")); err != nil || string(data) != "mine" {
		t.Fatalf("clashing file changed: %q, %v", data, err)
	}

	_, report, _ := exec(t, "-C", repo, "--home", home, "-n", "--json")
	if !strings.Contains(report, `"source":"`+source+`"`) {
		t.Errorf("JSON conflict has no source: %s", report)
	}
}
