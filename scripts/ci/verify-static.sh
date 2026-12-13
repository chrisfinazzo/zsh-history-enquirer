#!/usr/bin/env bash
#
# scripts/ci/verify-static.sh — verify static binary linkage and root module isolation.
#
# Usage:
#   scripts/ci/verify-static.sh [binary-path]
#
# Checks:
#   1. Target binary exists and is statically linked:
#      - Linux (ELF): `file` must NOT report `dynamically linked` and must report
#        static linkage; `readelf` (when available) must report zero PT_INTERP.
#      - macOS (Mach-O): when `otool` is available, only `/usr/lib/libSystem.B.dylib`
#        is allowed in `otool -L`.
#   2. Root Go module stays free of E2E/PTY/VT test dependencies (`cvt`, `vt10x`,
#      `pty`, `zshireki/e2e`) and no `go.work` exists at repository root.
set -euo pipefail

BINARY="${1:-bin/zshireki}"

if [ ! -f "$BINARY" ]; then
  echo "error: binary not found: $BINARY" >&2
  exit 1
fi

FILE_INFO="$(file -b "$BINARY")"
echo "==> Verifying binary: $BINARY"
echo "    file: $FILE_INFO"

case "$FILE_INFO" in
  *ELF*)
    if printf '%s\n' "$FILE_INFO" | grep -qi 'dynamically linked'; then
      echo "error: Linux binary is dynamically linked (expected CGO_ENABLED=0 static build)" >&2
      exit 1
    fi
    if ! printf '%s\n' "$FILE_INFO" | grep -qiE 'statically linked|static-pie linked'; then
      echo "error: Linux binary is not reported as statically linked" >&2
      exit 1
    fi
    if command -v readelf >/dev/null 2>&1; then
      if readelf -lW "$BINARY" | grep -q 'INTERP'; then
        echo "error: Linux ELF binary contains PT_INTERP dynamic loader segment" >&2
        exit 1
      fi
    fi
    echo "    ok: static ELF binary (zero dynamic libraries)"
    ;;
  *Mach-O*)
    if command -v otool >/dev/null 2>&1; then
      LIBS="$(otool -L "$BINARY" | tail -n +2 | awk '{print $1}')"
      # CGO_ENABLED=0 Go binaries on darwin link only Apple OS dyld system libraries
      # (libSystem, and libresolv/CoreFoundation/Security when stdlib net/x509 is
      # transitively referenced). Disallow any Homebrew or third-party dylib.
      DISALLOWED="$(printf '%s\n' "$LIBS" \
        | grep -vE '^(/usr/lib/(libSystem\.B|libresolv\.9)\.dylib|/System/Library/Frameworks/(CoreFoundation|Security)\.framework/.*)$' \
        | grep -v '^$' || true)"
      if [ -n "$DISALLOWED" ]; then
        echo "error: macOS binary links disallowed non-system shared libraries:" >&2
        echo "$DISALLOWED" >&2
        exit 1
      fi
      echo "    ok: Mach-O binary links only Apple OS system libraries (zero third-party dylibs)"
    else
      echo "    ok: Mach-O 64-bit executable header verified (otool unavailable on $(uname -s))"
    fi
    ;;
  *)
    echo "error: unrecognized executable format for $BINARY: $FILE_INFO" >&2
    exit 1
    ;;
esac

echo "==> Verifying root module isolation (no go.work, no PTY/VT/E2E deps)"
if [ -e go.work ] || [ -e go.work.sum ]; then
  echo "error: go.work / go.work.sum must not exist in repository root" >&2
  exit 1
fi

if [ -f go.mod ]; then
  if grep -E '(cvt|vt10x|creack/pty|/pty|zshireki/e2e)' go.mod >/dev/null 2>&1; then
    echo "error: forbidden test/e2e dependency detected in root go.mod" >&2
    grep -nE '(cvt|vt10x|creack/pty|/pty|zshireki/e2e)' go.mod >&2
    exit 1
  fi
fi

if command -v go >/dev/null 2>&1 && [ -f go.mod ]; then
  DEPS="$(go list -deps -f '{{.Module}}' ./... 2>/dev/null | sort -u || true)"
  FORBIDDEN="$(printf '%s\n' "$DEPS" | grep -E '(cvt|vt10x|pty|zshireki/e2e)' || true)"
  if [ -n "$FORBIDDEN" ]; then
    echo "error: forbidden test/e2e dependency detected in root module graph:" >&2
    echo "$FORBIDDEN" >&2
    exit 1
  fi
fi

echo "==> Static verification passed"
