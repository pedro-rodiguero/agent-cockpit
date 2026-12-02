#!/bin/sh
# package-deb.sh <version> <arch> <bindir> <outdir>
# Builds agent-cockpit_<version>_<arch>.deb from the cockpit and cockpit-todo-server already built in
# <bindir> for linux/<arch> (amd64 or arm64): the binaries in /usr/bin, a menu entry with the icon that
# opens the dashboard in the default terminal, and the license. Needs dpkg-deb.
set -eu
version="$1" arch="$2" bindir="$3" outdir="$4"
root="$(cd "$(dirname "$0")/.." && pwd)"

# Debian versions start with a digit: v0.3.0 → 0.3.0, and a build past a tag (v0.3.0-4-gabc) → 0.3.0+4.gabc.
deb_version="$(printf %s "${version#v}" | sed -E 's/-([0-9]+)-g/+\1.g/')"
case "$deb_version" in [0-9]*) ;; *) deb_version="0.0.0+$deb_version" ;; esac

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
pkg="$work/agent-cockpit"
mkdir -p "$pkg/DEBIAN" "$pkg/usr/bin" "$pkg/usr/share/applications" \
  "$pkg/usr/share/icons/hicolor/256x256/apps" "$pkg/usr/share/icons/hicolor/scalable/apps" \
  "$pkg/usr/share/doc/agent-cockpit"
install -m 0755 "$bindir/cockpit" "$bindir/cockpit-todo-server" "$pkg/usr/bin/"
install -m 0644 "$root/packaging/linux/agent-cockpit.desktop" "$pkg/usr/share/applications/"
install -m 0644 "$root/packaging/linux/agent-cockpit.png" "$pkg/usr/share/icons/hicolor/256x256/apps/agent-cockpit.png"
install -m 0644 "$root/menubar/icon/AppIcon.svg" "$pkg/usr/share/icons/hicolor/scalable/apps/agent-cockpit.svg"
install -m 0644 "$root/LICENSE" "$pkg/usr/share/doc/agent-cockpit/copyright"

size="$(du -sk "$pkg/usr" | cut -f1)"
cat > "$pkg/DEBIAN/control" <<CONTROL
Package: agent-cockpit
Version: $deb_version
Architecture: $arch
Maintainer: Pedro Rodiguero <56134679+pedro-rodiguero@users.noreply.github.com>
Installed-Size: $size
Section: devel
Priority: optional
Homepage: https://github.com/pedro-rodiguero/agent-cockpit
Recommends: wl-clipboard | xclip | xsel
Description: dashboard for coding agent sessions
 Every Claude Code, Codex and other agent session on the machine at a glance,
 with panes to run and type into them, an inbox and a to-do list.
CONTROL

mkdir -p "$outdir"
out="$outdir/agent-cockpit_${deb_version}_${arch}.deb"
dpkg-deb --root-owner-group -Zxz --build "$pkg" "$out" >/dev/null
echo "$out"
