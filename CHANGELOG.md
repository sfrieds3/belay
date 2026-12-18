# Changelog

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
