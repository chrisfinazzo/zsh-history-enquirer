#!/bin/sh
# Post-install hook for the zshireki npm package.
# Auto-configures ~/.zshrc on global installs using the bundled static widget
# script (zero startup forks, symlink-safe, best-effort).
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
  "${PKG_DIR}/bin/zshireki" setup --best-effort --plugin "${PKG_DIR}/plugin/zshireki.plugin.zsh" || true
fi

exit 0
