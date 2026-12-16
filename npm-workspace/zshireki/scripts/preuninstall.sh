#!/bin/sh
# Pre-uninstall hook for the zshireki npm package.
# Removes zshireki's managed ~/.zshrc block or Oh My Zsh plugin entry on global
# uninstalls (symlink-safe, best-effort, quiet).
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
  "${PKG_DIR}/bin/zshireki" setup --uninstall --best-effort --quiet || true
fi

exit 0
