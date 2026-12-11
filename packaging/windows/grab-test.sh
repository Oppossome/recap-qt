#!/usr/bin/env bash
# Render every --grab scene offscreen with the test backend: the Windows counterpart of CI's
# "QML loads" step. Run it in Git Bash from the repository root, after `cargo build`.
#
#   packaging/windows/grab-test.sh [OUT_DIR]
#
# Settings, history and captures go to OUT_DIR, never to the real ones.
set -euo pipefail

out=${1:-$(mktemp -d)}
mkdir -p "$out"
out=$(cygpath -m "$(realpath "$out")")
recap=${RECAP:-target/debug/recap.exe}
video=$out/Videos/Recap

export XDG_CONFIG_HOME=$out/config XDG_DATA_HOME=$out/data XDG_RUNTIME_DIR=$out/run
export RECAP_AUDIO=silent QT_QPA_PLATFORM=offscreen QT_QUICK_BACKEND=software
# The offscreen platform does not look for Windows' fonts itself: text would be empty boxes.
export QT_QPA_FONTDIR=${QT_QPA_FONTDIR:-C:/Windows/Fonts}
mkdir -p "$out/config/Recap" "$video"
printf '[files]\nscreenshots_dir = "%s"\nrecordings_dir = "%s"\n' "$out/Pictures/Recap" "$video" \
    >"$out/config/Recap/settings.toml"

failed=0
# grab NAME [MODE [ARG]]: render a scene to NAME.png.
grab() {
    local png=$out/$1.png log=$out/$1.log
    rm -f "$png"
    if timeout 90 "$recap" --grab "$png" "${@:2}" >"$log" 2>&1 && [ -s "$png" ]; then
        echo "ok      $1"
    else
        echo "FAILED  $1"
        sed 's/^/        /' "$log"
        failed=1
    fi
}
# made FILE…: a scene must have written these.
made() {
    for f in "$@"; do
        [ -s "$f" ] || { echo "FAILED  $f was not written"; failed=1; }
    done
}

grab main
grab tool screenshot
grab annotate annotate
grab quick quick
grab history history
made "$out/data/Recap/history/history.json"
grab editor editor
grab ocr ocr
grab colour colour
grab record record
made "$video"/*.mp4
# Two Trimmers exporting at once (GIF and WebM), then To GIF from History.
ffmpeg -v error -y -f lavfi -i testsrc2=size=320x200:rate=30:duration=3 \
    -f lavfi -i sine=duration=3 -map 0:v -map 1:a -c:v libx264 -pix_fmt yuv420p -c:a aac \
    "$video/clip.mp4"
grab trim2 trim2 "$video/clip.mp4"
made "$video/clip (trimmed).gif" "$video/clip (trimmed).webm"
grab gif gif "$video/clip.mp4"
made "$video/clip.gif"
grab settings settings recording
grab search settings-search gif
grab pin pin

echo "pictures and logs: $out"
exit $failed
