# Release Pipeline, Packaging & Interactive Site Architecture

This document covers the automated release pipeline (GoReleaser v2, npm
multi-platform workspace, Homebrew tap PR automation) and the browser-based
`unkernel` interactive landing page and demo video recorder.

## End-to-End Release Flow

```text
git tag vX.Y.Z
      │
      ▼
GitHub Actions: test + lint + Debian/Alpine E2E
      │
      ▼
GoReleaser v2 (.goreleaser.yaml)
  ├──► Static binaries: darwin/{arm64,amd64}, linux/{amd64,arm64}
  ├──► Archives (.tar.gz) + SHA-256 checksums.txt
  ├──► install.sh attached as a release asset
  └──► GitHub Release published
            │
            ├──► npm publish (pnpm, npm-workspace/)
            │      1. Generate & publish @zshireki/<os>-<arch>
            │      2. Publish main 'zshireki' POSIX shim package
            │
            ├──► Homebrew tap PR (scripts/ci/bump-homebrew-tap.sh)
            │      Update Formula/zshireki.rb -> open PR on zthxxx/homebrew-tap
            │
            └──► Site rebuild & deploy (site/ -> zshireki.zthxxx.me, incl. /install)
```

## GoReleaser v2 (`.goreleaser.yaml`)

- Builds `cmd/zshireki` with `CGO_ENABLED=0`, `-trimpath`, and `-ldflags`
  injecting `internal/version.{version,commit,date}` (`-s -w`).
- Target matrix:
  - `darwin/arm64`
  - `darwin/amd64`
  - `linux/amd64`
  - `linux/arm64`
- Archives binaries cleanly per target and generates SHA-256 `checksums.txt`.
- Attaches the repository-root `install.sh` via `release.extra_files`.
- Publishes release artifacts and changelog notes to GitHub Releases.

## Install Script (`install.sh`)

The installer only downloads and places files; all `~/.zshrc` editing is
delegated to the installed binary (`zshireki setup`), so framework handling,
legacy migration, and manual guidance live in one tested Go implementation.
It installs into a directory that is already on `PATH` instead of adding one,
so `~/.zshrc` never carries a `PATH` line.

```text
curl -fsSL https://github.com/zthxxx/zshireki/raw/refs/heads/main/install.sh | zsh -s -- [--channel beta | --version X.Y.Z | --bin-dir DIR]
      │
      ├──► emulate sh (when run by zsh)
      ├──► uname -s / -m (+ sysctl.proc_translated on macOS) -> <os>_<arch>
      ├──► bin dir: --bin-dir | first of ~/.local/bin, ~/bin, /usr/local/bin
      │      (root: /usr/local/bin first) that is on normalized PATH and writable
      │      none -> print PATH + rejection reasons, exit 1, nothing written
      ├──► resolve version: --version | API releases?per_page=20 -> releases.atom (beta)
      │                     | API releases/latest -> /releases/latest redirect (stable)
      ├──► download <asset>.tar.gz + checksums.txt (curl, else wget; 3 attempts)
      ├──► verify SHA-256 (sha256sum | shasum -a 256 | openssl dgst)
      ├──► probe <bin-dir>/.zshireki.probe.$$ with --version, then atomic mv
      │      <bin-dir>/zshireki, <prefix>/share/zshireki/zshireki.zsh
      ├──► <bin-dir>/zshireki setup   (exit 3 or setup error code passed through)
      └──► 2.0.0 layout: remove ~/.zshireki after setup succeeds, if installer-only
```

- **PATH normalization**: each entry has a leading `~` expanded, repeated and
  trailing slashes collapsed, and the longest existing prefix resolved with
  `cd -P` / `pwd -P` (so `/var/...` matches `/private/var/...` on macOS and a
  not-yet-created `~/.local/bin` still matches); empty and relative entries
  are ignored and duplicates dropped. Candidates are matched in normalized
  form but installed under their original spelling, so output and `~/.zshrc`
  keep `$HOME/...` paths.
- **Widget location**: `<prefix>/share/zshireki/zshireki.zsh` mirrors the
  Homebrew `pkgshare` layout, which `zshireki setup` already resolves from
  `<bin-dir>/../share/zshireki/zshireki.zsh`; the candidate check also
  requires that directory to be creatable, so a usable `bin` with a read-only
  `share` is rejected before anything is written.
- **Distribution**: the documented entry point is the repository raw URL
  piped to `zsh`; GoReleaser attaches the same file to each release. The site
  still publishes `dist/install` and `dist/install.sh`
  (`publishInstallScript` in `site/vite.config.ts`, checked by
  `verifyDistAssets`) for links from the 2.0.0 documentation.
- **JSON without `jq`**: release JSON is split on `,{}` and scanned with `awk`
  for the first `tag_name` whose following `draft` is not `true`; escaped
  quotes inside release notes cannot match the unescaped key pattern.
- **Whole-script parsing**: all logic runs inside `main "$@"` at the end of the
  file, so a truncated `curl | zsh` download never executes a partial script.
- **Lint**: `task lint:sh` (part of `task lint` and `ci:lint:guard`) runs
  `shellcheck -s sh install.sh`.
