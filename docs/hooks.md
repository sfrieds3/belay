# Hooks

A hook runs a command after belay deploys a package, for example to rebuild a cache. Set it in the repo or the local config, by package name:

```toml
[hooks.bat]
post = ["bat cache --build"]                 # when belay changed something for bat

[hooks.tmux]
always = ["tmux source-file ~/.tmux.conf"]   # on every run that includes tmux
```

Hooks are shell commands that run as you, so only deploy repos you trust.

## When they run

- `post` runs when belay links, relinks, adopts, backs up or renders something for the package. Editing a file that is already linked does not count, because the link itself does not change. Use `always` for that.
- `always` runs every time the package is selected, even if nothing changed.
- `belay` and `belay add` run hooks. Previews (`-n`), `status`, `diff`, `render`, `doctor` and `unlink` never do.

Hooks run after all links are in place, in order of repo and package name, with `post` before `always`. If the repo and the local config both set hooks for a package, the repo's run first.

## The command

Each command runs with `sh -c` in the repo's root, with these variables set:

| Variable | Value |
| --- | --- |
| `BELAY_REPO` | The repo's path |
| `BELAY_PACKAGE` | The package name |
| `BELAY_HOME` | The home directory being deployed to |

If a command fails, belay reports it and exits 2. The links stay, and the other hooks still run. A failed `post` command is not retried, because the next run finds nothing to change, so fix it and run it yourself. With `--json`, hook output goes to stderr.
