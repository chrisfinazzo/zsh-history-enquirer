# End-to-End PTY & Container Testing Architecture

This document defines the isolated end-to-end verification architecture for
`zshireki`, validating real Zsh ZLE integration, terminal escape hygiene,
and Linux glibc/musl compatibility.

## Module Isolation (`e2e/go.mod`, No `go.work`)

E2E tests live in an independent Go module under `e2e/go.mod`:

- **No `go.work` file** exists in the repository root.
- The root `go.mod` stays completely free of PTY and virtual-terminal
  dependencies (`github.com/creack/pty`, `charm.land/cvt`).
- `task lint:no-test-deps` runs in both local checks and CI to fail fast if
  `go.work` appears or E2E dependencies leak into root `go.mod`.

## PTY + Virtual Terminal Harness

The harness drives a real interactive shell (`zsh -il`) inside a PTY and
renders every terminal byte through a real VT emulator:

```text
┌───────────────┐   keys / ^R   ┌──────────────┐   PTY slave   ┌──────────────┐
│  e2e test     │──────────────►│  creack/pty  │──────────────►│   zsh -il    │
│  harness.test │               │   (ptmx)     │               │  + zshireki  │
│               │◄──────────────│              │◄──────────────│  (/dev/tty)  │
└───────┬───────┘  assert cells └──────┬───────┘  raw VT bytes └──────────────┘
        │                              │     ▲
        │ inspect screen/cursor        │     │ reverse pump:
        ▼                              ▼     │ io.Copy(ptmx, emu)
┌─────────────────────────────────────────┐  │ (DSR/DA replies)
│       charm.land/cvt v1.0.0 (emu)       │──┘
└─────────────────────────────────────────┘
```

### Core Components

- **PTY driver (`github.com/creack/pty`)**: allocates a real PTY with
  explicit `Winsize` (`Rows`, `Cols`), supports runtime `pty.Setsize` for
  resize tests, and runs `zsh -il`.
- **VT emulator (`charm.land/cvt v1.0.0`)**: parses the exact ANSI/VT byte
  stream emitted by Zsh and `zshireki` into a queryable cell grid (text,
  SGR attributes, cursor `(row, col)`, scrollback lines).
- **Mandatory Reverse I/O Pump (`io.Copy(ptmx, emu)`)**: a background
  goroutine copies emulator responses back into the PTY master. Whenever
  Bubble Tea / Lip Gloss queries cursor position (DSR `ESC[6n`) or device
  attributes, `cvt` responds immediately through the pump instead of stalling
  until timeout.
- **Per-Test Filesystem Isolation**: every test allocates a fresh
  `t.TempDir()` containing isolated `HOME`, `ZDOTDIR` (minimal `.zshrc` that
  `source`s the widget file, the only supported activation), and `HISTFILE`.
  An isolated `.zprofile` restores `HOME`, `PATH`, and `HISTFILE` after the
  system login profile. Host dotfiles and environment state are never mounted
  or read.
- **Zero-Fork Startup Guard (`s10`)**: setup-generated `.zshrc` files for
  direct, Oh My Zsh, Zinit, and Antigen layouts are wrapped in an xtrace whose
  `PS4` prints `$ZSH_SUBSHELL`, the source file (`%x`), and its line (`%I`).
  Zsh emits each traced command from the process that runs it, and every fork
  (external command, command substitution, pipeline element, subshell) runs in
  a child with `$ZSH_SUBSHELL >= 1`. The guard fails on any forked record from
  the widget file or from a zshireki line of `.zshrc` (the managed block or an
  `init zsh` loader); forks the user's own `.zshrc` already has are out of
  scope, and a case with such a fork asserts it is traced yet ignored. A
  control case asserts the guard flags `eval "$(zshireki init zsh)"`.

## Precompiled Static Harness in Container Matrix

Rather than installing the Go toolchain inside runtime test containers, the
build pipeline cross-compiles two static Linux binaries (`CGO_ENABLED=0`):

1. `zshireki` (`./cmd/zshireki`)
2. `harness.test` (`cd e2e && go test -c -o ../dist/e2e/harness.test ./...`)

Both static binaries execute inside clean Docker images with **zero host
filesystem mounts** (`COPY` into image or `docker cp` into ephemeral
container):

