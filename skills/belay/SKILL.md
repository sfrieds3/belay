---
name: belay
description: Help a user configure belay dotfiles deployment, including repo config in .belay/config.toml, the local config in ~/.config/belay/config.toml, multiple repos, profiles, per-repo scoping, shared directories, optional groups, and shell completion.
---

# belay

belay links dotfiles repos into `$HOME`. The repo layout decides most of it:
top-level dirs with `dot-*` entries are packages, and `dot-` becomes `.` at every
depth (`pkg/dot-config/nvim/init.lua` -> `~/.config/nvim/init.lua`).

## Where config lives

- **Repo config:** `<repo>/.belay/config.toml`, optional, committed.
- **Local config:** `$XDG_CONFIG_HOME/belay/config.toml` (usually
  `~/.config/belay/config.toml`), per machine, merges over every repo config.
- **Repo root resolution:** `-C DIR`, else the nearest `.belay/config.toml`
  walking up, else the local config's `repo` key, else the git root if it holds
  a package. There is no cwd fallback, and home or a parent of it is rejected.

Never invent a second config format. Repo settings go under `.belay/`, machine
settings in the local config. Top-level local `[links]` are machine-wide and are not merged into each repo.

## First-time setup

`belay init [DIR]` records DIR (default: the current git root) in the local
config so a bare `belay` works from anywhere; `-p NAME` records a profile the
repo defines. It deploys nothing, is safe to rerun, and prints the edit instead
of rewriting existing lines. Preview with `belay init -n`.

## Inspect before changing

```sh
belay -n                     # dry run: the plan, exit 1 if anything would change
belay --check --color never  # same, scriptable
belay --names                # package and group names across the configured repos
belay -C DIR -n              # one repo only; needed for a new, empty repo
```

Output markers: `+` create, `~` relink/migrate/replace, `-` prune, `!` conflict,
`?` missing source (skipped, not an error). Exit codes: 0 ok, 1 pending changes
under `--check`, 2 conflicts/errors.

## Common recipes

**Force a directory to stay real (per-file links):**

```toml
shared = ["ssh", "~/.config/demo"]  # a package name or a ~/target dir
```

or drop a `.belay-shared` file in the source directory. Without this, a directory
is linked whole when it can be, except `~/.config`, `~/.local`, `~/.local/bin`,
`~/.local/share`, `~/.local/state`, `~/.ssh`, `~/.gnupg`, `~/Library` and
`~/Library/Application Support`, which are always real and need no `shared`
entry. `shared` entries are global across the repos in a
run.

**Add a second repo (e.g. work dotfiles) in one command:**

```toml
# ~/.config/belay/config.toml
repos = ["~/dotfiles", "~/code/work-dotfiles"]
```

Then `belay` runs both as one folded plan, so both may contribute to
`~/.config/nvim`. `-C` is repeatable and overrides this list.

**Select a profile:** a profile is a named selection. The repo defines what it
means; the local config picks it.

```toml
# <repo>/.belay/config.toml
[profiles.work]
with = ["work"]       # optional groups
packages = ["nvim"]   # replaces the default selection
```

This selects `nvim` plus the `work` group, without selecting the other default packages.

```toml
# ~/.config/belay/config.toml
profile = "work"
# a profile may also choose the repos:
[profiles.work]
repos = ["~/dotfiles", "~/code/work-dotfiles"]
```

`belay --profile other` overrides the active profile. Plain `belay` removes managed links outside the new selection: preview with `belay -n`, or use `--no-prune` to retain them. Naming packages or groups or passing `--with` only adds or repairs links; the legacy `packages` field also keeps unselected links for that repo.

**Add a machine-wide link:** put it in the top-level `[links]` table in the local config. It is planned once regardless of repo selection and deployed when no positional package or group names are given. Use an absolute or `~/...` source, which may be outside all repos. A machine-wide link cannot claim a target also declared by a repo.

```toml
[links]
"~/.local/bin/demo" = "~/code/demo/bin/demo"
```

**Override a repo on one machine:** scope local settings to a repo path. Project entries are merged last and can replace a link declared by that repo.

```toml
[projects."~/dotfiles"]
shared = ["ssh"]

[projects."~/dotfiles".links]
"~/.config/demo.conf" = "extras/demo.conf"
```

Links into external checkouts differ per machine; a missing source is skipped
(not an error), and a project-scoped entry can repoint the target.

**Per-machine file content (templates):** name a file `*.tmpl` and belay
renders it with Go `text/template` into `<package>/.belay/generated/`, linking
the target there. Data: `.OS`, `.Arch`, `.Hostname`, `.User`, `.Home`, and
`.Vars.<name>.<key>` from `<repo>/.belay/vars/<name>.toml` (committed defaults)
merged under `$XDG_CONFIG_HOME/belay/vars/<name>.toml` (machine overrides, win;
later repos win over earlier ones). `skip = ["*.tmpl"]` opts a repo out.
`belay render TARGET|PACKAGE [--diff]` prints without writing; `belay vars
[--show]` lists the merged sets. An edited generated file is a conflict, not
overwritten: move the change into the template, or delete the generated file
to discard it. belay keeps `generated/` in `<package>/.belay/.gitignore` and
won't render over files git tracks.

**Optional groups and packages:** `[optional.NAME]` holds packages one level down, or makes a same-named top-level package optional without moving it. For example, put `[optional.nvim]` and `when = { os = "darwin" }` in the repo config to select the existing `nvim/` package by default on macOS. Nested packages take precedence; set `dir` explicitly to always use a group container. Use `when = { os = "darwin" }` or `when = { hostname = "box" }` to include the group by default on matching machines. If both keys are present, both must match exactly. Positional names and profile `packages` replace the default selection; `-w NAME`, `--with all`, naming the group/package, and profile `with` still work regardless of `when`. A local `when` replaces the whole repo condition; `when = {}` makes the group manual again.

**Explicit links:** `[links]` (target -> source) places a single link, whole dir
or file, at an exact path. The parent is created real, so it is never buried in a
package's whole-dir link. Group-scoped links go under `[optional.NAME.links]`.

**Bring one existing file under management:** `belay add PATH PACKAGE` moves a
file or directory from home into the package with `dot-` renaming
(`~/.config/foo` -> `PACKAGE/dot-config/foo`), creating the package if needed,
then links it back. Preview with `belay add -n PATH PACKAGE`. Nothing moves if
the package's plan has a conflict; when a lone package would link an existing
parent like `~/.demo` whole, add `shared = ["~/.demo"]` first. Use `--adopt` instead to
pull in many existing files at once.

## Guardrails

- Show the `-n` plan before writing to a user's home or editing their config.
- A real file or foreign symlink at a target is a conflict: belay will not
  touch it. Ask the user to move it aside.
- Local `[optional.NAME.links]` still need a `[projects."PATH"]` scope with multiple repos. Top-level local `[links]` do not.
- Completion: `belay completion zsh|bash|fish` (zsh autoloads `_belay` from
  `fpath`).
