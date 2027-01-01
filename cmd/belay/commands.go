package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
)

// command is one row of the command table. Every command shares one flag set,
// so parsing never depends on the command; flags says which ones it accepts.
type command struct {
	name  string // "" is the plain deploy
	flags string // long names, space separated
	help  string // synopsis and description; the flags are appended
}

// repoFlags are accepted by every command that reads the repos.
const repoFlags = "dir profile local-config no-local color version "

// shortFlags maps a long flag name to its short form.
var shortFlags = map[string]string{"dir": "C", "with": "w", "profile": "p", "check": "n", "quiet": "q"}

var commands = []command{
	{"", repoFlags + "home with check no-prune adopt backup quiet json names show", usageText},
	{"init", "profile local-config check", `belay init records a dotfiles repo in the local config, so a bare belay works
from anywhere. It deploys nothing.

Usage:
  belay init [flags] [DIR]

DIR defaults to the current git root, which must hold a .belay/config.toml or
a package; an explicit DIR may be a new, empty repo. --profile records this
machine's profile. A missing local config is created and new keys are added
above an existing one's contents. When that would mean changing existing
lines, init prints the edit instead.

Exit codes:
  0  recorded, or already there
  1  would record (-n)
  2  errors, or an edit to make by hand
`},
	{"add", repoFlags + "home check quiet", `belay add moves one existing file or directory into a package and links it.

Usage:
  belay add [flags] PATH PACKAGE

PATH must be inside home and start with a dot entry (~/.foo, ~/.config/foo) or
a name PACKAGE lists under [include]. It moves to PACKAGE/dot-foo or
PACKAGE/dot-config/foo (included names stay as they are), creating the package
if needed. The package is then deployed, like belay PACKAGE. Nothing moves if
that plan has a conflict. Without -C it adds to the repo that has PACKAGE, else
the only repo of the run.

Exit codes:
  0  added
  1  would add (-n)
  2  conflicts or errors
`},
	{"completion", "", `belay completion prints a shell completion script.

Usage:
  belay completion (zsh|bash|fish)
`},
	{"skill", "agents claude pi all local overwrite", `belay skill installs the agent skill bundled in the binary.

Usage:
  belay skill [flags]

It writes to ~/.agents/skills unless you name other places. A skill that
differs is replaced only with --overwrite.

Exit codes:
  0  installed, or already there
  2  errors
`},
	{"which", repoFlags + "home", `belay which reports who places a path: the repo and package, or the config link,
and the source it points at. It changes nothing.

Usage:
  belay which [flags] PATH

PATH is absolute, relative to the current directory, or ~/... . A path below a
linked directory reports that directory and the source the path resolves to. A
path no package or config link places is reported as foreign (a link belay did
not make) or unmanaged. The full layout answers, so an unselected package still
owns its paths.

Exit codes:
  0  a package or config link places it
  1  nothing places it
  2  errors
`},
	{"diff", repoFlags + "home with no-prune adopt backup quiet show", `belay diff shows what a deploy would change in each file, as unified diffs.
A generated template file you edited is a conflict, shown with the diff back
to what the template renders, as deploy and status also show it. It changes
nothing.

Usage:
  belay diff [flags] [PACKAGE|GROUP...]

Exit codes:
  0  ok, with or without differences
  2  conflicts or errors
`},
	{"status", repoFlags + "home with no-prune quiet show", `belay status shows installed links and what a deploy would change. It changes
nothing.

Usage:
  belay status [flags] [PACKAGE|GROUP...]

Exit codes:
  0  in sync
  1  drift, dangling links, or missing link sources
  2  conflicts or errors
`},
	{"doctor", repoFlags + "home quiet no-foreign", `belay doctor checks every package and group for problems, not only the ones this
machine deploys. It changes nothing.

Usage:
  belay doctor [flags]

Exit codes:
  0  no problems found
  1  problems found
  2  invalid usage, or no repo to check
`},
	{"unlink", repoFlags + "home check quiet json names", `belay unlink removes the links of the packages or groups you name. Files in the
repo stay, and so do real files and links belay does not manage.

Usage:
  belay unlink [flags] PACKAGE|GROUP...

The profile does not add anything to what you name.

Exit codes:
  0  removed, or nothing to remove
  1  would remove (-n)
  2  conflicts or errors
`},
	{"render", repoFlags + "home with json diff show", `belay render prints what a template (.tmpl entry) deploys; it writes nothing.

Usage:
  belay render [flags] TARGET|PACKAGE...

TARGET is a deployed path (~/... or absolute). PACKAGE prints every template
in that package. --diff compares with the file at TARGET if it is a regular
file, else with the generated copy.
`},
	{"vars", repoFlags + "home json show", `belay vars lists the variables templates can use. Values are hidden unless you
pass --show.

Usage:
  belay vars [flags]

They come from each repo's .belay/vars, then the vars directory beside the
local config, which wins.
`},
}

