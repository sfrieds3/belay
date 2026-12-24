# Choosing what to deploy

Top-level packages deploy on every machine. To hold one back, mark it optional in the repo, then let a profile add it where you want it.

## Mark packages optional

In the repo's `.belay/config.toml`:

```toml
[optional.desk]        # desk/ is a package: only it is optional

[optional.personal]    # personal/ is a folder of packages: all of them are optional
```

belay looks at the directory to tell which you mean. If it holds packages one level down, it is a group of them; otherwise it is a package itself. No files need to move. To point a group at a directory with another name, set `dir`, which always means a folder of packages:

```toml
[optional.work]
dir = "job"            # relative to the repo
```

## Give a machine a profile

A profile is the default packages plus a list of optional ones. Define it in the repo:

```toml
[profiles.work]
with = ["desk"]
```

Pick it on the machine, at the top of `~/.config/belay/config.toml`:

```toml
profile = "work"
```

`belay init -p work ~/dotfiles` writes that line for you. `belay -p work` uses a profile for one run; the next plain `belay` goes back to the machine's own choice.

## Tie a group to an OS

When a group depends on the OS rather than on you, skip the profile:

```toml
[optional.mac]
when = { os = "darwin" }   # or "linux"
```

It then deploys by default on that OS. You can still name it on another one.

## What each command selects

Say `nvim` and `zsh` are default packages, the machine's profile adds `personal`, and `desk` is optional:

| Command | Links |
| --- | --- |
| `belay` | `nvim`, `zsh`, `personal` |
| `belay -w desk` | `nvim`, `zsh`, `personal`, `desk` |
| `belay -w all` | The defaults and every optional group |
| `belay desk` | Only `desk` |

**Only a plain run removes links.** `belay` and `belay -p NAME` remove belay's links that are outside the selection, including groups you added earlier with `-w`. Preview with `-n`, or keep them with `--no-prune`. Runs that name packages or use `--with` never remove links and never replace another package's.

`-w` takes optional groups, not default packages. An unknown name is an error.

## When two packages want the same file

An optional group may provide the same file as a default package or another group, for example a work version of `~/.gitconfig`. That is fine while only one of them is selected; selecting both is an error that names them. Two default packages, or two packages in one group, can never share a file.
