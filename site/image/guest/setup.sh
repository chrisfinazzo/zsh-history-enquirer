#!/bin/sh
# Provisions the offline zshireki Alpine aarch64 guest image inside unkernel.
# /provision (9p ro): packages.txt, rootfs/
# /zshireki-bin (9p ro): zshireki (static linux/arm64 binary), .zsh_history, plugins/
set -eu
set -o pipefail

P=/provision
OV=/data/distros/alpine
export HOME=/root TERM=xterm-256color LANG=C.UTF-8 LC_ALL=C.UTF-8
export XDG_CONFIG_HOME="$HOME/.config"
export XDG_DATA_HOME="$HOME/.local/share"
cd "$HOME"

step() { printf '\n==> %s\n' "$*"; }
fail() { printf '\n!!! %s\n' "$*" >&2; exit 1; }

step "verify overlay root"
root_type=$(awk '$2 == "/" { t = $3 } END { print t }' /proc/mounts)
[ "$root_type" = overlay ] || fail "/ is $root_type, expected overlay on kwdata"
mountpoint -q /data || fail "/data is not mounted"
grep -qx 'upper=data' /run/kw-base || fail "root upper layer is not on kwdata: $(tr '\n' ' ' < /run/kw-base)"
echo "/ is overlay over $OV/upper; lower image $(cat /usr/lib/kw-image)"

step "install apk packages"
apk_install() {
  apk update && \
    apk add --no-cache $(sed -e 's/#.*//' "$P/packages.txt")
}
enable_community_repo() {
  if ! grep -q '/community$' /etc/apk/repositories; then
    sed -n 's#/main$#/community#p' /etc/apk/repositories >> /etc/apk/repositories
  fi
}
cp /etc/apk/repositories /tmp/repositories.default
enable_community_repo
if [ -n "${APK_MIRROR:-}" ]; then
  sed -i -E "s#^https?://[^/]+/alpine#${APK_MIRROR%/}/alpine#" /etc/apk/repositories
  cat /etc/apk/repositories
fi
if ! apk_install; then
  [ -n "${APK_MIRROR:-}" ] || fail "apk failed on official repositories"
  echo "!!! apk failed on $APK_MIRROR; retrying on official repositories"
  cp /tmp/repositories.default /etc/apk/repositories
  enable_community_repo
  apk_install || fail "apk failed on official repositories too"
fi
mv /tmp/repositories.default /etc/apk/repositories

step "install zshireki static binary"
[ -f /zshireki-bin/zshireki ] || fail "/zshireki-bin/zshireki is missing"
mkdir -p /usr/local/bin "$XDG_CONFIG_HOME"
cp /zshireki-bin/zshireki /usr/local/bin/zshireki
chmod 0755 /usr/local/bin/zshireki
/usr/local/bin/zshireki --version
# Pre-render the static widget init script so Zsh boot does not need to page in
# the 7+ MiB Go binary just to bind ^R, keeping the unkernel boot bundle minimal.
/usr/local/bin/zshireki init zsh > "$XDG_CONFIG_HOME/zshireki-init.zsh"
chmod 644 "$XDG_CONFIG_HOME/zshireki-init.zsh"
# Pre-render stock `fzf --zsh` (unmodified) so switching to fzf via the UI radio group
# avoids a subprocess fork at click time while remaining outside the initial boot bundle.
fzf --zsh > "$XDG_CONFIG_HOME/fzf-init.zsh"
chmod 644 "$XDG_CONFIG_HOME/fzf-init.zsh"

step "install guest rootfs, zsh plugins, and set root login shell"
cp -R "$P/rootfs/." /
if [ -f /zshireki-bin/.zsh_history ]; then
  cp /zshireki-bin/.zsh_history "$HOME/.zsh_history"
fi
[ -d /zshireki-bin/plugins ] || fail "/zshireki-bin/plugins is missing"
rm -rf "$XDG_DATA_HOME/zsh-plugins"
mkdir -p "$XDG_DATA_HOME/zsh-plugins"
cp -R /zshireki-bin/plugins/. "$XDG_DATA_HOME/zsh-plugins/"

chown -R root:root "$HOME"
chmod 700 "$HOME"
chmod 644 "$HOME/.zshrc" "$HOME/.gitconfig" "$XDG_CONFIG_HOME/fsh/secondary_theme.zsh"
chmod 755 "$HOME/workspace/scripts/deploy.sh"
chmod 600 "$HOME/.zsh_history"
grep -qx /bin/zsh /etc/shells || echo /bin/zsh >> /etc/shells
sed -i -e 's#^\(root:[^:]*:0:0:[^:]*:[^:]*:\).*$#\1/bin/zsh#' /etc/passwd
grep '^root:' /etc/passwd

step "initialize real git repository in ~/workspace"
WS="$HOME/workspace"
rm -rf "$WS/.git"
git -C "$WS" -c init.defaultBranch=main init -q
git -C "$WS" add README.md compose.prod.yml
git -C "$WS" commit -qm "chore: bootstrap production compose manifest"
git -C "$WS" add scripts/deploy.sh
git -C "$WS" commit -qm "feat(ops): add service rollout readiness script"
git -C "$WS" add logs/prod.log logs/gateway.log
git -C "$WS" commit -qm "test(logs): add sample gateway and billing traces"
git -C "$WS" status -sb
git -C "$WS" log --oneline -n 5

