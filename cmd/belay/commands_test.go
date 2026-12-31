package main

import (
	"os"
	osexec "os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestFlagsInAnyPosition(t *testing.T) {
	repo, home := setupCLI(t)
	for _, args := range [][]string{
		{"nvim", "-C", repo, "--home", home, "-n"},
		{"-n", "nvim", "--home=" + home, "-C=" + repo},
		{"-C", repo, "--home", home, "-n", "status"},
		{"-C", repo, "--home", home, "diff", "nvim"},
		{"-C", repo, "--home", home, "doctor"},
		{"-C", repo, "vars"},
		{"-n", "--home", home, "-C", repo, "unlink", "nvim"},
		{"-n", "add", filepath.Join(home, ".demo"), "-C", repo, "demo", "--home", home},
	} {
		write(t, filepath.Join(home, ".demo"), "demo")
		code, out, stderr := exec(t, args...)
		if slices.Contains(args, "status") {
			// status rejects -n, wherever it is.
			if code != 2 || !strings.Contains(stderr, "status does not accept -n") {
				t.Errorf("%v = %d, stdout=%q, stderr=%q", args, code, out, stderr)
			}
			continue
		}
		if code == 2 {
			t.Errorf("%v = %d, stdout=%q, stderr=%q", args, code, out, stderr)
		}
	}
	if _, err := os.Lstat(filepath.Join(home, ".config")); err == nil {
		t.Fatal("a preview modified home")
	}
}

func TestFlagValuesAndDoubleDash(t *testing.T) {
	repo, home := setupCLI(t)
	// Packages named after commands.
	write(t, filepath.Join(repo, "status", "dot-statusrc"), "x")
	write(t, filepath.Join(repo, "diff", "dot-diffrc"), "x")
	common := []string{"--home", home, "-n"}

	for _, tc := range []struct {
		args []string
		want string // the only target planned
	}{
		{[]string{"-C", repo, "--", "status"}, "~/.statusrc"},
		{[]string{"--", "diff"}, "~/.diffrc"},
		{[]string{"nvim", "status"}, "~/.statusrc"},
	} {
		args := append(append([]string{"-C", repo}, common...), tc.args...)
		code, out, stderr := exec(t, args...)
		if code != 1 || !strings.Contains(out, tc.want) {
			t.Errorf("%v = %d, stdout=%q, stderr=%q", args, code, out, stderr)
		}
	}

	// A flag value that looks like a command stays a value.
	t.Chdir(filepath.Dir(repo))
	if err := os.Rename(repo, filepath.Join(filepath.Dir(repo), "status")); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := exec(t, "-C", "status", "--home", home, "-n", "nvim")
	if code != 1 || !strings.Contains(out, "nvim") {
		t.Errorf("-C status = %d, stdout=%q, stderr=%q", code, out, stderr)
	}
	code, _, stderr = exec(t, "-p", "diff", "-C", "status", "--home", home)
	if code != 2 || !strings.Contains(stderr, `unknown profile "diff"`) {
		t.Errorf("-p diff = %d, stderr=%q", code, stderr)
	}
}

func TestRejectedFlags(t *testing.T) {
	repo, home := setupCLI(t)
	// A flag that stops being rejected must not deploy into the real home.
	t.Setenv("HOME", home)
	for _, tc := range []struct{ args, want string }{
		{"status -n", "status does not accept -n"},
		{"status --check", "status does not accept --check"},
		{"status --adopt", "status does not accept --adopt"},
		{"status --json", "status does not accept --json"},
		{"status --names", "status does not accept --names"},
		{"diff -n", "diff does not accept -n"},
		{"diff --json", "diff does not accept --json"},
		{"doctor -w work", "doctor does not accept -w"},
		{"doctor -n", "doctor does not accept -n"},
		{"unlink nvim --adopt", "unlink does not accept --adopt"},
		{"unlink nvim --no-prune", "unlink does not accept --no-prune"},
		{"unlink nvim --with work", "unlink does not accept --with"},
		{"render nvim -n", "render does not accept -n"},
		{"render nvim -q", "render does not accept -q"},
		{"render nvim --adopt", "render does not accept --adopt"},
		{"render nvim --no-prune", "render does not accept --no-prune"},
		{"render nvim --diff --json", "--diff cannot be combined with --json"},
		{"vars -w work", "vars does not accept -w"},
		{"vars -q", "vars does not accept -q"},
		{"add --adopt a b", "add does not accept --adopt"},
		{"--diff", "deploy does not accept --diff"},
		{"--no-foreign", "deploy does not accept --no-foreign"},
		{"completion zsh --no-local", "completion does not accept --no-local"},
		{"status --bogus", "flag provided but not defined: -bogus"},
		{"--bogus status", "flag provided but not defined: -bogus"},
		{"unlink nvim -p", "flag needs an argument: -p"},
		{"-C", "flag needs an argument: -C"},
	} {
		args := strings.Fields(tc.args)
		if args[0] != "completion" && tc.args != "-C" {
			args = append([]string{"-C", repo}, args...)
		}
		code, out, stderr := exec(t, args...)
		if code != 2 || out != "" || !strings.Contains(stderr, tc.want) {
			t.Errorf("%v = %d, stdout=%q, stderr=%q, want %q", args, code, out, stderr, tc.want)
		}
	}
	if _, err := os.Lstat(filepath.Join(home, ".config")); err == nil {
		t.Fatal("a rejected command modified home")
	}
}

