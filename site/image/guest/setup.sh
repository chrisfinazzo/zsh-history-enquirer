#!/bin/sh
# Provisions the offline zshireki Alpine aarch64 guest image inside unkernel.
# /provision (9p ro): packages.txt, rootfs/
# /zshireki-bin (9p ro): zshireki (static linux/arm64 binary)
set -eu
set -o pipefail

P=/provision
OV=/data/distros/alpine
export HOME=/root TERM=xterm-256color LANG=C.UTF-8 LC_ALL=C.UTF-8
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
cp /etc/apk/repositories /tmp/repositories.default
if [ -n "${APK_MIRROR:-}" ]; then
  sed -i -E "s#^https?://[^/]+/alpine#${APK_MIRROR%/}/alpine#" /etc/apk/repositories
  cat /etc/apk/repositories
fi
if ! apk_install; then
  [ -n "${APK_MIRROR:-}" ] || fail "apk failed on official repositories"
  echo "!!! apk failed on $APK_MIRROR; retrying on official repositories"
  cp /tmp/repositories.default /etc/apk/repositories
  apk_install || fail "apk failed on official repositories too"
fi
mv /tmp/repositories.default /etc/apk/repositories

step "install zshireki static binary"
[ -f /zshireki-bin/zshireki ] || fail "/zshireki-bin/zshireki is missing"
mkdir -p /usr/local/bin
cp /zshireki-bin/zshireki /usr/local/bin/zshireki
chmod 0755 /usr/local/bin/zshireki
/usr/local/bin/zshireki --version

step "install guest rootfs and set root login shell"
cp -R "$P/rootfs/." /
if [ -f /zshireki-bin/.zsh_history ]; then
  cp /zshireki-bin/.zsh_history "$HOME/.zsh_history"
fi
chown -R root:root "$HOME"
chmod 700 "$HOME"
chmod 644 "$HOME/.zshrc"
chmod 600 "$HOME/.zsh_history"
grep -qx /bin/zsh /etc/shells || echo /bin/zsh >> /etc/shells
sed -i -e 's#^\(root:[^:]*:0:0:[^:]*:[^:]*:\).*$#\1/bin/zsh#' /etc/passwd
grep '^root:' /etc/passwd

step "precompile ~/.zshrc"
zsh -c 'zcompile ~/.zshrc' || fail "zcompile ~/.zshrc failed"
[ -f "$HOME/.zshrc.zwc" ] || fail "missing $HOME/.zshrc.zwc"

step "ensure no heavyweight runtimes installed"
for cmd in node python3; do
  for found in $(which -a "$cmd" 2>/dev/null || true); do
    case $found in /usr/lib/kw/bin/*) ;; *) fail "$cmd is installed at $found" ;; esac
  done
done

step "offline shell smoke test"
ip link set eth0 down 2>/dev/null || true
smoke_out=$(HISTFILE=/dev/null zsh -i -c '
  zshireki --version
  bindkey "^R"
' </dev/null 2>&1) || fail "offline zsh startup failed: $smoke_out"
echo "$smoke_out"
printf '%s\n' "$smoke_out" | grep -q '_zshireki_widget' || fail "Ctrl+R is not bound to _zshireki_widget"
[ ! "$HOME/.zshrc" -nt "$HOME/.zshrc.zwc" ] || fail "~/.zshrc.zwc is older than ~/.zshrc"

step "verify preloaded history"
hist_entries=$(grep -c '^: [0-9]*:[0-9]*;' "$HOME/.zsh_history")
echo "preloaded history entries: $hist_entries"
[ "$hist_entries" -ge 35 ] || fail "expected >= 35 history entries, got $hist_entries"

step "write image stamp"
cat > /etc/zshireki-image <<EOF
inputs=${IMAGE_INPUT_HASH:-unknown}
unkernel=${UNKERNEL_VERSION:-unknown}
lower=$(cat /usr/lib/kw-image)
built=$(date -u +%Y-%m-%dT%H:%M:%SZ)
zshireki=$(/usr/local/bin/zshireki --version)
EOF
cat /etc/zshireki-image

step "clean caches while preserving history"
rm -rf /var/cache/apk/* /var/cache/kw-apk "$HOME/.cache" "$HOME/.wget-hsts" \
  "$HOME/.ash_history" "$HOME/.lesshst" /tmp/* 2>/dev/null || true

step "disk usage"
du -sh "$OV/upper" "$OV/upper/usr/local/bin" "$OV/upper/usr/bin" 2>/dev/null || true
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
