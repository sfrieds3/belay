// Command belay links dotfiles repos into place, deriving the layout from each
// repo's package folders.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/sfrieds3/belay/internal/apply"
	"github.com/sfrieds3/belay/internal/manifest"
	"github.com/sfrieds3/belay/internal/plan"
	"github.com/sfrieds3/belay/internal/skill"
	"github.com/sfrieds3/belay/skills"
)

// version is set at release time with -X main.version.
var version string

func reportedVersion(stamped string, info *debug.BuildInfo) string {
	if stamped != "" {
		return stamped
	}
	if info != nil && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return "dev"
}

const usageText = `belay links dotfiles repos into place.

Usage:
  belay [flags] [PACKAGE|GROUP...]
  belay COMMAND [flags] [ARGS...]

With no names, belay links what this machine's profile selects and removes
its other links. With names, it links only those and removes nothing.

Commands:
  init [DIR]                 record a dotfiles repo in the local config
  add PATH PACKAGE           move a file from home into a package and link it
  unlink PACKAGE|GROUP...    remove the links of packages or groups
  status [PACKAGE|GROUP...]  show installed links and what would change
  which PATH                 report which package or config link places a path
  diff [PACKAGE|GROUP...]    show content changes as diffs
  doctor                     check every package for problems
  render TARGET|PACKAGE...   print what templates deploy
  vars                       list template variables
  completion SHELL           print a completion script (zsh, bash, fish)
  skill                      install the bundled agent skill

What to deploy:
  -C, --dir DIR              use this repo (repeatable)
  -p, --profile NAME         use this profile for one run
  -w, --with GROUP           also deploy an optional group (repeatable, or all)
      --home DIR             deploy into DIR instead of $HOME
      --local-config FILE    use this local config
      --no-local             ignore the local config

How to deploy:
  -n, --check                preview without changing anything
      --adopt                move existing files into the repo, then link
      --backup               move existing files aside, then link
      --no-prune             keep links that would be removed

Output:
  -q, --quiet                print only changes and errors
      --json                 print the result as JSON
      --names                print package and group names
      --show                 show secrets in diffs
      --color WHEN           auto, always, or never
      --version              print the version

Exit codes:
  0  ok
  1  changes pending (-n), drift (status), problems found (doctor), or nothing
     places the path (which)
  2  conflicts or errors

Run belay COMMAND --help for a command's flags and details.
To deploy a package named like a command, use --, as in belay -- status.
`

// stringList is a repeatable string flag.
type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }

