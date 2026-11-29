# goshot

An open-source screenshot and screen-recording tool for **Linux** (Wayland and X11) and **Windows**, inspired by CleanShot X.

> Status: early development. Capture with in-place annotation, screen recording (MP4/GIF, pause/resume, trim), the Quick Access popup, and the background daemon (tray, hotkeys, settings, autostart) work.

## Planned features
- Area, window and full-screen capture with a frozen-screen selection overlay, magnifier and window snapping
- A Quick Access popup at the bottom-left of the active screen: copy, save, edit, pin, OCR, and trim for recordings
- A non-destructive annotation editor: arrows, shapes, text, highlighter, numbered steps, blur/pixelate, crop
- Screen recording to MP4/GIF with pause/resume, plus a trim editor with preview
- OCR (tesseract), pin-to-screen, and a background "beautifier"

## Usage

```sh
goshot                                # start the background daemon: tray icon + hotkeys
goshot capture area                   # select, annotate in place, Enter = save + copy + popup
goshot capture area --no-save         # Enter copies without saving; the popup still offers Save
goshot capture screen                 # save all screens to the screenshot folder
goshot capture screen -o shot.jpg -c  # save to a file and copy to the clipboard
goshot capture screen -c --no-save    # clipboard only
goshot record area                    # select an area and record it (bar: pause/resume, restart, stop, cancel)
goshot record screen                  # record all screens
goshot record stop                    # stop the daemon's recording and save it
goshot settings                       # open the settings window
goshot quit                           # stop the daemon
goshot -v -config my.toml ...         # debug logging, alternative config file
```

### The daemon

Run `goshot` (or `goshot daemon`) once, or turn on **Start goshot when I log in** in Settings. Only one daemon runs per user. A second `goshot` reports that one is already running.

- **Tray menu:** Capture Area, Capture Screen, Record Area, Record Screen, Stop Recording, Open Screenshots Folder, Settings…, Quit.
- **Recording:** a countdown, then a bar at the top of the screen with the timer (pauses excluded), Pause/Resume, Restart, Stop and Cancel. Pressing the record hotkey (default **Ctrl+Print**) again stops it. The popup offers Copy (as a file), Save and **Trim…**: a preview with play/scrub/frame-step, a filmstrip and in/out handles. Recording needs `ffmpeg`; on Wayland it also needs `gst-launch-1.0` with the PipeWire plugin and the desktop's ScreenCast portal.
- **Hotkeys:** **Print** captures an area and **Shift+Print** captures the full screen. You can change both in Settings.
  - X11 and Windows register them directly.
  - On Wayland they use the desktop's GlobalShortcuts portal, and the desktop may ask you to confirm. If the portal isn't available, goshot shows a notification. Instead, bind `goshot capture area` in your desktop's keyboard shortcut settings; it hands the capture to the running daemon.
- **Forwarding:** `goshot capture area` uses the daemon when one is running (`--local` forces an in-process capture).

### Settings

Settings are stored in `~/.config/goshot/config.toml` (`%AppData%\goshot\config.toml` on Windows). Edit them in the Settings window or by hand. Changes apply to the next capture, and hotkeys apply as soon as you save. Unknown keys and invalid values are reported, not ignored.

```toml
save_dir = "~/Pictures/Screenshots"   # empty = default
format = "png"                        # png or jpeg
popup_timeout = "10s"
backend = "auto"

[after_capture]   # what Enter does
save = true
copy = true
show_popup = true

[hotkeys]         # empty string disables a hotkey
capture_area = "Print"
capture_screen = "Shift+Print"
record_area = "Ctrl+Print"   # press again to stop
record_screen = ""

[recording]
format = "mp4"    # mp4 or gif
fps = 30
cursor = true
countdown = "3s"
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
