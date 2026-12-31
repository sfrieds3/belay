# Changelog

## [0.20.0](https://github.com/sfrieds3/belay/compare/v0.19.0...v0.20.0) (2026-12-31)


### Features

* **diff:** redact values from secret variable files ([#117](https://github.com/sfrieds3/belay/issues/117)) ([a476199](https://github.com/sfrieds3/belay/commit/a476199e33f8816f4492323ef9ceb91d48a70b01))
* **diff:** show edits to rendered template files ([#115](https://github.com/sfrieds3/belay/issues/115)) ([e4246c2](https://github.com/sfrieds3/belay/commit/e4246c2c18be9793262f8414d54964fadb89d1c7))

## [0.19.0](https://github.com/sfrieds3/belay/compare/v0.18.0...v0.19.0) (2026-12-30)


### Features

* **cli:** explain what each conflict wanted and found ([#112](https://github.com/sfrieds3/belay/issues/112)) ([2644670](https://github.com/sfrieds3/belay/commit/26446703f1498cc87f45352ed8bab699c9a27460))

## [0.18.0](https://github.com/sfrieds3/belay/compare/v0.17.0...v0.18.0) (2026-12-29)


### Features

* **skill:** add belay skill to install the agent skill ([#110](https://github.com/sfrieds3/belay/issues/110)) ([fa03f33](https://github.com/sfrieds3/belay/commit/fa03f338267123c7eb4d9d5028ca01acd886dabd))

## [0.17.0](https://github.com/sfrieds3/belay/compare/v0.16.0...v0.17.0) (2026-12-24)


### ⚠ BREAKING CHANGES

* **config:** the when.hostname, profile packages, profile repos, local [profiles.NAME] and local repo settings are removed, and belay now stops on them and names the replacement. When moving repo to repos, note that repos takes precedence over a .belay/config.toml found by walking up, which repo did not.

### Features

* **config:** remove the deprecated selection settings ([#98](https://github.com/sfrieds3/belay/issues/98)) ([7a79498](https://github.com/sfrieds3/belay/commit/7a794988666ea5405161f12e63656fa1291c3983))
* **hooks:** run per-package commands after deploying ([#74](https://github.com/sfrieds3/belay/issues/74)) ([976efd5](https://github.com/sfrieds3/belay/commit/976efd5dab862b4ede8e0d81df63712b7ae9434f))


### Bug Fixes

* **plan:** keep a real directory when its files can be linked individually ([#105](https://github.com/sfrieds3/belay/issues/105)) ([ed0dec4](https://github.com/sfrieds3/belay/commit/ed0dec469854f1cbf70dbc46caefed82572aba88))

## [0.16.0](https://github.com/sfrieds3/belay/compare/v0.15.1...v0.16.0) (2026-12-24)


### Features

* **plan:** deploy opted-in non-dot top-level entries ([#73](https://github.com/sfrieds3/belay/issues/73)) ([ba31148](https://github.com/sfrieds3/belay/commit/ba31148d1e04ea910cbac5a0a07d1a01bf55e0c4))


### Bug Fixes

* **apply:** fall back to a copy when a move crosses filesystems ([#48](https://github.com/sfrieds3/belay/issues/48)) ([c1e8092](https://github.com/sfrieds3/belay/commit/c1e809273cdcbcee4ee3278c1cb0182d0753c7d1)), refs [#14](https://github.com/sfrieds3/belay/issues/14)
* **config:** stop suggesting deprecated links in the group links error ([#103](https://github.com/sfrieds3/belay/issues/103)) ([d8c2f20](https://github.com/sfrieds3/belay/commit/d8c2f204135a2a6e3b4891d3c9a61ede84edf592))

## [0.15.1](https://github.com/sfrieds3/belay/compare/v0.15.0...v0.15.1) (2026-12-24)


### Bug Fixes

* **cli:** make --help easy to scan ([#101](https://github.com/sfrieds3/belay/issues/101)) ([7bc2701](https://github.com/sfrieds3/belay/commit/7bc2701e393bcd61dde03d4a5e786311a89bd75c))

## [0.15.0](https://github.com/sfrieds3/belay/compare/v0.14.0...v0.15.0) (2026-12-24)


### ⚠ BREAKING CHANGES

* **config:** Human-readable link actions now show `TARGET -> SOURCE` when a link is created or repointed. Scripts that parse the old target-only display should use the unchanged `--json` output instead.

### Features

* **config:** clarify where links belong and where they point ([#99](https://github.com/sfrieds3/belay/issues/99)) ([490a270](https://github.com/sfrieds3/belay/commit/490a27073948182f2ea4157dc0a4420ec349f430))

## [0.14.0](https://github.com/sfrieds3/belay/compare/v0.13.0...v0.14.0) (2026-12-24)


### ⚠ BREAKING CHANGES

* **plan:** `belay NAME` no longer deploys the active profile's groups. Add them with `--with GROUP`, or run plain `belay`.
* **cli:** belay no longer treats the current directory as a repo, and a git root without `.belay/config.toml` or a package is ignored. Name the repo with `-C DIR` or set `repos` in the local config.
* **cli:** flags a command used to ignore now exit 2, such as `status --check`, `status --adopt` or `render --quiet`; see `belay COMMAND --help` for what each one takes. A command name that follows flags now runs that command, so use `belay -n -- status` to preview a package named `status`.
* **adopt:** Commit differing repo files before adopting. For template targets, move the home file aside and migrate the intended edits to the template instead.
* **render:** runs now conflict when git tracks generated output (untrack it with `git rm -r --cached`), when `.belay/.gitignore` is a symlink (replace it with a regular file), and when a generated file was edited (move the change into the template or delete the file).
* **plan:** `~/.config`, `~/.local`, `~/.ssh`, `~/.gnupg`, `~/Library` and similar parents are never linked whole for a package. An existing whole-directory link there becomes a real directory on the next run. Files apps wrote through the old link stay in the repo, so check `git status` there. To keep one as a single link, move it out of the package and name it in `[links]`.
* **plan:** a plain `belay` now removes links outside the machine's selection, including optional groups you added earlier with `--with`. Before upgrading, set `profile = "NAME"` in the local config on each machine that uses a profile. Preview with `belay -n`, or keep the links with `--no-prune`. Runs that name packages or use `--with` never remove links, and no longer replace another package's link at the same target; unlink that package first.
* **plan:** Move conflicting foreign symlinks aside before deploying repo-scoped config links.

### Features

* **cli:** add belay init for first-time setup ([#91](https://github.com/sfrieds3/belay/issues/91)) ([c58e6a3](https://github.com/sfrieds3/belay/commit/c58e6a390061027d0a29580bccf34cf56b7939b1))
* **cli:** back up conflicting link targets ([#94](https://github.com/sfrieds3/belay/issues/94)) ([e89bf81](https://github.com/sfrieds3/belay/commit/e89bf813108d14fd55e7ae6f83264df3b7254e05))
* **config:** give profiles one configuration path ([#92](https://github.com/sfrieds3/belay/issues/92)) ([fa4a072](https://github.com/sfrieds3/belay/commit/fa4a07293d78a801a102601f9bcda57818e4d465))
* **plan:** converge plain deploys on the active selection ([#95](https://github.com/sfrieds3/belay/issues/95)) ([d79e4e3](https://github.com/sfrieds3/belay/commit/d79e4e344b056bad42a5326a6dbb1e4b76b90f00))
* **plan:** never link well-known parent directories whole ([#87](https://github.com/sfrieds3/belay/issues/87)) ([596ce0f](https://github.com/sfrieds3/belay/commit/596ce0f3cfb328fb0511e4257a602814a52c02ec))


### Bug Fixes

* **adopt:** refuse unsafe adoption ([#90](https://github.com/sfrieds3/belay/issues/90)) ([eaeb082](https://github.com/sfrieds3/belay/commit/eaeb0821ffbb48c8b58cf4a0e2c6b0a8ff8c5a9b))
* **cli:** accept flags anywhere and reject ones a command ignores ([#88](https://github.com/sfrieds3/belay/issues/88)) ([26974f4](https://github.com/sfrieds3/belay/commit/26974f4e08d9aedd94eea739c23584d148d7e432))
* **cli:** refuse to run without a dotfiles repo ([#86](https://github.com/sfrieds3/belay/issues/86)) ([756382e](https://github.com/sfrieds3/belay/commit/756382e80035dab354f83aff5705ce04170df5c7))
* **plan:** deploy only the packages named on the command line ([#96](https://github.com/sfrieds3/belay/issues/96)) ([9d025c9](https://github.com/sfrieds3/belay/commit/9d025c9068abdc0ca5a29a4ceb2a9eb40914eec2))
* **plan:** narrow link ownership to deployable sources ([#93](https://github.com/sfrieds3/belay/issues/93)) ([a5595a9](https://github.com/sfrieds3/belay/commit/a5595a9d9d2c47d31bd4b4bb728537da25d80453))
* **render:** protect rendered templates from commits and overwrites ([#89](https://github.com/sfrieds3/belay/issues/89)) ([d957b54](https://github.com/sfrieds3/belay/commit/d957b54339c4cf9e65ad0f426bfa6aefd6e95359))

## [0.13.0](https://github.com/sfrieds3/belay/compare/v0.12.0...v0.13.0) (2026-12-18)


### Features

* **plan:** support optional top-level packages ([#70](https://github.com/sfrieds3/belay/issues/70)) ([4efd8e0](https://github.com/sfrieds3/belay/commit/4efd8e004d936050ef2fc55f23ad2d99c020337c))


### Bug Fixes

* **plan:** preserve folded links during subset runs ([#69](https://github.com/sfrieds3/belay/issues/69)) ([b7ae28b](https://github.com/sfrieds3/belay/commit/b7ae28b5833f914d65d8ca84ce10a740a4dd29b7))

## [0.12.0](https://github.com/sfrieds3/belay/compare/v0.11.0...v0.12.0) (2026-12-18)


### Features

* **plan:** allow optional groups to overlap default targets ([#67](https://github.com/sfrieds3/belay/issues/67)) ([7ce270e](https://github.com/sfrieds3/belay/commit/7ce270ede5ecf6e2ca5ed19cbcade9e7aad7414c))

## [0.11.0](https://github.com/sfrieds3/belay/compare/v0.10.0...v0.11.0) (2026-12-18)


### Features

* **plan:** allow unselected optional groups to overlap ([#59](https://github.com/sfrieds3/belay/issues/59)) ([09415e7](https://github.com/sfrieds3/belay/commit/09415e70f964096befabad88f40dee7c857b5e6a))
* **plan:** deploy local links once across repos ([#60](https://github.com/sfrieds3/belay/issues/60)) ([e362feb](https://github.com/sfrieds3/belay/commit/e362feb2c5730508845a93cd16a444df339631a2))

## [0.10.0](https://github.com/sfrieds3/belay/compare/v0.9.0...v0.10.0) (2026-12-17)


### Features

* **doctor:** add --no-foreign to hide foreign links ([#62](https://github.com/sfrieds3/belay/issues/62)) ([26751c7](https://github.com/sfrieds3/belay/commit/26751c7a6cf830c18e9ee6ddc42893c920346247))


### Bug Fixes

* **cli:** report the installed belay version ([#61](https://github.com/sfrieds3/belay/issues/61)) ([b69ee3e](https://github.com/sfrieds3/belay/commit/b69ee3e49454e06a9f6d366f34fd0408154af44f))

## [0.9.0](https://github.com/sfrieds3/belay/compare/v0.8.0...v0.9.0) (2026-12-16)


### Features

* **cli:** add belay diff to show plan changes as content diffs ([#55](https://github.com/sfrieds3/belay/issues/55)) ([ffd8f6f](https://github.com/sfrieds3/belay/commit/ffd8f6f2b30f42ef590c43bf23817c29a78267b0))


### Bug Fixes

* **plan:** preserve working links when templates fail to render ([#58](https://github.com/sfrieds3/belay/issues/58)) ([344f4e9](https://github.com/sfrieds3/belay/commit/344f4e9bc6ad3d20894aad374e7e29ac9ec3cb59))
* **plan:** report a template render error as a conflict on its package ([#57](https://github.com/sfrieds3/belay/issues/57)) ([696c0b7](https://github.com/sfrieds3/belay/commit/696c0b7684058faff18a2c48f41b2a2622dbb20b))

## [0.8.0](https://github.com/sfrieds3/belay/compare/v0.7.0...v0.8.0) (2026-12-15)


### Features

* **cli:** add read-only belay doctor ([#53](https://github.com/sfrieds3/belay/issues/53)) ([8e33e17](https://github.com/sfrieds3/belay/commit/8e33e17c584d50aaea109bfadc26f72a5b268285))

## [0.7.0](https://github.com/sfrieds3/belay/compare/v0.6.0...v0.7.0) (2026-12-15)


### Features

* **plan:** render .tmpl files into .belay/generated ([#47](https://github.com/sfrieds3/belay/issues/47)) ([af2f692](https://github.com/sfrieds3/belay/commit/af2f69298e0e0fc18ed0876351c889cd504cbf54))
* **plan:** select ## file alternates per machine ([#45](https://github.com/sfrieds3/belay/issues/45)) ([b7f4ea3](https://github.com/sfrieds3/belay/commit/b7f4ea3b0e5f6d935dcd32d6df5c43b8acb5a2ab))

## [0.6.0](https://github.com/sfrieds3/belay/compare/v0.5.1...v0.6.0) (2026-12-14)


### Features

* **cli:** add belay unlink for packages and groups ([#42](https://github.com/sfrieds3/belay/issues/42)) ([d2395bf](https://github.com/sfrieds3/belay/commit/d2395bf5674a485abfce99aa50888e7fbecbba95))


### Bug Fixes

* **apply:** replace symlinks atomically when relinking ([#41](https://github.com/sfrieds3/belay/issues/41)) ([9d477a7](https://github.com/sfrieds3/belay/commit/9d477a7b74a7728f0b404886f0a196d7f162b591))
* do not count a missing link source as applied ([#40](https://github.com/sfrieds3/belay/issues/40)) ([cb7a4eb](https://github.com/sfrieds3/belay/commit/cb7a4ebab61a8fcb4d1c2e551ee24e5075c7efe8))

## [0.5.1](https://github.com/sfrieds3/belay/compare/v0.5.0...v0.5.1) (2026-12-14)


### Bug Fixes

* reject reserved package and optional group names ([#38](https://github.com/sfrieds3/belay/issues/38)) ([31f8108](https://github.com/sfrieds3/belay/commit/31f8108b57023e8d0932d9e2d8be6e7e5817438e))

## [0.5.0](https://github.com/sfrieds3/belay/compare/v0.4.3...v0.5.0) (2026-12-14)


### Features

* **add:** add belay add PATH PACKAGE to adopt a single file ([#37](https://github.com/sfrieds3/belay/issues/37)) ([384b46e](https://github.com/sfrieds3/belay/commit/384b46e1dec0f3e5559e105be2cb93dd25b98146))
* auto-select optional groups by OS or hostname ([#35](https://github.com/sfrieds3/belay/issues/35)) ([4d8bec9](https://github.com/sfrieds3/belay/commit/4d8bec95ba6043e93cec946f3a2304c01b48a105))
* **cli:** add JSON deployment output ([#36](https://github.com/sfrieds3/belay/issues/36)) ([659d331](https://github.com/sfrieds3/belay/commit/659d33177c65e2b0f2ec2bd7bf2d8b87dee79de5))
* **cli:** add read-only deployment status ([#33](https://github.com/sfrieds3/belay/issues/33)) ([0fdcc39](https://github.com/sfrieds3/belay/commit/0fdcc3955ad645a4e2e3b17830e0bbb04771431a))


### Bug Fixes

* print a conflict summary line from --check ([#32](https://github.com/sfrieds3/belay/issues/32)) ([4d504c9](https://github.com/sfrieds3/belay/commit/4d504c957bcb2fc57184e73daa152816402e5d47))

## [0.4.3](https://github.com/sfrieds3/belay/compare/v0.4.2...v0.4.3) (2026-12-14)


### Bug Fixes

* allow re-folding over stale managed links ([#29](https://github.com/sfrieds3/belay/issues/29)) ([807f850](https://github.com/sfrieds3/belay/commit/807f850582ba9e42a1cc6e778ccb5326a43ac95a))

## [0.4.2](https://github.com/sfrieds3/belay/compare/v0.4.1...v0.4.2) (2026-12-14)


### Bug Fixes

* combine named packages with optional groups ([#28](https://github.com/sfrieds3/belay/issues/28)) ([7439226](https://github.com/sfrieds3/belay/commit/7439226b637a99d55d7174ea78e8dd6ee76bffe5))

## [0.4.1](https://github.com/sfrieds3/belay/compare/v0.4.0...v0.4.1) (2026-12-14)


### Bug Fixes

* **adopt:** drop belay's own links instead of merging them into the repo ([#26](https://github.com/sfrieds3/belay/issues/26)) ([0a93af4](https://github.com/sfrieds3/belay/commit/0a93af4bb61638774002fb698074ddbe2d787be7))

## [0.4.0](https://github.com/sfrieds3/belay/compare/v0.3.0...v0.4.0) (2026-12-13)


### Features

* plan multiple repos together with profiles and per-repo config ([#7](https://github.com/sfrieds3/belay/issues/7)) ([d88ad7e](https://github.com/sfrieds3/belay/commit/d88ad7e62d50c6bc3d03da2fc9048e33b0079b1c))

## [0.3.0](https://github.com/sfrieds3/belay/compare/v0.2.0...v0.3.0) (2026-12-13)


### Features

* add --adopt to move existing targets into the repo ([#5](https://github.com/sfrieds3/belay/issues/5)) ([e5aaf0f](https://github.com/sfrieds3/belay/commit/e5aaf0fe7209722f994f3ce44e49422e48ee5199))

## [0.2.0](https://github.com/sfrieds3/belay/compare/v0.1.0...v0.2.0) (2026-12-12)


### Features

* **cli:** add zsh, bash, and fish completion ([#2](https://github.com/sfrieds3/belay/issues/2)) ([9dfd9a0](https://github.com/sfrieds3/belay/commit/9dfd9a094e36f1c920d2eb0eeb1f297015effcb3))
* **cli:** color the output ([#3](https://github.com/sfrieds3/belay/issues/3)) ([46ecaf7](https://github.com/sfrieds3/belay/commit/46ecaf77319f0255d70b626c6229446d1c610e82))

## 0.1.0 (2026-12-12)


### ⚠ BREAKING CHANGES

* derive layout from package folders and shared dirs

### Features

* **apply:** execute plans without touching conflicts ([8054366](https://github.com/sfrieds3/belay/commit/8054366b25d311d78250ea009ea099d962e3a418))
* **cli:** add --with groups and local config ([65a9541](https://github.com/sfrieds3/belay/commit/65a9541d44b57bd8d6293d9267ee6a35e290fe13))
* **cli:** add belay command with check, profiles, and only ([11c52dd](https://github.com/sfrieds3/belay/commit/11c52ddafc6c68f15532878646595b7ccd6b787c))
* derive layout from package folders and shared dirs ([075df18](https://github.com/sfrieds3/belay/commit/075df18685806832208a090667ce72020066612a))
* **links:** deploy explicit config links ([7d940b3](https://github.com/sfrieds3/belay/commit/7d940b35338ee1ec3b0134598cf42a4880c3a377))
* **manifest:** parse and validate belay.toml ([d4cab6b](https://github.com/sfrieds3/belay/commit/d4cab6b34f4e18d78e75b5c35c20073f7b4e997e))
* **manifest:** replace personal dir with optional groups ([4e4d11c](https://github.com/sfrieds3/belay/commit/4e4d11c55b3c2bdcc0f81a5a570a05ad18e458b4))
* **plan:** compute link, files, migration, and prune actions ([b2b62e7](https://github.com/sfrieds3/belay/commit/b2b62e7d9379798079f9be27aed7d3c59b329f10))


### Bug Fixes

* **plan:** keep whole-directory links when they contain junk ([b57d925](https://github.com/sfrieds3/belay/commit/b57d9254900bd94d87b2ce97091af64a1966e440))
* **plan:** protect links owned by unselected groups when pruning ([70d200d](https://github.com/sfrieds3/belay/commit/70d200ddae121dce88f94fbee60c24c834d4e260))
