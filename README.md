# goshot

An open-source screenshot and screen-recording tool for **Linux** (Wayland and X11) and **Windows**, inspired by CleanShot X.

> Status: early development. Capture with in-place annotation, screen recording (MP4/GIF, pause/resume, trim), the Quick Access popup, the background daemon (tray, hotkeys, settings, autostart), OCR, pins and Beautify work.

## Planned features
- Area, window and full-screen capture with a frozen-screen selection overlay, magnifier and window snapping
- A Quick Access popup at the bottom-left of the active screen: copy, save, edit, and trim for recordings
- A non-destructive annotation editor: arrows, shapes, text, highlighter, numbered steps, blur/pixelate, crop
- Screen recording to MP4/GIF with pause/resume, plus a trim editor with preview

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
goshot ocr                            # select an area and copy its text (also printed)
goshot pin shot.png                   # float a PNG or JPEG above other windows
goshot settings                       # open the settings window
goshot quit                           # stop the daemon
goshot -v -config my.toml ...         # debug logging, alternative config file
```

### The daemon

Run `goshot` (or `goshot daemon`) once, or turn on **Start goshot when I log in** in Settings. Only one daemon runs per user. A second `goshot` reports that one is already running.

- **Tray menu:** Capture Area, Capture Screen, Capture Text, Record Area, Record Screen, Stop Recording, Close All Pins, Open Screenshots Folder, Settings…, Quit.
- **Recording:** a countdown, then a bar at the top of the screen with the timer (pauses excluded), Pause/Resume, Restart, Stop and Cancel. Pressing the record hotkey (default **Ctrl+Print**) again stops it. The popup offers Copy (as a file), Save and **Trim…**: a preview with play/scrub/frame-step, a filmstrip and in/out handles. Recording needs `ffmpeg`; on Wayland it also needs `gst-launch-1.0` with the PipeWire plugin and the desktop's ScreenCast portal.
- **Hotkeys:** **Print** captures an area and **Shift+Print** captures the full screen. You can change both in Settings.
  - X11 and Windows register them directly.
  - On Wayland they use the desktop's GlobalShortcuts portal, and the desktop may ask you to confirm. If the portal isn't available, goshot shows a notification. Instead, bind `goshot capture area` in your desktop's keyboard shortcut settings; it hands the capture to the running daemon.
- **Forwarding:** `goshot capture area`, `goshot ocr` and `goshot pin` use the daemon when one is running (`--local` forces an in-process capture). Pins opened through the daemon stay open after the command returns; **Close All Pins** closes them, and so does quitting.
- **Quick Access menu (☰):** Copy, Save, **Copy Text** (hidden without tesseract), **Pin** and **Edit…** for screenshots; Copy, Save and Trim… for recordings.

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
beautify = false  # apply the [beautify] style to every area capture first

[hotkeys]         # empty string disables a hotkey
capture_area = "Print"
capture_screen = "Shift+Print"
record_area = "Ctrl+Print"   # press again to stop
record_screen = ""
ocr = ""                     # select an area and copy its text

[recording]
format = "mp4"    # mp4 or gif
fps = 30
cursor = true
system_audio = false  # record what the computer plays (Linux only)
microphone = false    # record the default microphone
countdown = "3s"

[ocr]
languages = ["eng"]   # tesseract language codes; each must be installed

[beautify]        # the editor's Beautify section; Done stores the style you pick
enabled = true    # whether the editor starts with Beautify on (remembered)
background = "gradient:#5b8def,#a855f7,135"   # solid:#RRGGBB | gradient:from,to,angle | image:/path
padding = 64
corner_radius = 12
shadow = true
aspect = "auto"   # auto, 16:9, 4:3 or 1:1
```
### Capture backends

| Backend  | Platform              | Notes |
|----------|-----------------------|-------|
| `kwin`   | KDE Plasma            | Silent, native resolution. Chosen first on KDE Wayland. If KWin refuses authorization, goshot logs it and falls back to `portal`. |
| `portal` | Any Wayland desktop   | `org.freedesktop.portal.Screenshot`. The desktop may ask for permission. Your portal backend must implement Screenshot. |
| `x11`    | X11                   | Per-monitor capture via RandR. |
| `gdi`    | Windows               | Per-monitor, DPI-aware. |

Runtime tools: `wl-clipboard` (Wayland) or `xclip` (X11) for copying, `ffmpeg` and `gstreamer` with the PipeWire plugin (Wayland recording), a PulseAudio server or `pipewire-pulse` for recording audio on Linux, and `tesseract` with a language pack for each `[ocr] languages` entry (for example `tesseract-data-eng`/`tesseract-ocr-eng`, or the UB-Mannheim installer on Windows, which must be on `PATH`). `tesseract --list-langs` shows what is installed; a configured language that is missing is reported, never silently replaced.

## Development

On NixOS (or with Nix installed), `shell.nix` provides Go, Qt 6, layer-shell-qt and all the runtime tools:

```sh
nix-shell
go test ./...
go tool golangci-lint run
go build ./cmd/goshot
```

