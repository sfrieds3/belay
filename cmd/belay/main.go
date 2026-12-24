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

Each top-level directory with a dot-* entry is a package; dot-* entries deploy
into home with dot- renamed to . at every depth. Directories shared by two or
more packages, and parents like ~/.config and ~/.ssh, become real directories,
everything else is linked whole.
Top-level packages deploy by default. In the repo's .belay/config.toml, put
[optional.desk] to make desk optional, then [profiles.work] with a line
with = ["desk"] to add it to the defaults for work. Choose profile = "work"
in the local config (see --local-config below), or use -p work for one run.
Use when = { os = "darwin" } for an optional group that's tied to an OS.

Usage:
  belay [flags] [PACKAGE|GROUP...]
  belay init [flags] [DIR]
  belay diff [flags] [PACKAGE|GROUP...]
  belay status [flags] [PACKAGE|GROUP...]
  belay doctor [flags]
  belay unlink [flags] PACKAGE|GROUP...
  belay add [flags] PATH PACKAGE
  belay render [flags] TARGET|PACKAGE...
  belay vars [flags]
  belay completion (zsh|bash|fish)

Flags go before or after the command and names; -- ends them, so
belay -- status deploys a package named status. Each command takes only the
flags that affect it; see belay COMMAND --help.

Flags:
  -C, --dir DIR            repo root to run (repeatable; default: the repos in
                           the local config, else the .belay/config.toml or git
                           root with packages found by walking up)
      --home DIR           target home (default: $HOME)
  -w, --with GROUP         deploy an optional group (repeatable; all = every
                           group)
  -p, --profile NAME       select a repo-defined profile for this run
      --local-config FILE  local config (~/.config/belay/config.toml or
                           $XDG_CONFIG_HOME/belay/config.toml if set)
      --no-local           skip the local config
      --no-foreign         doctor: hide foreign links
  -n, --check              dry run: print the plan; exit 1 if anything would
                           change
      --no-prune           do not remove stale links
      --adopt              adopt existing real files and directories into the
                           repo instead of conflicting
      --backup             move conflicting link targets aside before linking
  -q, --quiet              only print changes and errors
      --json               print the deploy, unlink, render, or vars result as
                           JSON
      --diff               render: show a diff instead of the file
      --show               vars: show values (they may be secrets)
      --names              print package and group names (for completion)
      --color WHEN         color output: auto, always, never (default auto)
      --version            print the version

Init records DIR (default: the current git root) in the local config so a bare
belay works from anywhere; see belay init --help.
Plain belay makes links match the machine's selection, removing the rest.
Naming packages or groups deploys only those, without the profile's groups.
--with adds a group. Neither removes other packages' links.
Diff prints the plan's content changes as unified diffs without changing files.
Status reports installed links and deployment issues without changing files.
Doctor reports layout problems across all packages and groups without writing.
Unlink removes links only for explicitly named packages or groups, regardless
of the profile; use -n to preview removals.
Add moves one file or directory from home into a package (dot- renamed) and
links it; see belay add --help.
Render prints what a template (.tmpl entry) deploys, addressed by target path
(~/... or absolute) or by package name; it writes nothing. Vars lists the
merged variable sets (repo .belay/vars defaults, then the local ones) with
values redacted unless --show.

