#!/usr/bin/env bash
# Regenerates go-sources.json and modules.txt, the offline Go module sources
# the Flatpak build vendors (Flathub builds have no network). Run after any
# go.mod change. The tool is pinned to a commit after v0.1.0, whose old
# golang.org/x/mod cannot parse go.mod's `tool` block:
#   packaging/flatpak/update-go-sources.sh
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
out=$root/packaging/flatpak
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# flatpak-go-mod writes its output next to go.mod; use a copy of the module.
cp -r "$root/go.mod" "$root/go.sum" "$root/cmd" "$root/internal" "$root/tools" "$work/"
(cd "$work" && go run github.com/dennwc/flatpak-go-mod@1642390bc05077f5a2b4491a364f5f9b3e394e7f -json .)
cp "$work/go.mod.json" "$out/go-sources.json"
cp "$work/modules.txt" "$out/modules.txt"
