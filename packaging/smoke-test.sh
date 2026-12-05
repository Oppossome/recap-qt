#!/usr/bin/env bash
# Smoke test an installed Recap (architecture §04 › Packaging › Tests): the daemon starts
# (offscreen Qt, test backend, private bus, scratch HOME), `recap capture` reaches it over
# D-Bus, `recap quit` ends it, and the bundled ffmpeg and OCR data are there.
#
#   packaging/smoke-test.sh nix ./result      # the Nix package (nix build)
#   packaging/smoke-test.sh flatpak           # the installed Flatpak (org.recap.Recap)
#
# Needs dbus-daemon, dbus-run-session and dbus-send on PATH. Everything runs with a scratch
# HOME and a private session bus that starts no services, so nothing reaches the real home
# (not even Flatpak's ~/.var/app) or the real session.
set -euo pipefail

APP_ID=org.recap.Recap
kind=${1:?usage: smoke-test.sh nix RESULT | flatpak}

fail() {
    echo "smoke-test: $*" >&2
    exit 1
}

# Before HOME moves: a scratch HOME would hide the user's Flatpak installation.
if [ "$kind" = flatpak ]; then
    export FLATPAK_USER_DIR=${FLATPAK_USER_DIR:-$HOME/.local/share/flatpak}
fi

# Short on purpose: sockets under it (the Flatpak D-Bus proxy) must fit in 108 bytes.
work=$(mktemp -d /tmp/recap-smoke.XXXXXX)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/home" "$work/config" "$work/data" "$work/run"
chmod 700 "$work/run"
cat >"$work/bus.conf" <<'EOF'
<busconfig>
  <type>session</type>
  <listen>unix:tmpdir=/tmp</listen>
  <auth>EXTERNAL</auth>
  <policy context="default">
    <allow send_destination="*" eavesdrop="true"/>
    <allow eavesdrop="true"/>
    <allow own="*"/>
  </policy>
</busconfig>
EOF
export HOME=$work/home XDG_CONFIG_HOME=$work/config XDG_DATA_HOME=$work/data XDG_RUNTIME_DIR=$work/run
export RECAP_BACKEND=test RECAP_AUDIO=silent QT_QPA_PLATFORM=offscreen QT_QUICK_BACKEND=software
unset WAYLAND_DISPLAY DISPLAY SWAYSOCK HYPRLAND_INSTANCE_SIGNATURE DBUS_SESSION_BUS_ADDRESS

# Run a command on a private session bus.
on_bus() {
    dbus-run-session --config-file="$work/bus.conf" -- "$@"
}

case $kind in
nix)
    out=$(realpath "${2:?the nix build result}")
    recap=("$out/bin/recap")
    # The wrapper (a compiled one: grep -a) puts ffmpeg on PATH and sets TESSDATA_PREFIX.
    ffmpeg_dir=$(grep -ao '/nix/store/[a-z0-9]*-ffmpeg-[A-Za-z0-9.+_-]*/bin' "$out/bin/recap" | head -n1)
    tessdata=$(grep -ao '/nix/store/[A-Za-z0-9.+_-]*/share/tessdata' "$out/bin/recap" | head -n1)
    [ -n "$ffmpeg_dir" ] || fail "the wrapper does not put ffmpeg on PATH"
    [ -n "$tessdata" ] || fail "the wrapper does not set TESSDATA_PREFIX"
    ffmpeg=("$ffmpeg_dir/ffmpeg")
    langs=$(ls "$tessdata")
    for f in org.recap.Recap.desktop org.recap.Recap.Settings.desktop; do
        [ -f "$out/share/applications/$f" ] || fail "missing share/applications/$f"
    done
    grep -q "^Exec=$out/bin/recap daemon$" "$out/share/dbus-1/services/$APP_ID.service" ||
        fail "the D-Bus service does not run $out/bin/recap daemon"
    ;;
flatpak)
    recap=(flatpak run --command=recap "$APP_ID")
    ffmpeg=(on_bus flatpak run --command=ffmpeg "$APP_ID")
    langs=$(on_bus flatpak run --command=tesseract "$APP_ID" --list-langs 2>&1)
    ;;
*)
    fail "unknown kind $kind"
    ;;
esac

# Captured first: with pipefail, grep -q closing the pipe early would fail ffmpeg (SIGPIPE).
encoders=$("${ffmpeg[@]}" -hide_banner -encoders 2>/dev/null)
grep -qw libx264 <<<"$encoders" || fail "ffmpeg has no libx264"
grep -qw libvpx-vp9 <<<"$encoders" || fail "ffmpeg has no libvpx-vp9"
grep -qw eng <<<"$langs" || fail "no English OCR data (got: $langs)"
echo "smoke-test: ffmpeg has libx264 and libvpx-vp9; OCR has eng"

export SMOKE_RECAP="${recap[*]}"
# The inner script expands its own variables.
# shellcheck disable=SC2016
on_bus bash -euo pipefail -c '
    read -r -a recap <<<"$SMOKE_RECAP"
    owned() {
        dbus-send --session --print-reply --dest=org.freedesktop.DBus / \
            org.freedesktop.DBus.NameHasOwner string:org.recap.Recap 2>/dev/null | grep -q "boolean true"
    }
    "${recap[@]}" daemon &
    daemon=$!
    for _ in $(seq 1 150); do
        owned && break
        kill -0 "$daemon" 2>/dev/null || { echo "smoke-test: the daemon exited" >&2; exit 1; }
        sleep 0.2
    done
    owned || { echo "smoke-test: the daemon did not take org.recap.Recap" >&2; exit 1; }
    echo "smoke-test: daemon is up"
    "${recap[@]}" capture
    sleep 2
    kill -0 "$daemon" 2>/dev/null || { echo "smoke-test: the daemon died after capture" >&2; exit 1; }
    echo "smoke-test: capture went through"
    "${recap[@]}" quit
    for _ in $(seq 1 50); do
        kill -0 "$daemon" 2>/dev/null || break
        sleep 0.2
    done
    if kill -0 "$daemon" 2>/dev/null; then
        echo "smoke-test: the daemon did not quit" >&2
        exit 1
    fi
    wait "$daemon" || { echo "smoke-test: the daemon exited with an error" >&2; exit 1; }
    echo "smoke-test: quit"
'
echo "smoke-test: $kind OK"
