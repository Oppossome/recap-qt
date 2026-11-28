# goshot

An open-source screenshot and screen-recording tool for **Linux** (Wayland and X11) and **Windows**, inspired by CleanShot X.

> Status: early development. Full-screen capture, interactive area/window capture with in-place annotation, and the Quick Access popup work.

## Planned features
- Area, window and full-screen capture with a frozen-screen selection overlay, magnifier and window snapping
- A Quick Access popup at the bottom-left of the active screen: copy, save, edit, pin, OCR, and trim for recordings
- A non-destructive annotation editor: arrows, shapes, text, highlighter, numbered steps, blur/pixelate, crop
- Screen recording to MP4/GIF with pause/resume, plus a trim editor with preview
- OCR (tesseract), pin-to-screen, and a background "beautifier"

## Usage

```sh
goshot capture area                   # select, annotate in place, Enter = save + copy + popup
goshot capture area --no-save         # Enter copies without saving; the popup still offers Save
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

## Annotating a capture

`goshot capture area` freezes the screen.
1. **Select:** drag to select an area, click to select a window (X11/Windows), or press Enter for the whole screen. Esc or right-click cancels.
2. **Annotate in place:** the selection stays bright, and a toolbar appears below it. Draw directly on the frozen screen. Drag the selection's corner and edge handles to resize it at any time. With the hand tool (V), drag empty space inside the selection to move it. Annotations stay where you drew them in both cases.
3. **Commit:**

| Key | Action |
|---|---|
| Enter / ✓ | Save, copy to the clipboard, show the Quick Access popup |
| Ctrl+C | Copy only and close |
| Ctrl+S | Save only and close |
| Esc / ✕ | Finish text or deselect; with nothing to finish, cancel the capture |

| Key | Tool | Key | Action |
|---|---|---|---|
| V | Select / move | Shift + drag | Square, circle or 45° line |
| A | Arrow | Delete | Delete the selected shape |
| L | Line | Ctrl+Z / Ctrl+Shift+Z | Undo / redo |
| R | Rectangle | | |
| O | Ellipse | | |
| P | Pen | | |
| H | Highlighter | | |
| T | Text (Enter finishes the text) | Ctrl+Shift+, / . | Smaller / larger font |
| N | Numbered step | | |
| B / X | Blur / pixelate | | |

**Colours:** the two overlapping squares set the foreground and the background.
- The foreground colours outlines, lines, text and step numbers.
- The background fills rectangles, ellipses, text boxes and step badges.

Click a square to make the swatches set it, and click it again to open the colour picker. The picker has:
- a saturation/brightness square;
- hue and opacity sliders;
- a hex field;
- your recent colours.

The slashed swatch means **no fill**, and new shapes start with no fill.

**Font size:** while using the Text tool, or with text selected, use **− [size ▾] +** next to the stroke widths.

Selecting a shape and then changing a colour, width or font size restyles it. Each change is one undo step, and that includes a whole drag through the picker. Drag a shape's handles to resize it with any tool.
