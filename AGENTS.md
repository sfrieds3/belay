# belay

Go CLI that links dotfiles repos into place. `internal/manifest` parses config,
`internal/plan` builds the folded layout and actions, `internal/apply` executes
them, and `cmd/belay` is the CLI.

## Build and check

- `just build` builds `bin/belay`; `just install` puts it on `PATH`.
- `just check` runs gofmt, vet, and the race tests. Run it before claiming a
  change works.
- Commit messages are conventional commits (`type(scope): description`);
  `just hooks` enables the local commit-msg check.
- Flag or config changes usually need three places kept in step: the usage text
  and docs, the completion scripts in `cmd/belay`, and tests. A flag is registered once in
  `run` and listed under each command that takes it in `cmd/belay/commands.go`.

## Docs

`README.md` is the short path: install, quick start, the model, everyday
commands. Each `docs/` page covers one topic, and `docs/reference.md` holds
exact rules, config keys, output and exit codes. Put a new edge case in the
reference, not the README.

## Invariants

- The plan is stateless: derive everything from the repos and the filesystem,
  never from a state file.
- A repo is always named or recognized: `-C`, the local config, a
  `.belay/config.toml`, or a git root with packages. Never the current
  directory, and never the target home or a parent of it.
- A link into a repo in the run is ours only when its destination is deployable
  or dangling. Resolve repo and destination aliases without following the target
  symlink itself. External sources are owned only at exact configured targets.
  Never take over a real file/directory or a foreign symlink; report a conflict
  unless an explicit override applies. `--adopt` never moves data into template
  output or replaces differing repo content that is not clean and committed.
  `--backup` moves occupied link targets aside without overwriting any entry,
  including during rollback.
- Folding is computed across every package of every repo in the run, selected
  or not, so a subset run (`belay nvim`) produces the same layout as a full run
  of the same repo set. A `-C` run also folds with the local config's other
  repos (`Options.Folding`), which affects only which directories are real.
- The parents listed in `internal/plan/parents.go` (`~/.config`, `~/.ssh`,
  ...) are never linked whole for a package. The list is constant and applies
  only to directories already in the layout.
- A `##` alternate selects by machine (host > os > plain), never by package
  selection, so folding stays deterministic. A directory holding any alternate
  or `.tmpl` template is always real, even when nothing is selected.
- Templates render deterministically from the repo and the machine into
  `<package>/.belay/generated/`, which belay owns and rewrites. Only apply
  writes there; `-n`, `status`, and `render` must not. An edit to generated
  output is a conflict, detected from digests in extended attributes (see
  `internal/digest`), never a state file; read-only commands don't write them.
  Output git tracks is never rewritten.
- A target has one owner. Duplicate targets are errors that name both owners.
  An optional group may share a leaf target (file or config link) with a
  repo default owner or a different optional group, even across repos.
  Selecting both claimants is a duplicate-target error unless a top-level
  local `[links]` entry overrides the repo config links at that target. An
  override never masks a package file. Retain shadowed configured sources
  for ownership checks at that exact target.
- Plain deploys prune owned links outside the current selection, never links
  from repos outside the run. Runs with CLI names or `--with` only add or
  repair links; they never prune or displace another owner's. Inventory checks
  only direct entries in home, known layout directories, and marked directories;
  it never descends through symlinks.
- A removed setting (`internal/manifest/removed.go`) is an error naming its
  replacement. No command, `doctor` included, carries on with a config that
  ignores it.
- The local config belongs to the user. `belay init` is the only writer: it
  creates the file or adds top-level keys above its contents, and prints the
  edit when that would mean changing a line.

## Helping users configure

`skills/belay/SKILL.md` covers the config model and common recipes. Load it when
a user asks how to configure belay, wants a package/link/repo added, or is
confused about what would deploy. Always show `belay -n` output before changing
a user's dotfiles or local config.
