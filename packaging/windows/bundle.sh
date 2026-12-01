#!/usr/bin/env bash
# Builds a self-contained recap-qt folder for the zip and the installer.
# Runs in an MSYS2 UCRT64 shell (see .github/workflows/release.yml).
#   packaging/windows/bundle.sh <version>   ->  dist/windows/recap-qt/
set -euo pipefail

version=${1:?usage: bundle.sh <version>}
root=$(cd "$(dirname "$0")/../.." && pwd)
out=$root/dist/windows/recap-qt

rm -rf "$out"
mkdir -p "$out"

# Icon, version info and manifest (PerMonitorV2 DPI awareness). The .syso is
# generated here only and never committed.
numeric=${version%%[-+]*} # 1.2.3-rc1 -> 1.2.3
go tool go-winres make --in "$root/packaging/windows/winres.json" --arch amd64 \
  --out "$root/cmd/recap-qt/rsrc" --product-version "$numeric" --file-version "$numeric"
trap 'rm -f "$root/cmd/recap-qt"/rsrc_windows_*.syso' EXIT

CGO_ENABLED=1 go build -trimpath \
  -ldflags "-H=windowsgui -s -w -X main.version=$version" \
  -o "$out/recap-qt.exe" "$root/cmd/recap-qt"

# Qt libraries and plugins (platforms, styles, imageformats).
windeployqt6 --release --no-translations --no-opengl-sw --no-system-d3d-compiler "$out/recap-qt.exe"

# windeployqt copies only Qt itself; add every other UCRT64 DLL that the
# executable, Qt and its plugins load (ICU, harfbuzz, zstd, the GCC
# runtime, ...) until nothing new is found. Each pass scans only the DLLs
# the previous pass copied.
mapfile -d '' scan < <(find "$out" \( -name '*.exe' -o -name '*.dll' \) -print0)
while ((${#scan[@]})); do
  copied=()
  while read -r dll; do
    dest=$out/$(basename "$dll")
    [ -e "$dest" ] && continue
    cp "$dll" "$dest"
    copied+=("$dest")
  done < <(ldd "${scan[@]}" 2>/dev/null | awk '$3 ~ /^\/ucrt64\// { print $3 }' | sort -u)
  scan=("${copied[@]}")
done

cp "$root/README.md" "$out/"
cp "$root/LICENSE" "$out/LICENSE.txt"
