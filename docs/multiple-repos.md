# Multiple repos

List the repos in the local config, `~/.config/belay/config.toml`:

```toml
repos = ["~/dotfiles", "~/code/work-dotfiles"]
```

A plain `belay` then deploys them together. If both have files for `~/.config/nvim`, that folder becomes real and holds links from each.

`-C` runs only the repos you name, instead of the list. Repeat it for more than one:

```sh
belay -C ~/dotfiles
```

## How they combine

- **Profiles:** each repo defines what a profile adds from that repo. One `profile = "work"` applies to all of them.
- **Same file in two repos:** this is an error, unless one side is [optional](selection.md#when-two-packages-want-the-same-file) and only one is selected.
- **Shared folders:** `shared` applies across all repos in the run.
- **Removing links:** a run never removes links that belong to a repo outside the run.
- **Layout:** `-C` takes the local config's other repos into account when deciding which folders are real, so running one repo gives the same layout as running them all. Nothing else from those repos is deployed or removed.

With `-C`, belay ignores a local `profile` those repos don't define, and does not remove links outside the selection on that run. It also ignores local `shared` and `include` entries that match nothing there. A profile you pass with `-p` must exist.

## Settings for one repo

To change how one repo behaves on this machine, scope the settings to its path:

```toml
[projects."~/dotfiles"]
shared = ["ssh"]
```

This accepts `shared`, `skip`, `include`, `hooks` and `optional`. Put links in the local config's top-level [`[links]`](links.md) instead.