func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("belay", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {} // printed below, once the command is known

	var (
		dirs        stringList
		home        string
		with        stringList
		profile     string
		localConfig string
		noLocal     bool
		noForeign   bool
		check       bool
		noPrune     bool
		adopt       bool
		backup      bool
		quiet       bool
		jsonOutput  bool
		namesOnly   bool
		showVer     bool
		color       string
	)
	// Every flag is registered for every command; the command table in
	// commands.go says which ones each command accepts.
	fs.Var(&dirs, "C", "use the repo at `DIR` (repeatable)")
	fs.Var(&dirs, "dir", "use the repo at `DIR` (repeatable)")
	fs.StringVar(&home, "home", "", "deploy into `DIR` instead of $HOME")
	fs.Var(&with, "w", "also deploy an optional `GROUP` (repeatable, or all)")
	fs.Var(&with, "with", "also deploy an optional `GROUP` (repeatable, or all)")
	fs.BoolVar(&noPrune, "no-prune", false, "keep links that would be removed")
	fs.BoolVar(&adopt, "adopt", false, "move existing files into the repo, then link")
	fs.BoolVar(&backup, "backup", false, "move existing files aside, then link")
	fs.StringVar(&profile, "p", "", "select profile `NAME`")
	fs.StringVar(&profile, "profile", "", "select profile `NAME`")
	fs.StringVar(&localConfig, "local-config", "", "use `FILE` as the local config")
	fs.BoolVar(&noLocal, "no-local", false, "ignore the local config")
	fs.BoolVar(&noForeign, "no-foreign", false, "hide foreign links")
	fs.BoolVar(&check, "n", false, "dry run")
	fs.BoolVar(&check, "check", false, "preview without changing anything")
	fs.BoolVar(&jsonOutput, "json", false, "print the result as JSON")
	fs.BoolVar(&namesOnly, "names", false, "print package and group names")
	fs.BoolVar(&quiet, "q", false, "quiet")
	fs.BoolVar(&quiet, "quiet", false, "print only changes and errors")
	fs.StringVar(&color, "color", string(colorAuto), "color output `WHEN`: auto, always, or never")
	fs.BoolVar(&showVer, "version", false, "print the version")
	var diffOutput, showValues bool
	fs.BoolVar(&diffOutput, "diff", false, "show a diff instead of the rendered file")
	fs.BoolVar(&showValues, "show", false, "show secrets in diffs, and values in vars")
	var skillOptions skill.Options
	fs.BoolVar(&skillOptions.Agents, "agents", false, "install in .agents/skills (default)")
	fs.BoolVar(&skillOptions.Claude, "claude", false, "install in .claude/skills")
	fs.BoolVar(&skillOptions.Pi, "pi", false, "install in Pi's skills folder")
	fs.BoolVar(&skillOptions.All, "all", false, "install in all three")
	fs.BoolVar(&skillOptions.Local, "local", false, "install in the current git repo, not home")
	fs.BoolVar(&skillOptions.Overwrite, "overwrite", false, "replace a skill that differs")

	cmd, args, err := parseArgs(fs, args)
	if err != nil {
		printHelp(stderr, fs, cmd)
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	command := cmd.name
	if name := rejectedFlag(fs, cmd); name != "" {
		label := command
		if label == "" {
			label = "deploy"
		}
		fmt.Fprintf(stderr, "belay: %s does not accept %s (see %s --help)\n", label, name, strings.TrimSpace("belay "+command))
		return 2
	}
	if command == "init" {
		if len(args) > 1 {
			printHelp(stderr, fs, cmd)
			return 2
		}
		return cmdInit(args, profile, localConfig, check, stdout, stderr)
	}
	if command == "completion" {
		if err := cmdCompletion(args, stdout); err != nil {
			fmt.Fprintf(stderr, "belay: %v\n", err)
			return 2
		}
		return 0
	}
	if command == "skill" {
		if len(args) > 0 {
			printHelp(stderr, fs, cmd)
			return 2
		}
		if err := skill.Install(stdout, "belay", skills.Skill, skillOptions); err != nil {
			fmt.Fprintf(stderr, "belay: %v\n", err)
			return 2
		}
		return 0
	}
	if jsonOutput && (namesOnly || showVer) {
		fmt.Fprintln(stderr, "belay: --json cannot be combined with --names or --version")
		return 2
	}
	if jsonOutput && diffOutput {
		fmt.Fprintln(stderr, "belay: --diff cannot be combined with --json")
		return 2
	}
	if adopt && backup {
		fmt.Fprintln(stderr, "belay: --adopt and --backup are mutually exclusive")
		return 2
	}
	if showVer {
		info, _ := debug.ReadBuildInfo()
		fmt.Fprintf(stdout, "belay %s\n", reportedVersion(version, info))
		return 0
	}
	mode := colorMode(color)
	switch mode {
	case colorAuto, colorAlways, colorNever:
	default:
		fmt.Fprintf(stderr, "belay: invalid --color %q (want auto, always, or never)\n", color)
		return 2
	}
	out := newPainter(stdout, mode)
	errs := newPainter(stderr, mode)
	fail := func(msg string) { fmt.Fprintln(stderr, errs.red("belay: "+msg)) }
	if command == "add" {
		if len(args) != 2 {
			printHelp(stderr, fs, cmd)
			return 2
		}
		return cmdAdd(args[0], args[1], addOptions{
			dirs: dirs, home: home, localConfig: localConfig, profile: profile, noLocal: noLocal, check: check, quiet: quiet,
		}, stdout, stderr, out, errs)
	}
	if command == "doctor" {
		return runDoctor(args, stdout, out, fail, configWarnings(stderr), doctorOptions{
			dirs: dirs, home: home, localConfig: localConfig, profile: profile, noLocal: noLocal, noForeign: noForeign, quiet: quiet,
		})
	}
	if command == "unlink" && !namesOnly && len(args) == 0 {
		fail("unlink requires at least one package or optional group")
		return 2
	}

	var local *manifest.Config
	localPath := localConfigPath(localConfig)
	var warningOutput io.Writer
	if !namesOnly {
		warningOutput = stderr
	}
	warn := configWarnings(warningOutput)
	if !noLocal {
		if local, err = manifest.LoadLocal(localPath); err != nil {
			fail(err.Error())
			return 2
		}
	}
	warn(local)
	active := chooseProfile(profile, localPath, local)
	cfgHome := configHome()
	roots, err := repoRoots(dirs, local, cfgHome, targetHome(home), nil)
	if err != nil {
		fail(err.Error())
		return 2
	}
	if len(roots) > 1 && hasGroupLinks(local) {
		fail(errGroupLinks.Error())
		return 2
	}
	runs, err := repoRuns(roots, local, active.name, repoRunOptions{home: cfgHome, explicitRepos: len(dirs) > 0, warn: warn})
	if err != nil {
		fail(err.Error())
		return 2
	}
	if err := active.validate(runs, len(dirs) > 0); err != nil {
		fail(err.Error())
		return 2
	}
	if namesOnly {
		list, err := names(runs)
		if err != nil {
			fail(err.Error())
			return 2
		}
		for _, name := range list {
			fmt.Fprintln(stdout, name)
		}
		return 0
	}
	if home == "" {
		home = os.Getenv("HOME")
	}
	if home == "" {
		fail("--home is required when $HOME is unset")
		return 2
	}
	home, err = filepath.Abs(home)
	if err != nil {
		fail(err.Error())
		return 2
	}
	vars, secrets, err := loadVars(roots, localConfig, noLocal)
	if err != nil {
		fail(err.Error())
		return 2
	}
	positional := args
	if command == "render" || command == "vars" || command == "which" {
		// Their arguments name targets or packages to print, not a selection.
		positional = nil
	}
	opts := plan.Options{
		Repos: repoSpecs(runs), Folding: foldingRepos(dirs, roots, local, cfgHome, home), Home: home, LocalLinks: localLinks(local), LocalShared: explicitRepoShared(dirs, local), LocalInclude: explicitRepoInclude(dirs, local), Vars: vars, Secrets: secrets,
		With: with, Packages: positional, NoPrune: noPrune, Adopt: adopt, Backup: backup,
		// A missing inherited profile must not turn defaults into a new selection.
		Converge: len(positional) == 0 && len(with) == 0 && (profile != "" || inheritedProfileDefined(local, runs)),
	}
	build := plan.Build
	var red *plan.Redactor
	if !showValues {
		red = plan.NewRedactor(opts)
	}
	switch command {
	case "diff":
		return cmdDiff(stdout, out, fail, opts, home, quiet, red)
	case "status":
		return runStatus(stdout, out, fail, opts, quiet, red)
	case "which":
		return cmdWhich(stdout, out, fail, opts, home, args)
	case "render":
		if err := cmdRender(stdout, opts, home, args, diffOutput, jsonOutput, red); err != nil {
			fail(err.Error())
			return 2
		}
		return 0
	case "vars":
		if err := cmdVars(stdout, vars, showValues, jsonOutput); err != nil {
			fail(err.Error())
			return 2
		}
		return 0
	case "unlink":
		build = plan.Unlink
	}
	p, err := build(opts)
	if err != nil {
		fail(err.Error())
		return 2
	}
	if jsonOutput {
		return deployJSON(stdout, stderr, fail, runs, home, roots, p, check)
	}
	return deploy(stdout, stderr, out, errs, runs, home, roots, p, check, quiet, red)
}

func deploy(stdout, stderr io.Writer, out, errs painter, runs []repoRun, home string, roots []string, p *plan.Plan, check, quiet bool, red *plan.Redactor) int {
	for _, a := range p.Actions {
		fmt.Fprintln(stdout, formatAction(a, home, out))
		if !quiet {
			// The diff only explains the conflict, so failing to read it
			// must not stop the rest of the run.
			if err := writeEditDiff(stdout, out, a, home, red); err != nil {
				fmt.Fprintln(stderr, errs.red("belay: "+err.Error()))
			}
		}
	}

	if check {
		switch {
		case p.HasConflicts():
			if !quiet {
				fmt.Fprintf(stdout, "belay: %s conflicts\n", out.count(conflictCount(p.Actions), sgrRed))
			}
			return 2
		case p.HasChanges():
			if !quiet {
				fmt.Fprintln(stdout, out.yellow("belay: changes pending"))
			}
			return 1
		default:
			if !quiet {
				fmt.Fprintln(stdout, out.green("belay: in sync"))
			}
			return 0
		}
	}

	res := apply.Run(p, roots)
	res.Errors = append(res.Errors, apply.Track(p.Track)...)
	res.Errors = append(res.Errors, runHooks(stdout, stderr, runs, p, home)...)
	for _, err := range res.Errors {
		fmt.Fprintln(stderr, errs.red("belay: "+err.Error()))
	}
	if !quiet {
		fmt.Fprintf(stdout, "belay: %s applied, %s conflicts, %s errors\n",
			out.count(res.Applied, sgrGreen), out.count(res.Conflicts, sgrRed), out.count(len(res.Errors), sgrRed))
	}
	if len(res.Errors) > 0 || res.Conflicts > 0 {
		return 2
	}
	return 0
}

// conflictCount reports how many planned actions cannot be applied because the
// target already holds different content. A check reports it the way it reports
// pending changes and a clean run, so every outcome ends with a summary line.
func conflictCount(actions []plan.Action) int {
	n := 0
	for _, a := range actions {
		if a.IsConflict() {
			n++
		}
	}
	return n
}

// localConfigPath returns the local config file: the flag, else
// $XDG_CONFIG_HOME/belay/config.toml, else $HOME/.config/belay/config.toml.
// XDG is honored on every platform.
func localConfigPath(flagValue string) string {
	if flagValue != "" {
		return flagValue
	}
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "belay", "config.toml")
	}
	return filepath.Join(os.Getenv("HOME"), ".config", "belay", "config.toml")
}