func lookupCommand(name string) (command, bool) {
	i := slices.IndexFunc(commands, func(c command) bool { return c.name == name })
	if i < 0 {
		return command{}, false
	}
	return commands[i], true
}

// parseArgs parses flags wherever they appear, up to "--". The command is the
// first positional argument, unless it follows "--". It returns the command,
// the remaining positional arguments, and flag.ErrHelp if help was asked for.
// On any other error the FlagSet has already printed the message.
func parseArgs(fs *flag.FlagSet, args []string) (command, []string, error) {
	var positional []string
	var help bool
	literal := -1 // index in positional of the first argument after "--"
	cmd := func() (command, []string) {
		if len(positional) > 0 && literal != 0 {
			if c, ok := lookupCommand(positional[0]); ok && c.name != "" {
				return c, positional[1:]
			}
		}
		return commands[0], positional
	}
	for len(args) > 0 {
		arg := args[0]
		if arg == "--" {
			literal = len(positional)
			positional = append(positional, args[1:]...)
			break
		}
		if len(arg) < 2 || arg[0] != '-' {
			positional = append(positional, arg)
			args = args[1:]
			continue
		}
		// Hand the FlagSet one flag, with its value if it takes one.
		n := 1
		if f := fs.Lookup(strings.TrimPrefix(arg[1:], "-")); f != nil && !isBoolFlag(f) && len(args) > 1 {
			n = 2
		}
		if err := fs.Parse(args[:n]); errors.Is(err, flag.ErrHelp) {
			help = true
		} else if err != nil {
			c, rest := cmd()
			return c, rest, err
		}
		args = args[n:]
	}
	c, rest := cmd()
	if help {
		return c, rest, flag.ErrHelp
	}
	return c, rest, nil
}

func isBoolFlag(f *flag.Flag) bool {
	b, ok := f.Value.(interface{ IsBoolFlag() bool })
	return ok && b.IsBoolFlag()
}

// rejectedFlag returns the first flag that was set but that c does not accept,
// as the user would type it, or "".
func rejectedFlag(fs *flag.FlagSet, c command) string {
	accepted := map[string]bool{}
	for _, name := range strings.Fields(c.flags) {
		accepted[name] = true
		if short := shortFlags[name]; short != "" {
			accepted[short] = true
		}
	}
	var rejected string
	fs.Visit(func(f *flag.Flag) {
		if rejected == "" && !accepted[f.Name] {
			rejected = "--" + f.Name
			if len(f.Name) == 1 {
				rejected = "-" + f.Name
			}
		}
	})
	return rejected
}

// printHelp writes a command's help. The plain command's help is the full
// usage, which lists every flag itself.
func printHelp(w io.Writer, fs *flag.FlagSet, c command) {
	fmt.Fprint(w, c.help)
	names := strings.Fields(c.flags)
	if c.name == "" || len(names) == 0 {
		return
	}
	fmt.Fprint(w, "\nFlags:\n")
	for _, name := range names {
		value, usage := flag.UnquoteUsage(fs.Lookup(name))
		short := "    "
		if s := shortFlags[name]; s != "" {
			short = "-" + s + ", "
		}
		left := short + "--" + name
		if value != "" && !isBoolFlag(fs.Lookup(name)) {
			left += " " + value
		}
		fmt.Fprintf(w, "  %-25s  %s\n", left, usage)
	}
}
