# Existing files

belay never overwrites a file it did not create. If something is already where a link should go, it reports a conflict and leaves it alone. You have three ways forward:

| You want to | Use |
| --- | --- |
| Start managing one file or folder | `belay add PATH PACKAGE` |
| Keep this machine's version of files the repo already has | `belay --adopt` |
| Use the repo's version and keep the old file nearby | `belay --backup` |

All of them accept `-n` to preview.

## Add

```sh
belay add -n ~/.config/demo demo   # preview
belay add ~/.config/demo demo
```

This moves `~/.config/demo` to `demo/dot-config/demo` in the repo and links it back. The package is created if it does not exist. Nothing moves if anything conflicts.

- PATH must be a real file or folder in your home that starts with a dot, or a name the package [includes](layout.md#non-dot-entries).
- It must not already be in the package. Use `--adopt` for that.
- A folder must not hold belay's own links, `dot-` names, or relative links that point outside it.
- With several repos, belay uses the one that has the package. For a new package, choose with `-C`.
- If belay says a parent folder would become one link, add that folder to `shared` in the repo config and try again.

## Adopt

`belay --adopt` moves the conflicting files into the repo, where they replace the repo's copies, and then links them. Review the result with `git status` and commit it.

- belay only replaces a repo file that is identical or committed in Git with no changes. Otherwise it reports a conflict, so nothing is lost.
- Folders are merged. Files that are only in the repo are kept.
- Links are never adopted, and neither are files that come from a [template](templates.md).

## Back up

`belay --backup` renames whatever is in the way to `NAME.belay-bak`, then creates the link. Later backups get `.belay-bak.1` and so on; it never overwrites one. If linking fails, the original is put back.

It moves files, folders and links belay does not manage. It does not clear a parent folder that is itself in the way. You cannot combine it with `--adopt`.

## Unlink

```sh
belay unlink -n demo
belay unlink demo
```

This removes the links of the packages or groups you name. The files stay in the repo. Real files and links belay does not manage stay too. An empty folder is removed only if belay created it.

The next plain `belay` links the package again if it is still selected. To stop that, [mark it optional](selection.md#mark-packages-optional).