Exit codes: 0 ok, 1 changes pending (--check), drift/broken links (status), or findings (doctor),
2 conflicts or errors.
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
	fs.Var(&dirs, "C", "repo root `DIR` (repeatable)")
	fs.Var(&dirs, "dir", "repo root `DIR` (repeatable)")
	fs.StringVar(&home, "home", "", "target home `DIR` (default: $HOME)")
	fs.Var(&with, "w", "deploy an optional `GROUP` (repeatable; all = every group)")
	fs.Var(&with, "with", "deploy an optional `GROUP` (repeatable; all = every group)")
	fs.BoolVar(&noPrune, "no-prune", false, "do not remove stale links")
	fs.BoolVar(&adopt, "adopt", false, "adopt existing real files and directories into the repo")
	fs.BoolVar(&backup, "backup", false, "move conflicting link targets aside before linking")
	fs.StringVar(&profile, "p", "", "active profile `NAME`")
	fs.StringVar(&profile, "profile", "", "select repo-defined profile `NAME` for this run")
	fs.StringVar(&localConfig, "local-config", "", "local config `FILE`")
	fs.BoolVar(&noLocal, "no-local", false, "skip the local config")
	fs.BoolVar(&noForeign, "no-foreign", false, "hide foreign links")
	fs.BoolVar(&check, "n", false, "dry run")
	fs.BoolVar(&check, "check", false, "dry run: print the plan; exit 1 if anything would change")
	fs.BoolVar(&jsonOutput, "json", false, "print the result as JSON")
	fs.BoolVar(&namesOnly, "names", false, "print package and group names (for completion)")
	fs.BoolVar(&quiet, "q", false, "quiet")
	fs.BoolVar(&quiet, "quiet", false, "only print changes and errors")
	fs.StringVar(&color, "color", string(colorAuto), "color output `WHEN`: auto, always, never (default auto)")
	fs.BoolVar(&showVer, "version", false, "print the version")
	var diffOutput, showValues bool
	fs.BoolVar(&diffOutput, "diff", false, "show a diff instead of the rendered file")
	fs.BoolVar(&showValues, "show", false, "show values (they may be secrets)")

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
	roots, err := repoRoots(dirs, local, active.name, cfgHome, targetHome(home), nil)
	if err != nil {
		fail(err.Error())
		return 2
	}
	if len(roots) > 1 && hasGroupLinks(local) {
		fail("local [optional.NAME.links] must be scoped per repo with [projects] when running multiple repos")
		return 2
	}
	runs, err := repoRuns(roots, local, active.name, repoRunOptions{home: cfgHome, explicitRepos: len(dirs) > 0, warn: warn})
	if err != nil {
		fail(err.Error())
		return 2
	}
	if err := active.validate(local, runs, len(dirs) > 0); err != nil {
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
	vars, err := loadVars(roots, localConfig, noLocal)
	if err != nil {
		fail(err.Error())
		return 2
	}
	positional := args
	if command == "render" || command == "vars" {
		// Their arguments name targets or packages to print, not a selection.
		positional = nil
	}
	opts := plan.Options{
		Repos: repoSpecs(runs), Home: home, LocalLinks: localLinks(local), LocalShared: explicitRepoShared(dirs, local), Vars: vars,
		With: with, Packages: positional, NoPrune: noPrune, Adopt: adopt, Backup: backup,
		// A missing inherited profile must not turn defaults into a new selection.
		Converge: len(positional) == 0 && len(with) == 0 && (profile != "" || inheritedProfileDefined(local, runs)),
	}
	build := plan.Build
	switch command {
	case "diff":
		return cmdDiff(stdout, out, fail, opts, home, quiet)
	case "status":
		return runStatus(stdout, out, fail, opts, quiet)
	case "render":
		if err := cmdRender(stdout, opts, home, args, diffOutput, jsonOutput); err != nil {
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
		return deployJSON(stdout, fail, roots, p, check)
	}
	return deploy(stdout, stderr, out, errs, home, roots, p, check, quiet)
}

func deploy(stdout, stderr io.Writer, out, errs painter, home string, roots []string, p *plan.Plan, check, quiet bool) int {
	for _, a := range p.Actions {
		fmt.Fprintln(stdout, formatAction(a, home, out))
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
// .belay/config.toml walking up, else the local config repo key, else the git
// toplevel if it holds packages. The current directory is never a fallback.
func resolve(local *manifest.Config) (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if found := walkUp(cwd, func(d string) bool { return exists(filepath.Join(d, manifest.RepoConfigRel)) }); found != "" {
		return found, nil
	}
	if local != nil && local.Repo != "" {
		return local.Repo, nil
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
