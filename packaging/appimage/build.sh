#!/usr/bin/env bash
# Builds recap-qt-<version>-<arch>.AppImage from dist/stage (see
# packaging/linux/stage.sh) with linuxdeploy and its Qt plugin. Qt, its
# wayland/xcb platform plugins and layer-shell-qt are bundled; ffmpeg,
# GStreamer, tesseract and the clipboard tools come from the host.
#
# KWin authorises its restricted interfaces (ScreenShot2) only for an
# installed executable path, and an AppImage runs from /tmp/.mount_*, so the
# AppImage always captures through the desktop portal on KDE.
#
#   packaging/appimage/build.sh <version>
set -euo pipefail

version=${1:?usage: build.sh <version>}
arch=$(uname -m)
root=$(cd "$(dirname "$0")/../.." && pwd)
id=io.github.oppossome.recap_qt
tools=$root/dist/appimage-tools
appdir=$root/dist/AppDir

# Pinned linuxdeploy releases.
linuxdeploy_url=https://github.com/linuxdeploy/linuxdeploy/releases/download/1-alpha-20251107-1/linuxdeploy-$arch.AppImage
qt_plugin_url=https://github.com/linuxdeploy/linuxdeploy-plugin-qt/releases/download/1-alpha-20250213-1/linuxdeploy-plugin-qt-$arch.AppImage

mkdir -p "$tools"
for url in "$linuxdeploy_url" "$qt_plugin_url"; do
  file=$tools/$(basename "$url")
  [ -f "$file" ] || curl -fsSL -o "$file" "$url"
  chmod +x "$file"
done

rm -rf "$appdir"
cp -a "$root/dist/stage" "$appdir"
# Inside the AppImage, Exec names the binary relative to the AppDir.
sed -i "s|^Exec=/usr/bin/recap-qt|Exec=recap-qt|" "$appdir/usr/share/applications/$id.desktop"

export QMAKE=${QMAKE:-$(command -v qmake6 || command -v qmake)}
# Wayland brings its shell-integration plugins, including layer-shell-qt's.
export EXTRA_PLATFORM_PLUGINS="libqwayland-generic.so;libqwayland-egl.so;libqxcb.so"
export LDAI_OUTPUT="$root/dist/recap-qt-$version-$arch.AppImage"
export APPIMAGE_EXTRACT_AND_RUN=1 # CI runners have no FUSE
cd "$root/dist"
"$tools/linuxdeploy-$arch.AppImage" \
  --appdir "$appdir" \
  --desktop-file "$appdir/usr/share/applications/$id.desktop" \
  --icon-file "$appdir/usr/share/icons/hicolor/256x256/apps/$id.png" \
  --plugin qt \
  --output appimage
