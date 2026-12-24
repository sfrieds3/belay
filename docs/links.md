# Explicit links

You probably don't need this; use a package. Use `[links]` to link a file that is not in a package, such as a tool in another checkout.

The left side is where the link goes, and the right side is what it points to:

```toml
[links]
"~/.local/bin/demo" = "~/code/demo/bin/demo"
```

## Where to put it

| For | Put it in |
| --- | --- |
| Every machine | `[links]` in the repo's `.belay/config.toml` |
| Only this machine | `[links]` in `~/.config/belay/config.toml` |
| Machines with an optional group | `[optional.NAME.links]` in the repo's config |

If the local config and the repo name the same path, the local link wins, even over a group's link. A link and a package file at the same path is an error, unless they belong to different optional groups or to a group and the defaults, and only one is selected. A local link can never replace a package file.

## Paths

Both sides take `~/...` or an absolute path. In the repo's config, the right side can also be relative to the repo.

## When links deploy

- Both top-level `[links]` tables deploy on a normal run, but not when you name packages, as in `belay nvim`.
- A group's links deploy whenever the group is selected.
- If the file on the right does not exist, belay prints `? TARGET (source missing: SOURCE)` and moves on. A missing local source does not fall back to the repo's link.

## Removing a link

If a link points outside your repos, belay only knows it from the config. Once you delete the entry, belay can no longer tell that the link was its own, so remove the link yourself. The same applies when you delete a local entry that replaced a repo link: if belay then reports a conflict, check where the link points, and move it aside or run `belay --backup`.

`belay unlink GROUP` removes the group's links. It leaves top-level local `[links]` alone.