The GUI uses Qt 6 through cgo (the miqt bindings), so the first build compiles them (about 5 minutes); later builds are cached. On other Linux distributions install Qt 6 (qtbase, qtwayland) and layer-shell-qt. Windows builds cannot be cross-compiled: build on Windows under MSYS2 UCRT64 with `mingw-w64-ucrt-x86_64-qt6-base` and `mingw-w64-ucrt-x86_64-go` installed, using `go build -ldflags -H=windowsgui ./cmd/goshot`.

The window designs live in `doc/design-system/` (open the HTML pages in a browser); `internal/gui/kit` implements them.

See `AGENTS.md` for project conventions.

## License

MIT

## Platform notes
- **Wayland with layer-shell (KDE, Sway, Hyprland and other wlroots compositors):** the capture screen, the Quick Access popup and the recording bar and frame are layer-shell surfaces, so they open in the right place and stay above other windows without window rules. GNOME has no layer-shell; there the compositor places them.
- **KDE Wayland:** while goshot runs, it loads a small KWin script that places the Quick Access popup at the bottom-left of the active screen, keeps it above other windows and removes its border. It also places each pin over the area it was captured from, keeps pins above other windows and out of the taskbar and task switcher, and applies their opacity. The script is unloaded on exit. Window snapping isn't available yet, because KWin doesn't expose window geometry over D-Bus.
- **Other Wayland compositors:** the compositor decides where pins appear (and, without layer-shell, the popup too). Wayland has no keep-above or opacity request, so pin opacity is disabled (the menu says so), and pins stay above other windows only if a window rule floats windows whose title starts with `goshot pin `, for example on Hyprland `windowrulev2 = float, title:^goshot pin ` (add `pin` to show them on every workspace) and on Sway `for_window [title="^goshot pin "] floating enable, sticky enable`.
- **X11 / Windows:** goshot positions the popup and pins itself and snaps to windows. Pins stay on top with `_NET_WM_STATE_ABOVE` (X11) or `HWND_TOPMOST` (Windows); opacity uses `_NET_WM_WINDOW_OPACITY` (X11, needs a compositing window manager) or a layered window (Windows).

| Desktop | Pin keep-above | Pin opacity |
|---|---|---|
| KDE Wayland | yes (KWin script) | yes (KWin script) |
| Other Wayland | window rule | no |
| X11 | yes | yes, with a compositor |
| Windows | yes | yes |

## Annotating a capture

`goshot capture area` freezes the screen. A bar at the top picks what the selection is for:
- **Screenshot** (1): annotate the selection, as described below.
- **Text** (2): copy the selection's text (see OCR).
- **Record** (3): record the selection. **System audio** (A, Linux only) and **Mic** (M) add sound, and the choice is remembered.

Capture Text and Record Area open the same screen with their mode already picked.
1. **Select:** drag to select an area, click to select a window (X11/Windows), or press Enter for the whole screen. Esc or right-click cancels.
2. **Annotate in place:** the selection stays bright, and a toolbar appears below it. Draw directly on the frozen screen. The colour and size controls appear only when they apply: a drawing tool or a selected shape, but not blur, pixelate or the hand tool with nothing selected. Drag the selection's corner and edge handles to resize it at any time. With the hand tool (V), drag empty space inside the selection to move it. Annotations stay where you drew them in both cases.
3. **Commit:**

| Key | Action |
|---|---|
| Enter / ✓ | Save, copy to the clipboard, show the Quick Access popup |
| Ctrl+P | Pin only (no save or copy) and close |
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

## Copying text (OCR)

`goshot ocr`, the tray's **Capture Text**, or the `ocr` hotkey (none by default) freezes the screen; select an area and its text goes to the clipboard. A notification shows the character count and the first line. **Copy Text** in the Quick Access menu or a pin's menu reads the capture you already have. If nothing is recognised, you get "No text found" and the clipboard is left alone.

goshot uses `tesseract` and the languages in `[ocr] languages`. Small captures are enlarged 2× and light-on-dark (dark mode) text is inverted before recognition, which helps with screen text.

## Pins

**Pin** in the Quick Access menu, **Ctrl+P** while annotating, or `goshot pin FILE` floats the image above other windows at 1:1, over the spot it was captured from.

| Input | Action |
|---|---|
| Drag | Move the pin |
| Scroll / `+` `-` | Zoom 10–400% (the window resizes) |
| `0` | Reset zoom and opacity to 100% |
| Ctrl+scroll / `1`–`9` | Opacity 10–90% |
| Right-click | Menu: Copy, Save, Copy Text, Opacity, Reset Zoom, Close |
| Ctrl+C / Ctrl+S | Copy / save |
| Esc / double-click | Close (dragging the pin moves it) |

## Beautify

**Edit…** in the Quick Access menu opens the editor: the same annotation tools as in-place capture (annotations drawn during capture stay editable), and a **Beautify** section with its own switch. With Beautify on, pick a background preset or a custom colour, the gradient angle, padding, corner radius, shadow and aspect ratio (Auto, 16:9, 4:3, 1:1; the padding grows to fit); with it off, Done saves the annotated screenshot at its own size. **Done** replaces the capture: a saved file is overwritten in place, the clipboard is updated when auto-copy is on, and the popup comes back with the new image. The style you finish with is stored in `[beautify]`, and `after_capture.beautify = true` applies it to every area capture before it is saved, copied and shown.