func TestCommandHelp(t *testing.T) {
	for _, c := range commands {
		for _, args := range [][]string{{c.name, "--help"}, {"-h", c.name}} {
			if c.name == "" {
				args = []string{"--help"}
			}
			code, out, stderr := exec(t, args...)
			if code != 0 || out != "" {
				t.Errorf("%v = %d, stdout=%q", args, code, out)
			}
			want := "belay " + c.name
			if !strings.Contains(stderr, want) {
				t.Errorf("%v help missing %q: %q", args, want, stderr)
			}
			for _, name := range strings.Fields(c.flags) {
				if !strings.Contains(stderr, "--"+name) {
					t.Errorf("%v help missing --%s: %q", args, name, stderr)
				}
			}
		}
	}
}

// Help stays scannable: no line wraps in an 80-column terminal, and the top
// level names every command. The reference page shows the same text.
func TestHelpLayout(t *testing.T) {
	for _, c := range commands {
		_, _, help := exec(t, c.name, "--help")
		if c.name == "" {
			_, _, help = exec(t, "--help")
		} else if !strings.Contains(usageText, "\n  "+c.name+" ") {
			t.Errorf("belay --help does not list %s", c.name)
		}
		for _, line := range strings.Split(help, "\n") {
			if len(line) > 80 {
				t.Errorf("belay %s --help line is %d columns: %q", c.name, len(line), line)
			}
		}
	}
	if !strings.Contains(readFile(t, filepath.Join("..", "..", "docs", "reference.md")), "```\n"+usageText+"```\n") {
		t.Error("the docs/reference.md usage block differs from belay --help")
	}
}

// The bash script offers exactly the flags the command table accepts, wherever
// the command sits among the flags.
func TestBashCompletionFlags(t *testing.T) {
	bash, err := osexec.LookPath("bash")
	if err != nil {
		t.Skip("bash not installed")
	}
	complete := func(words ...string) []string {
		t.Helper()
		const harness = `belay() { echo demo; }
eval "$SCRIPT"
COMP_WORDS=(belay "$@"); COMP_CWORD=$#
_belay
printf '%s\n' "${COMPREPLY[@]}"`
		cmd := osexec.Command(bash, append([]string{"--norc", "-c", harness, "bash"}, words...)...)
		cmd.Env = append(os.Environ(), "SCRIPT="+bashCompletion)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v: %s", words, err, out)
		}
		reply := strings.Fields(string(out))
		slices.Sort(reply)
		return reply
	}
	for _, c := range commands {
		want := []string{"--help"}
		for _, name := range strings.Fields(c.flags) {
			want = append(want, "--"+name)
			if short := shortFlags[name]; short != "" {
				want = append(want, "-"+short)
			}
		}
		slices.Sort(want)
		words := []string{"-C", "status", c.name, "-"}
		if c.name == "" {
			words = []string{"-p", "diff", "-"}
		}
		if got := complete(words...); !slices.Equal(got, want) {
			t.Errorf("%v: flags = %v, want %v", words, got, want)
		}
	}
	for _, c := range commands[1:] {
		if got := complete("-n", ""); !slices.Contains(got, c.name) {
			t.Errorf("command %s not offered after a flag: %v", c.name, got)
		}
	}
	for _, words := range [][]string{{"--", ""}, {"nvim", ""}} {
		if got := complete(words...); !slices.Equal(got, []string{"demo"}) {
			t.Errorf("%v = %v, want only names", words, got)
		}
	}
}
