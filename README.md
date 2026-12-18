# belay

<img src=".github/belay-avatar.svg" width="144" height="144" alt="Mint climbing carabiner clipped to an orange rope">

[![CI](https://github.com/sfrieds3/belay/actions/workflows/ci.yml/badge.svg)](https://github.com/sfrieds3/belay/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/sfrieds3/belay)](https://github.com/sfrieds3/belay/releases/latest)
[![Go](https://img.shields.io/github/go-mod/go-version/sfrieds3/belay?logo=go)](https://go.dev)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

A small Go CLI that links one or more dotfiles repos into place, replacing GNU Stow. The repo's folder structure decides what gets linked and where: packages are top-level directories, `dot-` entries deploy into home with `dot-` renamed to `.`, and directories shared by two or more packages, plus well-known parents like `~/.config`, are created real so each can keep its own entries there.

Why: no manifest of every link, no folding surprises, scoped pruning, relative symlinks that survive moving the repo, and JSON-free, scriptable exit codes.

## Packages

A package is a top-level directory (not hidden) that contains at least one `dot-*` entry. Only those top-level `dot-*` entries deploy; everything else at the package root (`README.md`, tests, `.gitignore`, markers) is ignored unless you [include](#non-dot-entries) it.

```
demo/
  dot-config/
    demo/
      init.conf
  dot-bashrc
example/
  dot-config/
    example/
      config.toml
```

`demo/dot-config/demo/init.conf` becomes `~/.config/demo/init.conf`, and `demo/dot-bashrc` becomes `~/.bashrc`. Naming applies at every depth: any `dot-foo` component becomes `.foo`.

A `##` selector picks one variant per machine, and the selector is stripped before the name deploys: `dot-gitconfig##os.darwin` is `~/.gitconfig` on macOS, `dot-gitconfig##host.box` is `~/.gitconfig` where the hostname is `box`, and a plain `dot-gitconfig` is the fallback. Host beats OS beats the plain name; a name whose variants all fail to match deploys nothing. `os.NAME` matches `runtime.GOOS` (`darwin`, `linux`, ...) and `host.NAME` matches `os.Hostname()` exactly, so both are case-sensitive. Any other selector is an error, and a name with no selector is unaffected.

An optional group (`[optional.NAME]`) can hold packages one level down or select a single top-level package. Optional packages count when deciding which directories are shared, but only deploy when selected by a profile, selected explicitly (by name or `--with`), or enabled by an OS condition.

Package names cannot be `links` or start with `optional.`; those names are reserved for config links. An optional group cannot be named `all`, which selects every group in `--with all`.

### Non-dot entries

To deploy something like `~/bin` from a package, list it under `[include]` by package name:

```toml
[include]
demo = ["bin", "Library"]   # demo/bin -> ~/bin, demo/Library -> ~/Library
```

Entries are exact names at the package root: no paths, globs, or hidden names. Name what deploys, so `bin` also matches `bin##os.darwin` and `notes` matches `notes.tmpl`. Included entries then follow every rule dot entries do, including folding, `dot-` renaming inside them, and `skip`. A directory with only included entries is a package. An entry that matches nothing in any repo of the run is an error, except that `-C` ignores unmatched entries from the local config. If you stop including a name, belay no longer manages its link: `belay status` lists it as foreign, and you remove it yourself.

Belay always keeps `~/Library` real and links inside it. Another directory that already exists in `$HOME`, such as `~/bin`, conflicts with a whole-directory link, so mark it shared (`shared = ["~/bin"]`) to link inside it.

## Getting started

```sh
belay init ~/dotfiles   # record the repo in the local config
belay -n                # preview what would be linked
belay                   # link it
```

`belay init [DIR]` adds DIR (default: the current git root) to the local config, so a bare `belay` works from anywhere. It deploys nothing and is safe to rerun. If the repo defines profiles, init lists them and `-p NAME` records one for this machine. The default git root must hold a `.belay/config.toml` or a package, while an explicit DIR may be a new, empty repo; home and its parents are rejected. New keys go above an existing config's contents, which are kept as they are. When recording the repo or profile would mean changing an existing line, init prints the edit and exits `2`. `-n` previews and exits `1` if anything would change. To deploy a package named `init`, use `belay -- init`.

## Folding

The layout is decided from the repo, across all packages (default and optional groups), never from what already exists in `$HOME`. A target directory is created real, with its contents linked individually, when any of these holds:

- it is home, or an ancestor of a home-level entry (home is always real);
- it is one of the fixed parents: `~/.config`, `~/.local`, `~/.local/bin`, `~/.local/share`, `~/.local/state`, `~/.ssh`, `~/.gnupg`, `~/Library` or `~/Library/Application Support`;
- entries from two or more packages (from any repo) land in it or below it;
- it is marked shared: a `.belay-shared` file in the source directory, a `shared` config entry naming the package (every directory in it becomes real, like `stow --no-folding`), or a `shared` entry naming a `~/path` target directory;
- it is an ancestor of a real directory;
- it is an ancestor of an explicit config link target (see below);
- a descendant needs `dot-` renaming (a whole-directory link would expose the `dot-` name);
- it holds a `##` alternate or a `.tmpl` template, even one that did not match or select (a whole-directory link would expose the variant names or the `.tmpl` suffix).

Every other directory is linked whole at its highest non-real level, and files whose parent is real are linked individually. Because unselected packages count too, `belay nvim` and `belay -w work` always produce the same layout.

Many programs write their own files, credentials included, into the fixed parents, so belay never links one of them for a package, even a lone one. It only creates those that something deploys into, and creates `~/.ssh` and `~/.gnupg` with mode 0700; existing modes are left alone. An explicit `[links]` entry naming one of them is still placed as written. If an earlier run linked one whole, the next run that deploys into it migrates the link to a real directory. Anything apps wrote through the old link is in the repo and stays there, linked back into place (junk and `skip` matches are not linked), so check `git status` for files you don't want to commit.

## Config

`.belay/config.toml` at the repo root is optional:

```toml
shared = ["ssh", "~/.config/demo"]
skip = ["*.swp"]        # extra junk patterns
include = { demo = ["bin"] }  # deploy demo/bin as ~/bin

[optional.work]        # a group of packages
dir = "personal"       # repo-relative, default the group name

[optional.nvim]        # make the existing top-level nvim/ package optional
when = { os = "darwin" }
```

To make an existing top-level package optional, name it in `[optional.NAME]` and omit `dir`. For example, `[optional.nvim]` above uses `nvim/dot-config/` in place; no files need to move. If the directory contains nested packages, it remains a group of those packages. Set `dir` explicitly (even to `"nvim"`) to always treat the directory as a group container.

Use `when = { os = "darwin" }` for an optional group that should deploy automatically on that OS (`darwin`, `linux`, etc.). An explicit selection can still deploy the group on another OS. A plain run prunes managed links from groups that no longer match or are no longer in the machine's profile.

Unknown keys are errors. A `shared` entry must match a package or planned target directory, except that `-C` ignores unmatched top-level `shared` entries from the local config. Built-in junk (`__pycache__/`, `*.pyc`, `.DS_Store`, `.belay-shared`) is always skipped inside deployed trees.

A local config at `$XDG_CONFIG_HOME/belay/config.toml` (falling back to `$HOME/.config/belay/config.toml`, on every platform) merges on top of each repo config: `shared` and `skip` concatenate, `include` lists concatenate per package, `[optional.NAME]` merges per name with the local `dir` winning and a local `when` replacing the whole condition (`when = {}` disables auto-selection), and `[hooks.NAME]` merges per package by appending commands. For example:

```toml
repos = ["~/dotfiles", "~/code/work-dotfiles"]  # repos to run by default

[projects."~/dotfiles"] # overrides scoped to one repo, merged last
shared = ["ssh"]
```

Missing config files are fine; unknown keys are errors that name the file.

### Explicit links

You probably don't need this; use a package. If you need an explicit link, the left side is where the link goes, and the right side is what it points to:

```toml
[links]
"~/.local/bin/demo" = "~/code/demo/bin/demo"
```

**Every machine:** put it in the repo's `[links]` (`.belay/config.toml`). **Only this machine:** put it in the local config's `[links]`. If both name the same target, the local link wins, even over a group link. A local link and a package file at the same target are still an error. In a repo, `[optional.NAME.links]` is for links that come with that group.

- Targets use `~/...` or absolute paths. Local sources also use `~/...` or absolute paths; repo sources can be repo-relative as well. Config links keep their target's parents real for folding, even if the group isn't selected.
- Repo `[links]` deploy with the repo's defaults, and group links with their group. Local `[links]` deploy once across the run, when there are no positional package or group names. Naming a group neither installs the local override nor falls back to the group's link at that target. `unlink GROUP` leaves an installed local link alone.
- Without a local override, an optional group's file or link may share a leaf target with a default owner or another group, even across repos. Selecting both is an error naming both owners. Two default owners or two owners in the same group cannot share a target.
- A missing source is reported as `? TARGET (source missing: SOURCE)` and changes nothing, even if the repo's source exists. A plain run can prune an unselected group's installed link while its target and source are still known. Removing an override that points outside the repos can leave an installed link belay no longer recognizes. If it blocks deployment, check its destination and move the symlink aside or use `--backup` to preserve it.
- Older local `[projects."PATH".links]`, `[projects."PATH".optional.NAME.links]`, and `[optional.NAME.links]` still work and warn. Move machine-only links to local `[links]` (spell out repo-relative sources as absolute or `~/...` paths); put links that should follow a group in that group's repo config.

### Choose what a machine deploys

Top-level packages deploy everywhere unless you mark them optional. **Define the profile in the repo**: for an existing top-level `desk/` package that should deploy only on machines using the `work` profile, edit `<repo>/.belay/config.toml`:

```toml
[optional.desk]

[profiles.work]
with = ["desk"]
```

**Pick the profile on the machine**: set `profile = "work"` at the top level of `~/.config/belay/config.toml` (or `$XDG_CONFIG_HOME/belay/config.toml` if set). Plain `belay` deploys the defaults plus `desk`. Use `belay -n` to preview, or `belay -p work` to choose `work` for one run without editing local config. With multiple repos, each repo defines the groups that profile adds there. If the local choice is not defined in the repos selected by `-C`, those repos use their defaults; an unknown `-p` is an error.

### Migrate legacy config

These settings still work, but belay warns on stderr when it reads them.

| Deprecated spelling | Use instead |
| --- | --- |
| `when.hostname` | Include the group in a repo profile's `with` and set `profile = "NAME"` in the machine's local config. |
| Profile `packages` | Mark packages that aren't for every machine as `[optional.GROUP]`; add the wanted groups with `[profiles.NAME]` and `with = ["GROUP"]` in the repo config. |
| Profile `repos` | Set top-level `repos = ["PATH", ...]` in local config, or pass `-C PATH` for one run. |
| Local `[profiles.NAME]` | Define it in `.belay/config.toml`; keep only `profile = "NAME"` for the choice in local config. |
| Top-level local `repo = "PATH"` | Set top-level `repos = ["PATH"]` in local config. |

Without `-C` or `repos`, the repo is the nearest directory with a `.belay/config.toml` walking up, else the git root if it holds at least one package. With none of these, belay stops with exit code `2`; it never treats the current directory as a repo. The target home, and any directory above it, is never accepted as a repo.

## Multiple repos

`repos` (or repeated `-C`) runs several dotfiles repos in one combined plan. They are folded together as a single layout, so two repos can both contribute to `~/.config/nvim`: the directory becomes real and each repo's files are linked inside it. The same overlap rules apply across repos: an optional group in one repo can share a file or link target with a default owner or optional group in another, but selecting both repo owners is an error unless a local `[links]` entry overrides both repo links.

A link into a repo is belay's when it points to a deployable package entry, generated output, or a configured source (including their descendants), or when its destination in the repo has disappeared. Repo aliases count as the same repo. A link to the repo itself or its docs is foreign unless configured. External sources are managed only at their exact configured targets. A run never prunes links owned by a repo outside the run.

Folding covers the repos in the run and the ones in the local config, so `-C` to run just one of them produces the same layout: `~/.config/nvim`, made real by A+B, stays real when only A runs. The repos left out affect nothing else; none of their files are deployed or pruned. Repos that are only ever named with `-C` are not known to other runs. Shared entries are also global within the run: a package name in one repo's `shared` makes every same-named package directory real.

## Adding one file

`belay add PATH PACKAGE` brings a single existing file or directory under management: it moves PATH from home into the package with `dot-` renaming applied (`~/.foo` becomes `PACKAGE/dot-foo`, `~/.config/foo` becomes `PACKAGE/dot-config/foo`), then deploys that package so PATH is linked back.

```sh
belay add -n ~/.config/demo demo   # preview: prints the plan, moves nothing
belay add ~/.config/demo demo
```

- PATH must be a real file or directory inside home whose first component is a dot entry or a name PACKAGE [includes](#non-dot-entries), reached without symlinks. It must not already exist in the package (use `--adopt` to merge into an existing source), and a directory must not contain belay's links, relative symlinks pointing out of it (they would dangle after the move), or `dot-` names.
- PACKAGE is created as a top-level directory when no repo has it. With several repos, an existing package picks its repo; a new one needs `-C`.
- The move is planned before it happens: the package is deployed like `belay PACKAGE` (without pruning), and if that plan has any conflict nothing moves. A new lone package under `~/.config` needs nothing extra, because `~/.config` is always real. For other parents, such as a lone package under an existing `~/.demo`, belay would link the parent whole; add `shared = ["~/.demo"]` to the repo config and retry.
- Flags: `-C`, `--home`, `-p`, `--local-config`, `--no-local`, `-n`, `-q`, and `--color`, as for a normal run. They may follow PATH and PACKAGE.
- Exit codes match a normal run: `0` added, `1` would add (`-n`), `2` errors or conflicts.

## Unlinking packages

`belay unlink` removes installed links for the named packages or optional groups without deleting any repo files. It finds both whole-directory links and individual links in shared directories; it never follows a directory symlink to remove links inside it.

```sh
belay unlink -n demo work    # preview package demo and optional group work
belay unlink demo work
```

- Name at least one package or group. `-C` scopes the repos. Neither a profile nor an automatic `when` match adds anything to the unlink selection.
- Links for other packages and groups are left alone. Real files and foreign symlinks are never removed. Naming a group can remove its explicit links if they still point at the configured source; it does not remove top-level machine-wide `[links]`.
- An empty directory can be removed only if belay marked it when it created it. Pre-existing directories and directories from older deployments without that mark are left alone, even if empty. If the filesystem cannot store the mark, belay leaves the directory in place.
- `-n` and `--json` work as for deployment. Exit codes: `0` success or nothing to remove, `1` removals pending (`-n`), `2` conflicts or errors.

## Adopting existing files

`belay --adopt` turns a conflict into a migration: when a planned link target already exists as a real file or directory, belay moves it into the repo at the link's source path and then creates the link. This is stow's `--adopt`, useful for bringing a machine's existing config under management.

- Only real files and directories are adopted. Symlinks are never adopted: belay's own links are relinked or migrated as usual, and foreign symlinks stay conflicts.
- A file target replaces the source file. A whole-directory link target is merged into the source directory, and on a name collision the target's version wins: the home copy replaces the repo copy only if they are identical or Git can verify the repo copy is clean and committed. Repo-only files are kept. Belay's own links inside the target (symlinks into a repo of the run, for example left behind when a shared directory stops being shared) are dropped, not merged, so they never overwrite the repo files they point at. A type mismatch (a file where the repo has a directory) aborts before anything moves.
- Rendered template targets cannot be adopted. A differing repo copy that is untracked, ignored, modified, or cannot be verified by Git is a conflict. Commit the repo changes first, or move the home copy aside yourself.
- `--adopt --check` prints adopt actions with `>` and reports conflicts without changing anything. `belay diff --adopt` also shows these conflicts.
- Adopting writes into the repo, so review and commit the result (`git status` in the repo shows the adopted files).

## Backing up existing targets

Use `belay --backup` instead of `--adopt` to keep the existing target without changing the repo. Belay moves a conflicting file, directory, or foreign symlink beside the target as `TARGET.belay-bak` (or `.belay-bak.1`, `.belay-bak.2`, and so on), then creates the link. It never overwrites an earlier backup. If linking fails, it restores the original; if another entry now occupies the original name, it leaves the original at the backup path and reports that path.

- Preview the exact backup path with `belay -n --backup` or `belay diff --backup`. If the path becomes occupied before the move, the action fails without moving the target.
- `--backup` only handles occupied link targets. It does not clear blocked parent directories, and it does nothing for a missing link source.
- `--adopt` and `--backup` cannot be used together.

## Templates

A file whose name ends in `.tmpl` is rendered with Go `text/template` before it deploys, and the link points at the rendered copy: `git/dot-gitconfig.tmpl` deploys as `~/.gitconfig`.

Rendered output goes to `<package>/.belay/generated/<source path>`, inside the repo, so belay still owns the link. belay keeps the generated directory in step with the templates and out of git: it adds `generated/` to `.belay/.gitignore`, leaving your lines alone, and refuses to render if git already tracks files there (untrack them with `git rm -r --cached`).

Edit the template, not the deployed file. If a generated file was edited anyway (`git config --global` does this), that package's templates are reported as a conflict instead of overwriting it: move the change into the template (`belay render --diff TARGET` shows it), or delete the generated file to discard it. This relies on extended attributes; on filesystems without them, and on the first run over output from an older version, the generated file is simply re-rendered.

Templates see the machine and the variable sets:

| Value | Meaning |
| --- | --- |
| `{{ .OS }}` | `runtime.GOOS` (`darwin`, `linux`, ...) |
| `{{ .Arch }}` | `runtime.GOARCH` |
| `{{ .Hostname }}` | `os.Hostname()` |
| `{{ .User }}` | login name |
| `{{ .Home }}` | the target home |
| `{{ .Vars.NAME.KEY }}` | a variable from `NAME.toml` |

Variables come from `<repo>/.belay/vars/<name>.toml` (committed defaults) and `$XDG_CONFIG_HOME/belay/vars/<name>.toml` (per-machine overrides), merged in that order: every repo in run order (a later repo wins), then the local directory, which follows `--local-config` and is skipped by `--no-local`. Tables merge key by key; everything else is replaced. A missing variable is an error, never an empty string. Repo defaults are public, so secrets belong in the local file.

```toml
# ~/.config/belay/vars/personal.toml
email = "demo@example.com"
```

```
# git/dot-gitconfig.tmpl
[user]
  email = {{ .Vars.personal.email }}
  editor = {{ if eq .OS "darwin" }}nvim{{ else }}vim{{ end }}
```

`.tmpl` composes with `##` alternates: `.tmpl` is stripped first, then the selector, so `dot-gitconfig##os.darwin.tmpl` is the darwin variant, rendered. Only regular files render; a directory named `*.tmpl` is an error, and a static entry and a template entry deploying to the same target are a duplicate. A repo that already holds literal `*.tmpl` files can opt out with `skip = ["*.tmpl"]`.

`belay render TARGET|PACKAGE` prints what would deploy, writing nothing: a target path (`~/.gitconfig`) or a package name (every template it deploys), with `--diff` to compare against the generated file. `belay vars` lists the merged sets with values redacted; `--show` reveals them and `--json` prints either.

`belay diff` is read-only like `render --diff`, but covers the whole plan: for relink, replace, adopt, backup, and render actions it compares the current target with what the action would put there and prints a unified diff for every file whose content differs. Use it to review content changes before applying. Actions whose old and new contents match still get a header, and conflicts are reported as usual.

## Hooks

Optional per-package commands run after links are applied:

```toml
[hooks.bat]
post = ["bat cache --build"]              # only when bat's links changed
always = ["tmux source-file ~/.tmux.conf"] # after every apply that selects it
```

Hooks live in the repo config or the local config, keyed by package name. Each command runs through `sh -c` in the repo root with `BELAY_REPO`, `BELAY_PACKAGE`, and `BELAY_HOME` set.

`post` commands run when the apply changed something the package owns: a link created, relinked, replaced, or adopted, a rendered template rewritten, and so on. Editing a file inside a linked package does not count, because the symlink itself does not change; use `always` for work that should happen on every apply. `always` commands run for every selected package even when nothing changed.

Hooks run after the plan is applied, once per selected package in repo and package-name order, with `post` before `always`. They never run for `--check`, `status`, `diff`, `render`, `doctor`, or `unlink`. A failing hook is reported like an apply error: the remaining hooks still run, applied links stay in place, and the command exits 2. Hook output goes to stdout, or to stderr with `--json` so the report stays valid.

## Usage

```
belay links dotfiles repos into place.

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
  diff [PACKAGE|GROUP...]    show content changes as diffs
  doctor                     check every package for problems
  render TARGET|PACKAGE...   print what templates deploy
  vars                       list template variables
  completion SHELL           print a completion script (zsh, bash, fish)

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
      --color WHEN           auto, always, or never
      --version              print the version

Exit codes:
  0  ok
  1  changes pending (-n), drift (status), or problems found (doctor)
  2  conflicts or errors

Run belay COMMAND --help for a command's flags and details.
To deploy a package named like a command, use --, as in belay -- status.
```

Plain `belay` selects the default packages and the groups enabled for the machine, then makes managed links match: links outside that selection are removed. Use `-n` to preview or `--no-prune` to keep them. Naming packages or groups deploys only those, so `belay nvim` leaves out the profile's groups too, and `--with` adds a group; both only install or repair links and never remove or displace another package's. Unknown names are errors. Use `belay -- unlink` to deploy a package named `unlink`.

Flags go before or after the command and names, so `belay nvim -n` and `belay -n status` work; `--` ends them. A flag that a command would not use, such as `status --check`, is an error (exit `2`). `belay COMMAND --help` lists what each command takes.

Output is one line per action: `+` create, `~` relink, migrate, or render, `>` adopt or back up, `-` remove, `!` conflict, `?` missing source (no-op). On a terminal the markers are colored (green create, yellow relink, cyan adopt or back up, magenta remove, red conflict, dim missing) and the detail in parentheses is dimmed; `--color always` or `never` overrides the detection, and `NO_COLOR` or `TERM=dumb` disables auto color.

### Machine-readable output

Use `belay --check --json` to preview changes without writing files, or `belay --json` to apply them and report the result. `belay unlink --json` uses the same report, with or without `--check`. Each writes one JSON object to stdout:

```json
{
  "mode": "check",
  "actions": [{"type": "create", "target": "/home/demo/.vimrc", "source": "/home/demo/dotfiles/vim/dot-vimrc", "detail": ""}],
  "summary": {"changes": 1, "applied": 0, "conflicts": 0, "errors": 0},
  "errors": []
}
```

`mode` is `check` or `apply`. `actions` is the ordered plan in both modes, not a list of successful operations. Each action has a `type` (`create`, `relink`, `migrate`, `replace`, `adopt`, `backup`, `prune`, `unlink`, `rmdir`, `conflict`, or `missing`), an absolute `target`, an absolute `source` when applicable, and a human-readable `detail`. An inapplicable source or detail is an empty string. A `backup` action also has a `backup` field giving the absolute backup path.

`belay render --json` prints an array of rendered templates (`target`, `source`, `generated`, `package`, `content`) and `belay vars --json` prints the merged sets as an object of set name to key/value; both are separate shapes from the deploy report above, and vars values are redacted unless `--show`.

`summary.changes` counts planned change actions, excluding conflicts and missing-source no-ops. `summary.applied` counts change actions that completed successfully (always zero with `--check`). `summary.conflicts` counts planned conflicts; `summary.errors` counts apply failures, whose messages appear in the top-level `errors` array. Empty arrays are `[]`. Exit codes are unchanged: check mode returns `1` for pending changes, and either mode can return `2` with a valid report. If arguments, configuration, or planning fail before a report can be produced, belay writes the diagnostic to stderr instead.

`--quiet` and `--color` do not alter the JSON. `--json` is not supported with `status`, `doctor`, `--names`, or `--version`.

## Inspecting a deployment

`belay status` is read-only. It lists installed links by repo and package, identifies machine-wide links as `managed local [links]`, and shows what would need to change to match the selected deployment. Use it to preview a different repo set or profile:

```sh
belay status -C ~/dotfiles -C ~/work-dotfiles --profile work
```

The inventory covers every package of the supplied repos, including packages not selected by the profile or positional names. Links that a plain run would prune are drift, even if they still work. Status checks direct entries in home, layout directories, and previously created directories marked by belay, without descending through symlinks or searching unrelated unmarked directories. It reports foreign links in those layout directories and at planned paths, as well as foreign links into a supplied repo directly in home, but not unrelated home symlinks. Outside home it checks only explicit config link targets. Links into repos omitted from the run are foreign; healthy foreign links are informational unless they block the plan.

The action list uses the same repo, profile, package, and group selection as deployment, and respects `--no-prune`. Status does not take `--adopt` or `--check`. `--quiet` hides healthy managed links and the summary. Exit codes: `0` in sync, `1` drift, dangling links, or missing config sources, `2` conflicts or errors. To deploy a package named `status`, use `belay -- status`.

`belay doctor` reports layout problems in one read-only pass. It checks all packages and optional groups in the resolved repos, not just the ones a profile would deploy. It reports config and vars errors, duplicate targets that are invalid regardless of selection, template failures, blocked placements, foreign or dangling links in the status inventory, and orphaned `.belay/generated` directories. It does not report links or generated files that simply haven't been deployed yet. `--no-foreign` hides foreign links from the inventory, including dangling ones, while still reporting managed links, conflicts, and other findings.

```sh
belay doctor -C ~/dotfiles -C ~/work-dotfiles
```

Doctor uses the same repo, profile, local config, and home flags as status. If a config or vars file can't be loaded, checks continue with the readable inputs; for example, use `-C` to include repos that an invalid local config can no longer name. Exit codes: `0` no problems found, `1` findings on stderr, `2` invalid invocation. `--quiet` suppresses the clean summary. To deploy a package named `doctor`, use `belay -- doctor`.

## Completion

`belay completion SHELL` prints a completion script for `zsh`, `bash`, or `fish`. The scripts complete flags, subcommands, and package and group names from the repos resolved by `belay --names` (or `belay unlink --names`).

```sh
# zsh: on the fpath after compinit
belay completion zsh > "${fpath[1]}/_belay"
# bash
belay completion bash > /etc/bash_completion.d/belay
# fish
belay completion fish > ~/.config/fish/completions/belay.fish
```

## Safety rules

- A symlink is managed if it points to a deployable source or a missing destination in one of the run's repos, with repo aliases resolved. For sources outside those repos, only the exact configured target is managed. Foreign links and real files are conflicts unless an explicit `--adopt` or `--backup` applies.
- A plain run prunes managed links outside the current selection, unless you pass `--no-prune` or a repo-scoped run ignores an unavailable inherited profile. Naming packages or groups or passing `--with` never prunes links. Belay checks home, known layout directories, and directories it previously marked without following directory symlinks; outside home it checks only explicit config targets.
- An old folded directory symlink where a real directory is now wanted is migrated to a real directory and per-file links.
- When the plan wants a whole-directory link instead of a real directory, belay can re-fold it if it contains only directories and managed links. Links at planned paths must match. Stale links at unplanned paths can be removed as part of re-folding on a converging run. When it cannot re-fold, because the directory holds other files or links, or `--no-prune` or an additive run keeps stale links, belay keeps the directory and links the files inside it. It reports a conflict only if something sits where one of those links would go. `--adopt` and `--backup` still act on the directory as a whole.
- Links are relative when the source is inside any repo of the run, so a moved repo keeps working; config links to outside sources are absolute.
- Runs are idempotent: a second run reports nothing to do.

## Development

```sh
just build   # bin/belay
just test
just check   # gofmt, vet, race tests
just hooks   # enable the commit-msg hook
```

Commit messages follow [Conventional Commits](https://www.conventionalcommits.org/) (`type(scope): description`), because releases are versioned from them. `just hooks` enables the local `commit-msg` check; CI also validates every commit in a pull request.