// resolve finds the repo root when none is configured: the nearest
// .belay/config.toml walking up, else the git toplevel if it holds packages.
// The current directory is never a fallback.
func resolve() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if found := walkUp(cwd, func(d string) bool { return exists(filepath.Join(d, manifest.RepoConfigRel)) }); found != "" {
		return found, nil
	}
	const hint = "name one with -C DIR, or record one with belay init DIR"
	if found := walkUp(cwd, func(d string) bool { return exists(filepath.Join(d, ".git")) }); found != "" {
		// A git project without packages is not a dotfiles repo: running it
		// would prune the links that point into it.
		pkgs, err := plan.Discover(found, manifest.Default())
		if err != nil {
			return "", err
		}
		if len(pkgs) == 0 {
			return "", fmt.Errorf("no dotfiles repo found (%s has no %s and no packages); %s", found, manifest.RepoConfigRel, hint)
		}
		return found, nil
	}
	return "", fmt.Errorf("no dotfiles repo found; %s", hint)
}

func walkUp(dir string, match func(string) bool) string {
	for d := dir; ; d = filepath.Dir(d) {
		if match(d) {
			return d
		}
		if filepath.Dir(d) == d {
			return ""
		}
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func formatAction(a plan.Action, home string, p painter) string {
	target := plan.Abbrev(a.Target, home)
	var symbol string
	switch a.Type {
	case plan.Create:
		symbol = "+"
	case plan.Relink, plan.Migrate, plan.Replace, plan.Render:
		symbol = "~"
	case plan.Adopt, plan.Backup:
		symbol = ">"
	case plan.Prune, plan.UnlinkLink, plan.RemoveDir:
		symbol = "-"
	case plan.Conflict:
		symbol = "!"
	case plan.Missing:
		symbol = "?"
	default:
		symbol = string(a.Type)
	}
	line := p.marker(symbol) + " " + target
	if a.IsConflict() && a.Blockage != nil {
		return line + formatBlockage(a, home, p)
	}
	switch a.Type {
	case plan.Create, plan.Relink, plan.Replace, plan.Adopt, plan.Backup:
		if a.Source != "" {
			line += " -> " + plan.Abbrev(a.Source, home)
		}
	}
	if a.Detail != "" {
		line += " " + p.dim("("+a.Detail+")")
	}
	return line
}
