#!/bin/sh
# Pre-uninstall hook for the zshireki npm package.
# Runs `zshireki uninstall-self` on global uninstalls: it removes the managed
# ~/.zshrc block (symlink-safe, best-effort, quiet) and, recognizing the npm
# layout, leaves the package files to npm.
set -eu

if [ "${ZSHIREKI_NO_POSTINSTALL:-}" = "1" ] || [ "${CI:-}" = "true" ] || [ "${CI:-}" = "1" ]; then
  exit 0
fi

if [ "${npm_config_global:-}" != "true" ] && [ "${ZSHIREKI_FORCE_POSTINSTALL:-}" != "1" ]; then
  exit 0
fi

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd -P)
PKG_DIR=$(CDPATH= cd -- "${SCRIPT_DIR}/.." && pwd -P)

if [ -x "${PKG_DIR}/bin/zshireki" ]; then
  "${PKG_DIR}/bin/zshireki" uninstall-self --best-effort --quiet || true
fi

exit 0
