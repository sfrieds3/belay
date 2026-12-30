# belay

<p align="center"><img src=".github/belay-avatar.svg" width="128" height="128" alt="Mint climbing carabiner clipped to an orange rope"></p>

<p align="center">
  <a href="https://github.com/sfrieds3/belay/actions/workflows/ci.yml"><img src="https://github.com/sfrieds3/belay/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
  <a href="https://github.com/sfrieds3/belay/releases/latest"><img src="https://img.shields.io/github/v/release/sfrieds3/belay" alt="Latest release"></a>
  <a href="https://go.dev"><img src="https://img.shields.io/github/go-mod/go-version/sfrieds3/belay?logo=go" alt="Go version"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/sfrieds3/belay" alt="License"></a>
</p>

belay links your dotfiles into your home directory. Your repo's folders decide what goes where, so there is no list of links to maintain. It replaces GNU Stow.

## Install

```sh
mise use -g github:sfrieds3/belay
# or
go install github.com/sfrieds3/belay/cmd/belay@latest
```

Binaries for macOS and Linux are on the [releases page](https://github.com/sfrieds3/belay/releases/latest).

`belay skill` installs the agent skill bundled in the binary, so no checkout is needed. It writes to `~/.agents/skills` by default; `--claude`, `--pi` or `--all` choose other places, and `--local` uses the current git repo instead of home. After upgrading, run it with `--overwrite` to replace the old copy.

```sh
belay skill --agents --claude
```

## Quick start

```sh
belay init ~/dotfiles            # remember this repo
belay add ~/.config/nvim nvim    # move your nvim config into it and link it back
belay -n                         # preview what belay would change
belay                            # make this machine match the repo
```

On another machine, clone the repo, then run `belay init ~/dotfiles`, `belay -n` and `belay`. If a file is already in the way, belay reports a conflict and leaves it alone. `belay --backup` moves it aside first.

## How it works

Each top-level folder is a **package**. Inside it, `dot-` stands for a leading `.`, and everything else keeps its path:

```
dotfiles/
  nvim/
    dot-config/nvim/init.lua     ->  ~/.config/nvim/init.lua
  zsh/
    dot-zshrc                    ->  ~/.zshrc
    README.md                        (not linked)
```

Only `dot-*` entries at the top of a package are linked. To link something like `~/bin`, [include it by name](docs/layout.md#non-dot-entries).

A plain `belay` makes the machine match the repo: it adds what is missing and removes its own links that no longer belong. It never touches real files or links it does not manage unless you pass `--adopt` or `--backup`.

## Choose what each machine gets

Every package is linked on every machine unless you mark it optional. A profile then says who gets it.

In the repo, `~/dotfiles/.belay/config.toml`:

```toml
[optional.desk]        # desk/ is not for every machine

[profiles.work]
with = ["desk"]        # work machines get it
```

On the machine, `~/.config/belay/config.toml`:

```toml
profile = "work"
```

| Command | What it links | Removes other links? |
| --- | --- | --- |
| `belay` | The defaults and your profile | Yes |
| `belay -w desk` | The same, and `desk` | No |
| `belay desk` | Only `desk` | No |

More in [Choosing what to deploy](docs/selection.md).

## Link something outside the repo

You probably don't need this; use a package. For a file that lives elsewhere, name it under `[links]`. The left side is where the link goes, and the right side is what it points to:

```toml
[links]
"~/.local/bin/demo" = "~/code/demo/bin/demo"
```

Put it in the repo's config for every machine, or in the local config for only this one. More in [Explicit links](docs/links.md).

## Everyday commands

| Command | What it does |
| --- | --- |
| `belay -n` | Preview, without changing anything |
| `belay status` | Show installed links and what would change |
| `belay diff` | Show the content changes |
| `belay absorb TARGET` | Write edits to a rendered file into its template |
| `belay add PATH PACKAGE` | Move a file into the repo and link it back |
| `belay unlink PACKAGE` | Remove a package's links |
| `belay doctor` | Check every package for problems |

`belay --help` lists everything, and `belay COMMAND --help` explains one command.

## Guides

- [Choosing what to deploy](docs/selection.md): optional packages, profiles and OS conditions
- [How files are laid out](docs/layout.md): naming, per-machine files, and when a folder is linked whole
- [Explicit links](docs/links.md): links to files outside a package
- [Existing files](docs/existing-files.md): add, adopt, back up and unlink
- [Templates](docs/templates.md): files with per-machine values
- [Hooks](docs/hooks.md): run a command after a package deploys
- [Multiple repos](docs/multiple-repos.md): for example, personal and work
- [Reference](docs/reference.md): config keys, output, exit codes, JSON, completion and exact rules

## Development

```sh
just build   # bin/belay
just test
just check   # gofmt, vet, race tests
just hooks   # enable the commit-msg hook
```

Commit messages follow [Conventional Commits](https://www.conventionalcommits.org/) (`type(scope): description`), because releases are versioned from them. `just hooks` enables the local check; CI validates every commit in a pull request.