- **Tests**: `e2e/s09_installer_test.go` runs the script with `zsh` against an
  in-process `httptest` release server that builds archives from the binary
  under test (Debian with `curl`, Alpine with BusyBox `wget`). It covers
  channel and version resolution, draft skipping, the redirect and Atom
  fallbacks, checksum mismatch, each bin-directory rule (`~/.local/bin`,
  `~/bin` only, no usable directory, `--bin-dir` off `PATH`), the 2.0.0
  layout migration, a login `zsh` finding the binary with no `PATH` line,
  idempotent upgrades, and exit-code `3` propagation. `ci:e2e:run` runs the
  suite as the image user, then runs `TestS09_InstallerRoot*` again as `root`
  to check that root installs into `/usr/local/bin`.

## npm Multi-Platform Workspace (`npm-workspace/`)

To provide zero-overhead `npm`/`pnpm` installation without invoking Node.js on
every `Ctrl+R`, `npm-workspace/` separates a thin main launcher package from
four OS/arch binary packages:

```text
npm-workspace/
├── pnpm-workspace.yaml
├── zshireki/
│   ├── package.json              # bin: { "zshireki": "bin/zshireki" }, files: [bin/, plugin/], optionalDependencies
│   ├── bin/zshireki              # Pure POSIX #!/bin/sh launcher shim (exec native binary)
│   └── plugin/zshireki.plugin.zsh # Static zero-fork Zsh widget synced from plugin/zshireki.plugin.zsh
└── platform-template/
    └── package.json.tmpl         # Template rendered per @zshireki/<os>-<arch> at release
```

### POSIX `#!/bin/sh` Launcher Shim (`bin/zshireki`)

- Runs directly under `/bin/sh` (never spawns `node`).
- Inspects `uname -s` and `uname -m` to map to `@zshireki/<os>-<arch>`
  (`darwin-arm64`, `darwin-x64`, `linux-arm64`, `linux-x64`).
- Resolves the installed binary relative to the shim path (supporting npm,
  pnpm symlink layouts, and global installs) and executes `exec "$bin" "$@"`
  so `zshireki` replaces the shell process with exact exit codes, TTY
  ownership, and `$LBUFFER` arguments intact.

### Release Generation & Publish Order

1. Hydrate `platform-template/` into the four `@zshireki/<os>-<arch>`
   packages with the matching static GoReleaser binaries and release version.
2. Publish all four `@zshireki/<os>-<arch>` packages via `pnpm publish`.
3. Bump matching `optionalDependencies` versions in `npm-workspace/zshireki`
   and publish `zshireki` via `pnpm publish`.

## Homebrew Tap Automation (`scripts/ci/bump-homebrew-tap.sh`)

- Consumes the release version and SHA-256 digests from GoReleaser's
  `checksums.txt`.
- Renders `Formula/zshireki.rb` in `zthxxx/homebrew-tap` using `on_macos` /
  `on_linux` and `on_arm` / `on_intel` blocks to install both the prebuilt
  static Go binary (`bin.install "zshireki"`) and the zero-fork Zsh widget
  (`pkgshare.install "plugin/zshireki.plugin.zsh" => "zshireki.zsh"`).
- Formula `caveats` recommends `source "#{opt_pkgshare}/zshireki.zsh"` in
  `~/.zshrc` (zero subprocess forks at startup) with optional
  `ZSHIREKI_KEYBIND` customization, and `test do` verifies both
  `zshireki --version` and `assert_predicate pkgshare/"zshireki.zsh", :exist?`.
- Creates a branch and opens a pull request against `zthxxx/homebrew-tap`
  rather than pushing directly to `main`, allowing tap audit/test checks to
  validate the formula before merge.

## Interactive Landing Page (`site/`)

The landing page lets visitors test real `zshireki` inside a real Zsh session
directly in the browser at `https://zshireki.zthxxx.me`.

### Runtime Stack

| Component | Configuration |
| --- | --- |
| Guest runtime | `unkernel@0.2.0-261124-c08e977` |
| Guest OS & arch | Alpine Linux `aarch64` |
| Guest shell & binary | Real `zsh` + static `linux/arm64` `zshireki` + curated sample `.zsh_history` |
| Boot strategy | Pre-built boot bundle for fast cold startup to an interactive Zsh prompt |
| Concurrency | 4-CPU SMP Web Worker execution |
| Custom domain | `CNAME` set to `zshireki.zthxxx.me` |

### Cross-Origin Isolation (`SharedArrayBuffer` / 4-CPU SMP)

4-CPU SMP execution requires `SharedArrayBuffer`, which browsers gate behind
Cross-Origin Isolation:

- `_headers`: sets `Cross-Origin-Opener-Policy: same-origin` and
  `Cross-Origin-Embedder-Policy: require-corp` on static hosts supporting
  header rules.
- `coi-sw.js`: Service Worker fallback injecting COOP/COEP headers on static
  hosts (such as GitHub Pages) that do not support custom HTTP response
  headers.

## Automated Demo Video Recorder (`docs/assets/demo.mp4`)

A reproducible recording script drives the live interactive terminal session
with Playwright and captures frames with `ffmpeg` to produce
`docs/assets/demo.mp4`:

- Uses deterministic scripted keystrokes showcasing `Ctrl+R` inline takeover,
  multi-word filtering, multiline command preview, arrow/`Ctrl+R` navigation,
  lossless `Esc` cancel, and `Enter` edit-before-execute insertion.
- Output `docs/assets/demo.mp4` is stored under Git LFS (configured in
  `.gitattributes`) for `README.md` embedding and human UX review before
  release.