step "precompile ~/.zshrc and zsh plugins"
zsh -c '
  set -e
  zcompile ~/.zshrc
  zcompile "$XDG_CONFIG_HOME/zshireki-init.zsh"
  zcompile "$XDG_CONFIG_HOME/fzf-init.zsh"
  for f in \
    "$XDG_DATA_HOME/zsh-plugins/jovial/jovial.zsh-theme" \
    "$XDG_DATA_HOME/zsh-plugins/jovial/jovial.plugin.zsh" \
    "$XDG_DATA_HOME/zsh-plugins/zsh-autosuggestions/zsh-autosuggestions.zsh" \
    "$XDG_DATA_HOME/zsh-plugins/fast-syntax-highlighting/fast-syntax-highlighting.plugin.zsh" \
    "$XDG_DATA_HOME/zsh-plugins/fast-syntax-highlighting/fast-highlight"
  do
    [ -f "$f" ] || { print -ru2 -- "missing plugin file: $f"; exit 1; }
    zcompile "$f"
  done
' || fail "zcompile failed"
[ -f "$HOME/.zshrc.zwc" ] || fail "missing $HOME/.zshrc.zwc"

step "ensure no heavyweight runtimes installed"
for cmd in node python3; do
  for found in $(which -a "$cmd" 2>/dev/null || true); do
    case $found in /usr/lib/kw/bin/*) ;; *) fail "$cmd is installed at $found" ;; esac
  done
done

step "offline tools, jovial, FSH, and zshireki smoke test"
ip link set eth0 down 2>/dev/null || true
git --version
jq --version
htop --version
fzf --version
curl --version | head -n 1
zshireki --version

smoke_err=/tmp/smoke.stderr
smoke_out=$(HISTFILE=/dev/null zsh +m -i -c '
  set -e
  (( ${+functions[@jovial-prompt]} )) || { print -ru2 -- "jovial theme not loaded"; exit 1; }
  print -r -- "JOVIAL=${JOVIAL_VERSION:-unknown}"
  .zshireki-load-deferred-plugins
  if [[ "$FAST_WORK_DIR" != "$HOME/.config/fsh" || ! -w "$FAST_WORK_DIR" || ! -r "$FAST_WORK_DIR/secondary_theme.zsh" ]] ||
      (( ! ${+functions[_zsh_highlight]} )); then
    print -ru2 -- "FSH secondary theme check failed (FAST_WORK_DIR=$FAST_WORK_DIR)"
    exit 1
  fi
  unset "FAST_HIGHLIGHT_STYLES[freedefault]"
  source "$FAST_WORK_DIR/secondary_theme.zsh"
  (( ${+FAST_HIGHLIGHT_STYLES[freedefault]} )) || { print -ru2 -- "FSH free_theme.zsh did not set freedefault"; exit 1; }
  (( ${+functions[_zsh_autosuggest_start]} )) || { print -ru2 -- "zsh-autosuggestions not loaded"; exit 1; }
  (( ${+functions[_zshireki_use_zshireki]} && ${+functions[_zshireki_use_fzf]} && ${+functions[_zshireki_use_builtin]} )) || {
    print -ru2 -- "Ctrl+R switcher widgets not registered"
    exit 1
  }
  [[ -r "$XDG_CONFIG_HOME/fzf-init.zsh" ]] || { print -ru2 -- "missing fzf-init.zsh"; exit 1; }
  print -r -- "FSH_OK=1"
  print -r -- "BIND=$(bindkey "^R")"
' </dev/null 2>"$smoke_err") || fail "offline zsh startup failed: $smoke_out | stderr: $(cat "$smoke_err")"
echo "$smoke_out"
if [ -s "$smoke_err" ]; then
  fail "offline zsh emitted unexpected stderr: $(cat "$smoke_err")"
fi
printf '%s\n' "$smoke_out" | grep -q 'FSH_OK=1' || fail "FSH verification did not pass"
printf '%s\n' "$smoke_out" | grep -q '_zshireki_widget' || fail "Ctrl+R is not bound to _zshireki_widget"
[ ! "$HOME/.zshrc" -nt "$HOME/.zshrc.zwc" ] || fail "~/.zshrc.zwc is older than ~/.zshrc"

step "verify preloaded history"
hist_entries=$(grep -c '^: [0-9]*:[0-9]*;' "$HOME/.zsh_history")
echo "preloaded history entries: $hist_entries"
[ "$hist_entries" -ge 50 ] || fail "expected >= 50 history entries, got $hist_entries"

step "write image stamp"
cat > /etc/zshireki-image <<EOF
inputs=${IMAGE_INPUT_HASH:-unknown}
unkernel=${UNKERNEL_VERSION:-unknown}
lower=$(cat /usr/lib/kw-image)
built=$(date -u +%Y-%m-%dT%H:%M:%SZ)
zshireki=$(/usr/local/bin/zshireki --version)
EOF
cat /etc/zshireki-image

step "clean caches while preserving history and FSH config"
rm -rf /var/cache/apk/* /var/cache/kw-apk "$HOME/.cache" "$HOME/.wget-hsts" \
  "$HOME/.ash_history" "$HOME/.lesshst" /tmp/* 2>/dev/null || true
[ -r "$XDG_CONFIG_HOME/fsh/secondary_theme.zsh" ] || fail "FSH secondary_theme.zsh missing after cleanup"

step "disk usage"
du -sh "$OV/upper" "$OV/upper/usr/local/bin" "$OV/upper/usr/bin" "$OV/upper/root/.local/share/zsh-plugins" 2>/dev/null || true
df -h /data

step "zero free blocks"
sync
if ! fstrim -v /data; then
  echo "fstrim failed; zero-filling free space"
  dd if=/dev/zero of=/data/.zero bs=1M 2>/dev/null || true
  rm -f /data/.zero
fi

step "verify overlay state"
[ "$(cat "$OV/lower")" = "$(cat /usr/lib/kw-image)" ] || \
  fail "$OV/lower mismatch"
[ ! -e "$OV/discard" ] || fail "unexpected $OV/discard"
sync
step "done"
