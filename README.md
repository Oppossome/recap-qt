# goshot

An open-source screenshot and screen-recording tool for **Linux** (Wayland and X11) and **Windows**, inspired by CleanShot X.

> Status: early development. Full-screen capture and interactive area/window capture with the Quick Access popup work.

## Planned features
- Area, window and full-screen capture with a frozen-screen selection overlay, magnifier and window snapping
- A Quick Access popup at the bottom-left of the active screen: copy, save, edit, pin, OCR, and trim for recordings
- A non-destructive annotation editor: arrows, shapes, text, highlighter, numbered steps, blur/pixelate, crop
- Screen recording to MP4/GIF with pause/resume, plus a trim editor with preview
- OCR (tesseract), pin-to-screen, and a background "beautifier"

## Usage

```sh
goshot capture area                   # select an area (drag) or window (click); Enter = full screen, Esc/right-click = cancel
goshot capture area -c --no-save      # copy only; the popup still offers Save
goshot capture screen                 # save to ~/Pictures/Screenshots/goshot_<time>.png
goshot capture screen -o shot.jpg -c  # save to a file and copy to the clipboard
goshot capture screen -c --no-save    # clipboard only
goshot capture screen --backend portal
goshot -v ...                         # debug logging
```

### Capture backends

| Backend  | Platform              | Notes |
|----------|-----------------------|-------|
| `kwin`   | KDE Plasma            | Silent, native resolution. Chosen first on KDE Wayland. If KWin refuses authorization, goshot logs it and falls back to `portal`. |
| `portal` | Any Wayland desktop   | `org.freedesktop.portal.Screenshot`. The desktop may ask for permission. Your portal backend must implement Screenshot. |
| `x11`    | X11                   | Per-monitor capture via RandR. |
| `gdi`    | Windows               | Per-monitor, DPI-aware. |

Runtime tools: `wl-clipboard` (Wayland) or `xclip` (X11) for copying. Later features also need `ffmpeg`, `gstreamer` with the PipeWire plugin (Wayland recording) and `tesseract`.

## Development

On NixOS (or with Nix installed), `shell.nix` provides Go, the Gio build dependencies and all the runtime tools:

```sh
nix-shell
go test ./...
go tool golangci-lint run
go build ./cmd/goshot
GOOS=windows go build ./cmd/goshot   # Windows builds need no cgo
```

See `AGENTS.md` for project conventions.

## License

MIT

## Platform notes
- **KDE Wayland:** while goshot runs, it loads a small KWin script that places the Quick Access popup at the bottom-left of the active screen, keeps it above other windows and removes its border. The script is unloaded on exit. Window snapping isn't available yet, because KWin doesn't expose window geometry over D-Bus.
- **Other Wayland compositors:** the compositor decides where the popup appears.
- **X11 / Windows:** goshot positions the popup itself and snaps to windows.
