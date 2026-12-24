# How files are laid out

## Names

`dot-` becomes `.` at every depth: `demo/dot-config/demo/init.conf` becomes `~/.config/demo/init.conf`. A package is any visible top-level directory with at least one `dot-*` entry. Everything else at the top of a package, such as a `README.md` or tests, is ignored.

## Non-dot entries

To deploy something like `~/bin`, include it by package name, in the repo or the local config:

```toml
[include]
demo = ["bin", "Library"]   # demo/bin -> ~/bin, demo/Library -> ~/Library
```

Use exact names from the top of the package, not paths or patterns. Included entries then follow the same rules as `dot-*` entries. If you stop including a name, belay no longer manages its link: `belay status` lists it as foreign, and you remove it yourself.

## A different file per machine

Add a `##` suffix to pick one version of a file. The suffix is dropped from the deployed name:

| File in the repo | Used on |
| --- | --- |
| `dot-gitconfig##host.box` | The machine whose hostname is `box` |
| `dot-gitconfig##os.darwin` | macOS |
| `dot-gitconfig` | Everywhere else |

The most specific match wins, in that order. If nothing matches, nothing is linked. Names must match exactly, including case. To change only a few values inside a file, use a [template](templates.md).

## Whole folders or single files

belay links a whole folder when it can, so new files in it are live right away. It keeps a folder real and links the files inside it when the folder has to be shared:

- two or more packages put files in it;
- programs keep their own files there: `~/.config`, `~/.local`, `~/.local/bin`, `~/.local/share`, `~/.local/state`, `~/.ssh`, `~/.gnupg`, `~/Library` and `~/Library/Application Support` are always real;
- you mark it shared;
- something below it needs renaming, a `##` version, a template or an explicit link.

In a real folder, a new file in the repo is linked the next time you run `belay`.

If a folder belay would link whole already exists with other files in it, belay keeps it and links the files inside, as long as nothing is in their place.

### Keep a folder real

Mark a folder shared when an app writes its own files next to yours. Otherwise those files end up in your repo:

```toml
shared = ["ssh", "~/.config/demo"]   # a package name, or one folder in home
```

A package name keeps every folder in that package real. A `.belay-shared` file inside the source folder does the same for that one folder.

### If a folder used to be linked whole

belay turns the link into a real folder on the next run. Anything apps wrote through the old link is in your repo and stays there, linked back into place. Check `git status` for files you don't want to commit.

## Files that are never linked

`.DS_Store`, `__pycache__`, `*.pyc` and `.belay-shared` are always skipped. Add your own patterns with `skip`:

```toml
skip = ["*.swp"]
```
