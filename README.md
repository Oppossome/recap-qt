# recap-qt

An open-source screenshot and screen-recording tool for **Linux** (Wayland and X11) and **Windows**.

> Status: early development. Capture with in-place annotation, screen recording (MP4/GIF, pause/resume, trim), the Quick Access popup, the background daemon (tray, hotkeys, settings, autostart), OCR and Beautify work.

## Planned features

- Area, window and full-screen capture with a frozen-screen selection overlay, magnifier and window snapping
- A Quick Access popup at the bottom-left of the active screen: copy, save, edit, and trim for recordings
- A non-destructive annotation editor: arrows, shapes, text, highlighter, numbered steps, blur/pixelate, crop
- Screen recording to MP4/GIF with pause/resume, plus a trim editor with preview

## Install

Release builds are on the [Releases page](https://github.com/Oppossome/recap-qt/releases), with a `SHA256SUMS` file.

| Platform | How |
| --- | --- |
| **Nix / NixOS** | `nix run github:Oppossome/recap-qt`, or add the flake (`packages.<system>.default`, `overlays.default`) to your configuration. Without flakes: `nix-build` in a checkout. |
| **Debian / Ubuntu 24.04+** | `sudo apt install ./recap-qt_<version>_<arch>.deb` |
| **Fedora** | `sudo dnf install ./recap-qt-<version>-1.<arch>.rpm` |
| **Other Linux** | `recap-qt-<version>-<arch>.AppImage`, or the `.tar.gz` install tree |
| **Flatpak** | `flatpak install recap-qt_<tag>_x86_64.flatpak` (Flathub submission is pending) |
| **Windows** | The `_setup.exe` installer (per user, no admin), the `.zip`, or `winget install Oppossome.recap-qt` |

Run `recap-qt doctor` after installing. It checks the session, the capture backends, the recording, clipboard and OCR tools, and the desktop portals, and says how to fix what's missing. Paste its output into bug reports.

### Runtime dependencies

The packages declare these; with the AppImage, the tarball or the Windows zip, install them yourself.

| Tool | Needed for | Required |
| --- | --- | --- |
| Qt 6 (qtbase, qtwayland) and layer-shell-qt | everything (bundled in the AppImage, Flatpak and Windows builds) | yes |
| `wl-clipboard` (Wayland) or `xclip` (X11) | copying | yes |
| `ffmpeg` | recording | for recording |
| GStreamer with `pipewiresrc` (PipeWire plugin) and `x264enc` (plugins-ugly) | recording on Wayland | for recording |
| `tesseract` and its language data (e.g. `eng`) | copying text (OCR) | optional |

On Windows, `winget` installs `Gyan.FFmpeg` and `UB-Mannheim.TesseractOCR` as dependencies; with the zip or the installer, install them yourself and put them on `PATH`.

### Package limitations

- **KDE native capture:** KWin's silent ScreenShot2 interface is authorised for the executable named by an installed desktop file. The deb, rpm and Nix packages install one. The **AppImage** runs from a temporary mount and the **Flatpak** is sandboxed, so both capture through the desktop portal. In Flatpak an explicit `--backend kwin` is an error, and KDE doesn't place the Quick Access popup with its KWin script.
- **Flatpak shortcuts:** bind `flatpak run io.github.oppossome.recap_qt capture area` (or `ocr`, `record area`) in your desktop's shortcut settings.
- **Windows:** builds are not code-signed yet, so SmartScreen may warn the first time you run the installer. Choose **More info → Run anyway**.

## Usage

```sh
recap-qt                                # start the background daemon: tray icon + hotkeys
recap-qt capture area                   # select, annotate in place, Enter = save + copy + popup
recap-qt capture area --no-save         # Enter copies without saving; the popup still offers Save
recap-qt capture screen                 # save all screens to the screenshot folder
recap-qt capture screen -o shot.jpg -c  # save to a file and copy to the clipboard
recap-qt capture screen -c --no-save    # clipboard only
recap-qt record area                    # select an area and record it (bar: pause/resume, restart, stop, cancel)
recap-qt record screen                  # record all screens
recap-qt record stop                    # stop the daemon's recording and save it
recap-qt ocr                            # select an area and copy its text (also printed)
recap-qt settings                       # open the settings window
recap-qt quit                           # stop the daemon
recap-qt doctor                         # check backends and runtime tools
recap-qt -v -config my.toml ...         # debug logging, alternative config file
```

### The daemon

Run `recap-qt` (or `recap-qt daemon`) once, or turn on **Start recap-qt when I log in** in Settings. Only one daemon runs per user. A second `recap-qt` reports that one is already running.

- **Tray menu:** Capture Area, Capture Screen, Capture Text, Record Area, Record Screen, Stop Recording, Open Screenshots Folder, Settings…, Quit.
- **Recording:** a countdown, then a bar at the top of the screen with the timer (pauses excluded), Pause/Resume, Restart, Stop and Cancel. Pressing the record hotkey (default **Ctrl+Print**) again stops it. The popup offers Copy (as a file), Save and **Trim…**: a preview with play/scrub/frame-step, a filmstrip and in/out handles. Recording needs `ffmpeg`; on Wayland it also needs `gst-launch-1.0` with the PipeWire plugin and the desktop's ScreenCast portal.
- **Hotkeys:** **Print** captures an area and **Shift+Print** captures the full screen. You can change both in Settings.
  - X11 and Windows register them directly.
  - On Wayland they use the desktop's GlobalShortcuts portal, and the desktop may ask you to confirm. If the portal isn't available, recap-qt shows a notification. Instead, bind `recap-qt capture area` in your desktop's keyboard shortcut settings; it hands the capture to the running daemon.
- **Forwarding:** `recap-qt capture area` and `recap-qt ocr` use the daemon when one is running (`--local` forces an in-process capture).
- **Quick Access menu (☰):** Copy, Save, **Copy Text** (hidden without tesseract) and **Edit…** for screenshots; Copy, Save and Trim… for recordings.

### Settings

Settings are stored in `~/.config/recap-qt/config.toml` (`%AppData%\recap-qt\config.toml` on Windows). Edit them in the Settings window or by hand. Changes apply to the next capture, and hotkeys apply as soon as you save. Unknown keys and invalid values are reported, not ignored.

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

| Backend  | Platform            | Notes                                                                                                                             |
| -------- | ------------------- | --------------------------------------------------------------------------------------------------------------------------------- |
| `kwin`   | KDE Plasma          | Silent, native resolution. Chosen first on KDE Wayland. If KWin refuses authorization, recap-qt logs it and falls back to `portal`. |
| `portal` | Any Wayland desktop | `org.freedesktop.portal.Screenshot`. The desktop may ask for permission. Your portal backend must implement Screenshot.           |
| `x11`    | X11                 | Per-monitor capture via RandR.                                                                                                    |
| `gdi`    | Windows             | Per-monitor, DPI-aware.                                                                                                           |

Runtime tools: `wl-clipboard` (Wayland) or `xclip` (X11) for copying, `ffmpeg` and `gstreamer` with the PipeWire plugin (Wayland recording), a PulseAudio server or `pipewire-pulse` for recording audio on Linux, and `tesseract` with a language pack for each `[ocr] languages` entry (for example `tesseract-data-eng`/`tesseract-ocr-eng`, or the UB-Mannheim installer on Windows, which must be on `PATH`). `tesseract --list-langs` shows what is installed; a configured language that is missing is reported, never silently replaced.

## Development

On NixOS (or with Nix installed), `nix develop` (or `nix-shell` without flakes) provides Go, Qt 6, layer-shell-qt and all the runtime tools:

```sh
nix develop
go test ./...
go tool golangci-lint run
go build ./cmd/recap-qt
```

The GUI uses Qt 6 through cgo (the miqt bindings), so the first build compiles them (about 5 minutes); later builds are cached. On other Linux distributions install Qt 6 (qtbase, qtwayland) and layer-shell-qt. Windows builds cannot be cross-compiled: build on Windows under MSYS2 UCRT64 with `mingw-w64-ucrt-x86_64-qt6-base` and `mingw-w64-ucrt-x86_64-go` installed, using `go build -ldflags -H=windowsgui ./cmd/recap-qt`.

`nix build` builds the package (`packaging/nix/package.nix`). After a `go.mod` change, update its `vendorHash`, and regenerate the Flatpak's Go sources with `packaging/flatpak/update-go-sources.sh`. The packaged icons are generated from `internal/appinfo`: run `go run ./tools/iconsgen` after changing the icon. Pushing a `v*` tag runs `.github/workflows/release.yml`, which builds and publishes every package.

The window designs live in `doc/design-system/` (open the HTML pages in a browser); `internal/gui/kit` implements them.

See `AGENTS.md` for project conventions.

## License

MIT

## Platform notes

- **Wayland with layer-shell (KDE, Sway, Hyprland and other wlroots compositors):** the capture screen, the Quick Access popup and the recording bar and frame are layer-shell surfaces, so they open in the right place and stay above other windows without window rules. GNOME has no layer-shell; there the compositor places them.
- **KDE Wayland:** while recap-qt runs, it loads a small KWin script that places the Quick Access popup at the bottom-left of the active screen, keeps it above other windows and removes its border. The script is unloaded on exit. Window snapping isn't available yet, because KWin doesn't expose window geometry over D-Bus.
- **Other Wayland compositors:** without layer-shell, the compositor decides where the Quick Access popup appears.
- **X11 / Windows:** recap-qt positions the popup itself and snaps to windows.

## Annotating a capture

`recap-qt capture area` freezes the screen. A bar at the top picks what the selection is for:

- **Screenshot** (1): annotate the selection, as described below.
- **Text** (2): copy the selection's text (see OCR).
- **Record** (3): record the selection. **System audio** (A, Linux only) and **Mic** (M) add sound, and the choice is remembered.

Capture Text and Record Area open the same screen with their mode already picked.

1. **Select:** drag to select an area, click to select a window (X11/Windows), or press Enter for the whole screen. Esc or right-click cancels.
2. **Annotate in place:** the selection stays bright, and a toolbar appears below it. Draw directly on the frozen screen. The colour and size controls appear only when they apply: a drawing tool or a selected shape, but not blur, pixelate or the hand tool with nothing selected. Drag the selection's corner and edge handles to resize it at any time. With the hand tool (V), drag empty space inside the selection to move it. Annotations stay where you drew them in both cases.
3. **Commit:**

| Key       | Action                                                              |
| --------- | ------------------------------------------------------------------- |
| Enter / ✓ | Save, copy to the clipboard, show the Quick Access popup            |
| Esc / ✕   | Finish text or deselect; with nothing to finish, cancel the capture |

| Key   | Tool                                                          | Key                   | Action                     |
| ----- | ------------------------------------------------------------- | --------------------- | -------------------------- |
| V     | Select / move                                                 | Shift + drag          | Square, circle or 45° line |
| A     | Arrow                                                         | Delete                | Delete the selected shape  |
| L     | Line                                                          | Ctrl+Z / Ctrl+Shift+Z | Undo / redo                |
| R     | Rectangle                                                     |                       |                            |
| O     | Ellipse                                                       |                       |                            |
| P     | Pen                                                           |                       |                            |
| H     | Highlighter                                                   |                       |                            |
| T     | Text (Enter adds a line; Ctrl+Enter or Esc finishes the text) | Ctrl+Shift+, / .      | Smaller / larger font      |
| N     | Numbered step                                                 |                       |                            |
| B / X | Blur / pixelate                                               |                       |                            |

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

`recap-qt ocr`, the tray's **Capture Text**, or the `ocr` hotkey (none by default) freezes the screen; select an area and its text goes to the clipboard. A notification shows the character count and the first line. **Copy Text** in the Quick Access menu reads the capture you already have. If nothing is recognised, you get "No text found" and the clipboard is left alone.

recap-qt uses `tesseract` and the languages in `[ocr] languages`. Small captures are enlarged 2× and light-on-dark (dark mode) text is inverted before recognition, which helps with screen text.

## Beautify

**Edit…** in the Quick Access menu opens the editor: the same annotation tools as in-place capture (annotations drawn during capture stay editable), and a **Beautify** section with its own switch. With Beautify on, pick a background preset or a custom colour, the gradient angle, padding, corner radius, shadow and aspect ratio (Auto, 16:9, 4:3, 1:1; the padding grows to fit); with it off, Done saves the annotated screenshot at its own size. **Done** replaces the capture: a saved file is overwritten in place, the clipboard is updated when auto-copy is on, and the popup comes back with the new image. The style you finish with is stored in `[beautify]`, and `after_capture.beautify = true` applies it to every area capture before it is saved, copied and shown.
