# Reference

## Command line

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
```

Flags can go before or after the command and names. A flag the command does not use is an error.

## belay skill

`belay skill` installs the agent skill bundled in the binary, so no checkout is needed. It writes to `~/.agents/skills` by default; `--claude`, `--pi` or `--all` choose other places, and `--local` uses the current git repo instead of home. After upgrading, run it with `--overwrite` to replace the old copy.

```sh
belay skill --agents --claude
```

## Config files

| File | Holds |
| --- | --- |
| `<repo>/.belay/config.toml` | What the repo deploys. Committed, and optional. |
| `~/.config/belay/config.toml` | Settings for this machine. `$XDG_CONFIG_HOME/belay/config.toml` if that is set, on every platform. |

Unknown keys are errors. Missing files are fine.

| Key | Repo | Local | Meaning |
| --- | --- | --- | --- |
| `[optional.NAME]` | yes | yes | A [package or group](selection.md) that is not deployed by default. Takes `dir`, `when` and, in the repo, `links`. |
| `[profiles.NAME]` | yes | | A list of optional groups, `with = [...]`. |
| `profile` | | yes | The profile this machine uses. |
| `repos` | | yes | The [repos](multiple-repos.md) a plain run deploys. |
| `[links]` | yes | yes | [Explicit links](links.md). |
| `shared` | yes | yes | Packages or folders to [keep real](layout.md#keep-a-folder-real). |
| `include` | yes | yes | [Non-dot entries](layout.md#non-dot-entries) to deploy, by package. |
| `skip` | yes | yes | File name patterns to ignore. |
| `[hooks.NAME]` | yes | yes | [Commands](hooks.md) to run after a package deploys. |
| `[projects."PATH"]` | | yes | Settings for [one repo](multiple-repos.md#settings-for-one-repo). |

Local settings are added to the repo's. `shared`, `skip`, `include` and hook lists are combined. For `[optional.NAME]`, a local `dir` or `when` replaces the repo's, and `when = {}` turns the condition off. `[projects]` settings are applied last.

A `shared` or `include` entry that matches nothing is an error, except for local entries on a `-C` run.

`links` cannot be a package name, a package name cannot start with `optional.`, and `all` cannot be a group name.

## Which repo belay uses

1. `-C DIR`
2. `repos` in the local config
3. The nearest directory above you with a `.belay/config.toml`
4. The Git root, if it holds a package

Otherwise belay stops with exit code 2. It never uses the current directory by default, and never accepts your home or a directory above it.

## belay init

`belay init [DIR]` adds a repo, by default the current Git root, to the local config. It deploys nothing and is safe to run again. An explicit DIR may be a new, empty repo. New keys go above what is already in the file. If an existing line would have to change, it prints the edit for you to make and exits 2.

## Output

| Marker | Meaning |
| --- | --- |
| `+` | Create |
| `~` | Relink, convert between a link and a folder, or render |
| `>` | Adopt or back up |
| `-` | Remove |
| `!` | Conflict |
| `?` | The link's source is missing; nothing changes |

A conflict over a path belay wants is followed by indented lines:

```
! ~/.config/demo
    wants:  link to ~/dotfiles/demo/dot-config/demo/  (directory)
    found:  real directory
    clash:  config.toml  (real file here, differs from the repo's)
    fix:    move it aside, or run belay --backup
```

- `wants` is what belay meant to put there, and `found` is what is there now. `why` replaces `found` when the reason is something else, such as a failed `--adopt` check.
- `clash` lists the files that stop belay from keeping a real directory and linking inside it.
- `holds` lists the links that belong in a folder belay cannot create because something else is at that path.

Conflicts from `unlink` and templates stay on one line.

Color is on in a terminal. Use `--color always` or `--color never` to override that. `NO_COLOR` and `TERM=dumb` turn it off.

## Exit codes

| Command | 0 | 1 | 2 |
| --- | --- | --- | --- |
| `belay`, `add`, `unlink` | Done, or nothing to do | Would change something (`-n`) | Conflicts or errors |
| `init` | Recorded, or already there | Would record (`-n`) | Errors, or an edit to make by hand |
| `status` | In sync | Drift, dangling links, or missing link sources | Conflicts or errors |
| `which` | A package or config link places it | Nothing places it | Errors |
| `diff` | Done, with or without differences | | Conflicts or errors |
| `doctor` | No problems | Problems found | Invalid usage, or no repo to check |
| `render`, `vars`, `completion` | Done | | Errors |

## status and doctor

`belay status` compares this machine with its selection. It lists every managed link, links it does not manage in the folders it uses, and what a run would change. It accepts the same `-C`, `-p`, `-w` and names as a deploy.

`belay doctor` checks every package and group, not only the ones this machine deploys. It reports config and variable errors, files claimed twice, broken templates, blocked paths, foreign and dangling links, and leftover rendered files. It does not report links you just haven't deployed yet. `--no-foreign` hides links belay does not manage.

Both are read-only.

## belay which

`belay which PATH` reports who places a path: the repo and package, or the config link, and the source it points at. PATH is absolute, relative to the current directory, or `~/...`.

The answer comes from the full layout, so it covers every package of every repo in the run, selected or not, and config links, generated templates and local `[links]` entries as well as plain package entries. A path below a linked directory reports that directory and the source the path resolves to. A path no package or config link places is reported as `foreign` (a link belay did not make) or `unmanaged` (a real file or directory), and exits 1. It is read-only and accepts the same `-C`, `-p` and `--home` as a deploy.

## JSON

`belay --json` and `belay unlink --json` print one report, with or without `-n`:

```json
{
  "mode": "check",
  "actions": [{"type": "create", "target": "/home/demo/.vimrc", "source": "/home/demo/dotfiles/vim/dot-vimrc", "detail": ""}],
  "summary": {"changes": 1, "applied": 0, "conflicts": 0, "errors": 0},
  "errors": []
}
```

- `mode` is `check` with `-n`, otherwise `apply`.
- `actions` is the plan in order, in both modes. It is not a list of what succeeded.
- `type` is `create`, `relink`, `migrate`, `replace`, `adopt`, `backup`, `render`, `prune`, `unlink`, `rmdir`, `conflict` or `missing`.
- `target` and `source` are absolute paths. `source` and `detail` are empty when they don't apply. A `conflict` over a path belay wants has the `source` it meant to link there. A `backup` action also has a `backup` path.
- `summary.changes` leaves out conflicts and missing sources. `summary.applied` counts changes that succeeded, and `summary.errors` counts ones that failed, with messages in `errors`.

Exit codes are the same as without `--json`. If belay cannot build a plan at all, it prints the error to stderr and no JSON.

`belay render --json` prints a list of templates with `target`, `source`, `generated`, `package` and `content`. `belay vars --json` prints each variable set as an object, with values hidden unless you pass `--show`. The other commands do not support `--json`.

## Shell completion

```sh
belay completion zsh > "${fpath[1]}/_belay"
belay completion bash > /etc/bash_completion.d/belay
belay completion fish > ~/.config/fish/completions/belay.fish
```

## Exact rules

**What belay manages.** A link is belay's if it points to something a repo in the run deploys, or to a path in one of those repos that no longer exists. A link to anything else in a repo, such as its docs or the repo itself, is yours. A link to a file outside the repos is belay's only at the exact path your config names. The same repo reached through a symlink counts as the same repo.

**What belay removes.** A plain run removes its own links that are outside the selection. It looks in home, in the folders the repos use, and in folders it created earlier. It never searches the rest of your home or follows a linked folder. Outside home, it checks only paths named in the config. If a template fails to render, working links are kept.

**Folders.** The layout comes from the repos, not from which packages you select, so `belay nvim` and `belay` agree on which folders are real. A real folder becomes a single link only when it holds nothing but folders and belay's own links. belay creates `~/.ssh` and `~/.gnupg` with mode 0700, and leaves existing modes alone.

**Links.** Links into a repo are relative, so you can move the repo and home together. Links to anything else are absolute.

**Repeat runs.** Running belay twice changes nothing the second time.

## Deprecated settings

These local config settings still work, with a warning:

| Setting | Use instead |
| --- | --- |
| `[projects."PATH".links]` | `[links]` in the local config, with a full or `~/...` path |
| `[optional.NAME.links]`, also under `[projects."PATH"]` | `[links]` in the local config, or the group's links in the repo's config |

## Removed settings

belay stops before changing anything if a config still uses one of these, and names the file and the replacement. `belay doctor` reports them too, and skips its other layout checks.

| Setting | Use instead |
| --- | --- |
| `when.hostname` | A [profile](selection.md#give-a-machine-a-profile) |
| Profile `packages` | Mark packages that aren't for every machine `[optional.NAME]`, and list the ones you want in the profile's `with` |
| Profile `repos` | Top-level `repos` in the local config, or `-C` for one run |
| `[profiles.NAME]` in the local config | Define it in the repo's config; keep only `profile = "NAME"` locally |
| `repo = "PATH"` | `repos = ["PATH"]` |

`repos` applies everywhere, while `repo` gave way to a `.belay/config.toml` above the current directory.
