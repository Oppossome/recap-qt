#!/usr/bin/env bash
# Lays out a Linux install tree in dist/stage for the tarball, nfpm and the
# AppImage: the binary, the desktop file (Exec=$EXEC), icons and metainfo.
#   packaging/linux/stage.sh <binary> [exec path, default /usr/bin/recap-qt]
set -euo pipefail

binary=${1:?usage: stage.sh <binary> [exec path]}
exec_path=${2:-/usr/bin/recap-qt}
id=io.github.oppossome.recap_qt
root=$(cd "$(dirname "$0")/../.." && pwd)
stage=$root/dist/stage

rm -rf "$stage"
install -Dm755 "$binary" "$stage/usr/bin/recap-qt"
install -d "$stage/usr/share/applications" "$stage/usr/share/metainfo" "$stage/usr/share/icons"
sed "s|@EXEC@|$exec_path|g" "$root/packaging/linux/$id.desktop" >"$stage/usr/share/applications/$id.desktop"
install -m644 "$root/packaging/linux/$id.metainfo.xml" "$stage/usr/share/metainfo/"
cp -r "$root/packaging/icons/hicolor" "$stage/usr/share/icons/"
