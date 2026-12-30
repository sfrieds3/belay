# Templates

Name a file `*.tmpl` to fill in values for each machine before it is linked. `git/dot-gitconfig.tmpl` becomes `~/.gitconfig`:

```
[user]
  email = {{ .Vars.personal.email }}
  editor = {{ if eq .OS "darwin" }}nvim{{ else }}vim{{ end }}
```

Templates use Go's [text/template](https://pkg.go.dev/text/template) syntax. A missing value is an error, never an empty string.

## Values

| Value | Meaning |
| --- | --- |
| `{{ .OS }}` | `darwin`, `linux`, ... |
| `{{ .Arch }}` | `arm64`, `amd64`, ... |
| `{{ .Hostname }}` | The machine's hostname |
| `{{ .User }}` | Login name |
| `{{ .Home }}` | The home directory being deployed to |
| `{{ .Vars.NAME.KEY }}` | `KEY` from `NAME.toml` |

## Your own variables

Put shared defaults in the repo and machine values beside the local config. The machine's values win:

| File | For |
| --- | --- |
| `<repo>/.belay/vars/personal.toml` | Defaults, committed |
| `~/.config/belay/vars/personal.toml` | This machine; keep secrets here |

```toml
email = "demo@example.com"
```

Tables merge key by key, and anything else is replaced. With several repos, a later repo's defaults win over an earlier one's.

`belay vars` lists what is set, with values hidden unless you pass `--show`.

## Edit the template, not the result

The link points to a rendered copy in `<package>/.belay/generated/`. belay keeps that folder out of Git by adding `generated/` to `<package>/.belay/.gitignore`, and refuses to render if Git already tracks files there. Untrack them with `git rm -r --cached`.

If a rendered file was edited, which `git config --global` does, belay reports a conflict instead of overwriting it. `belay diff` shows the difference under the conflict, from the file on disk to what the template renders. Then run `belay absorb ~/.gitconfig` to write the change into the template, move it there yourself, or delete the rendered file to discard it.

`belay absorb` writes a template only if it then renders exactly your file, and prints what it changed (`-n` previews). It leaves to you any change to a line that uses `{{ }}`, an insertion beside one, and a template or variable that changed since the last render. Absorbed lines are plain text shared by every machine, so check `git diff` for secrets before committing. If a real file has replaced the link and you have deployed since changing the template, absorbing would undo that change, so read the printed diff. belay detects edits with extended attributes. On a filesystem without them, the file is rendered again and the edit is lost.

## Preview

```sh
belay render ~/.gitconfig   # one file
belay render git            # every template in a package
belay render --diff git     # compare with what is on disk
belay diff                  # everything a run would change
```

## Notes

- Templates combine with [per-machine files](layout.md#a-different-file-per-machine): `dot-gitconfig##os.darwin.tmpl` is rendered on macOS only.
- Only files can be templates, not folders.
- belay treats every `.tmpl` file in a package as a template. If some are not meant for belay, ignore them with `skip = ["*.tmpl"]`; they are then not deployed at all.