| Container Base | C Library | Verified Target |
| --- | --- | --- |
| Debian (`debian:bookworm-slim` + `zsh` + `curl`) | glibc | Standard Linux desktop/server environments; installer run by `zsh` with `curl` |
| Alpine (`alpine:3` + `zsh`) | musl | Minimal containers, Alpine, OpenWrt-class static compatibility; installer run by `zsh` with BusyBox `wget`; root pass installs into `/usr/local/bin` |

This verifies in one pass that:

- `zshireki` has zero dynamic libc dependencies on both glibc and musl.
- Sourcing the widget file and `_zshireki_widget` work identically across real
  Zsh builds on both distributions.

## Failure Diagnostics & Artifacts

When any E2E test fails, the harness automatically writes diagnostic artifacts
under a per-test artifact directory (uploaded on CI failure):

| Artifact | Contents |
| --- | --- |
| `screen.txt` | Rendered VT cell grid snapshot, cursor `(row, col)`, and terminal dimensions |
| `raw.bin` | Verbatim raw byte stream read from PTY master (for exact escape-sequence audit) |
| `events.jsonl` | Timestamped JSON lines of sent keys, resize events, wait predicates, and Zsh markers |

## Required E2E Verification Matrix

| Scenario | Verified Invariants |
| --- | --- |
| Inline takeover & scrollback | Rows `0..R-1` unchanged; raw stream contains zero `?1049h` and zero `?1000h`..`?1015h` |
| Confirm (`Enter` / `Tab`) | Exit `0`; ZLE `BUFFER` equals exact raw command; cursor at end; command NOT auto-executed |
| Cancel (`Esc` / `Ctrl+C` / `Ctrl+G`) | Exit `1`; `LBUFFER` equals typed query; `RBUFFER` preserved; row `R-1` intact (no Bubble Tea v2.3.0 upward-erase) |
| Zero-match confirm (`Enter` / `Tab`) | Exit `1`; typed query preserved in `LBUFFER` without losing `RBUFFER` |
| Flag-like & tricky `LBUFFER` | `--help`, `--version`, `-la`, `init`, multiline, and empty `$LBUFFER` treated purely as query |
| Keymap coverage & fallback | `^R` works in `emacs`, `viins`, and `vicmd`; missing binary falls back to `.history-incremental-search-backward` |
| Bracketed paste & `zle .redisplay` | `$zle_bracketed_paste[1]` restored after widget exit; prompt repainted cleanly in place and subsequent paste stays bracketed |
| Zsh history decoding | `EXTENDED_HISTORY`, `\\\n` multiline continuations, metafied CJK/UTF-8, bad-byte resilience, exact newest-first dedup |
| Viewport & multiline scroll | Downward scroll across tall multiline entries never sticks; oversized entry shows `… (+N lines)` while `Enter` emits full raw text; resize reflows cleanly |
| Input hygiene | `Home`/`End` jump list (not cursor); `Ctrl+D` no-op on empty; `F1`–`F12` & unbound `Alt+<key>` never cancel; paste strips `\r`/`\n`/`\t`/`\x03`/`\x1b` |
| `NO_COLOR` & mouse copy hygiene | `NO_COLOR=1` / `--no-color` emits 0 SGR bytes; no trailing right-padding spaces; zero idle bytes after render |
| Adaptive footer | `width < 64` hides right hint; `height <= 10` or `H_list <= 4` hides entire footer |
| Install script (`install.sh`) | Run by `zsh`; stable / beta / pinned resolution against a local release server; drafts skipped; redirect and Atom fallbacks; checksum mismatch leaves the install untouched; bin directory chosen from `PATH` (`~/.local/bin`, `~/bin` only, `/usr/local/bin` for root) with no `PATH` line in `~/.zshrc`; no usable directory prints `PATH` and installs nothing; `--bin-dir` off `PATH` warns; 2.0.0 `~/.zshireki` layout migrated; login `zsh` finds the binary and `Ctrl+R` works; re-run upgrades without duplicate blocks; setup exit `3` propagated |

## `act`-Compatible CI Execution

GitHub Actions workflows invoke `Taskfile.yml` targets directly (`task check`,
`task e2e:docker`) using standard Docker/OCI steps and avoid proprietary
GitHub-only runner assumptions, enabling identical local reproduction via
`act` before pushing.
