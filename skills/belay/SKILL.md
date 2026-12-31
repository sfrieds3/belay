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
- **Repo root resolution:** `-C DIR`, else the local config's `repos` list, else the nearest `.belay/config.toml` walking up, else the git root if it holds a package. There is no cwd fallback, and home or a parent of it is rejected.

Never invent a second config format. Repo settings go under `.belay/`, machine
settings in the local config.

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
under `--check`, 2 conflicts/errors. New and repointed links show `TARGET -> SOURCE`.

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

**Deploy a non-dot path (`~/bin`, `~/Library`):** only `dot-*` entries deploy
by default. Opt a package in by naming exact top-level entries. `~/Library` is
always real; if another directory such as `~/bin` already exists for real in
home, also mark it shared.

```toml
shared = ["~/bin"]
[include]
demo = ["bin", "Library"]
```

**Add a second repo (e.g. work dotfiles) in one command:**

```toml
# ~/.config/belay/config.toml
repos = ["~/dotfiles", "~/code/work-dotfiles"]
```

Then `belay` runs both as one folded plan, so both may contribute to
`~/.config/nvim`. `-C` is repeatable and overrides this list.

**Choose what a machine deploys:** Top-level packages deploy everywhere unless you mark them optional. To include an existing `desk/` package only on machines using the `work` profile, define this in `<repo>/.belay/config.toml`:

```toml
[optional.desk]

[profiles.work]
with = ["desk"]
```

Pick it on the machine: put `profile = "work"` at the top level of the local config (`~/.config/belay/config.toml`, or `$XDG_CONFIG_HOME/belay/config.toml` if set), or run `belay init -p work REPO`. Plain `belay` then deploys the defaults plus `desk` and removes managed links outside that selection; preview with `belay -n`, keep them with `--no-prune`, or override the choice for one run with `-p NAME`. Naming packages or groups or passing `--with` only adds or repairs links. With multiple repos, each repo defines what the profile adds there. `-C` can run a repo that doesn't define the local choice; an unknown `-p` still fails.

**Per-machine file content (templates):** name a file `*.tmpl` and belay
renders it with Go `text/template` into `<package>/.belay/generated/`, linking
the target there. Data: `.OS`, `.Arch`, `.Hostname`, `.User`, `.Home`, and
`.Vars.<name>.<key>` from `<repo>/.belay/vars/<name>.toml` (committed defaults)
merged under `$XDG_CONFIG_HOME/belay/vars/<name>.toml` (machine overrides, win;
later repos win over earlier ones). Put secrets in `NAME.secret.toml` beside
the local config: it adds to `.Vars.NAME` and diffs print its values as
`<redacted>` unless `--show`. `skip = ["*.tmpl"]` opts a repo out.
`belay render TARGET|PACKAGE [--diff]` prints without writing; `belay vars
[--show]` lists the merged sets. An edited generated file is a conflict, not
overwritten: move the change into the template, or delete the generated file
to discard it. belay keeps `generated/` in `<package>/.belay/.gitignore` and
won't render over files git tracks.

**Run a command after deploying:** `[hooks.PACKAGE]` with `post = [...]` (only when belay changed something for the package) or `always = [...]` (every run that selects it). Commands run through `sh -c` in the repo root; previews never run them.

**Optional groups and packages:** `[optional.NAME]` holds packages one level down, or makes a same-named top-level package optional without moving it. Nested packages take precedence; set `dir` explicitly to always use a group container. Use `when = { os = "darwin" }` for a group that should deploy automatically on macOS. Naming packages or groups deploys only those, without the profile's groups; `--with GROUP` adds a group. A local `when` replaces the whole repo condition; `when = {}` makes the group manual again.

**Bring one existing file under management:** `belay add PATH PACKAGE` moves a
file or directory from home into the package with `dot-` renaming
(`~/.config/foo` -> `PACKAGE/dot-config/foo`), creating the package if needed,
then links it back. Preview with `belay add -n PATH PACKAGE`. Nothing moves if
the package's plan has a conflict; when a lone package would link an existing
parent like `~/.demo` whole, add `shared = ["~/.demo"]` first. Use `--adopt` instead to
pull in many existing files at once.

## Explicit links

You probably don't need this; use a package. If you need an explicit link, the left side is where the link goes, and the right side is what it points to:

```toml
[links]
"~/.local/bin/demo" = "~/code/demo/bin/demo"
```

**Every machine:** put it in the repo's `[links]`. **Only this machine:** put it in the local config's `[links]`. The local link wins at the same target, even over a group link, but a collision with a package file is an error. A repo's `[optional.NAME.links]` is for links that come with that group.

Use `~/...` or absolute paths for local sources; only repo sources can be repo-relative. A missing source is reported and skipped, never falling back to the repo link. Local links aren't deployed by positional package or group names, and `unlink GROUP` doesn't remove them. If removing a local override leaves an unrecognized outside-repo symlink, check its destination and move it aside or use `--backup`. Migrate old local project-scoped and optional link tables to local `[links]`, or to the repo group if the links should follow that group.

## Guardrails

- `belay skill` installs or updates this skill (`--claude`, `--pi`, `--all`; `--overwrite` after upgrading belay). Run it only when the user asks.
- Show the `-n` plan before writing to a user's home or editing their config.
- A real file or foreign symlink at a target is a conflict: belay will not
  touch it. Ask the user to move it aside.
- Completion: `belay completion zsh|bash|fish` (zsh autoloads `_belay` from
  `fpath`).
