# Recap — Feature Specification

This document lists every feature of Recap, screen by screen. It started from the HTML/JS mockups in this folder and is kept in step with the app: where the app and a mockup differ, this file describes the app.
Use the mockups as the visual and behavioural reference, and this file as the checklist.

All nine screens are built.

Recap is written for Linux first (Wayland, through xdg-desktop-portal and PipeWire). It also runs on X11 and on Windows. Where they behave differently this file says so; Windows is covered in full in [docs/03-windows](../03-windows/index.html).

| # | Mockup | Screen |
|---|--------|--------|
| 01 | [`01-capture-menu.html`](01-capture-menu.html) | Capture menu (frozen screens, OCR, colour picker) |
| 02 | [`02-capture-tool.html`](02-capture-tool.html) | Screenshot region select & annotate |
| 03 | [`03-image-editor.html`](03-image-editor.html) | Image editor with Beautify |
| 04 | [`04-recording.html`](04-recording.html) | Screen recording |
| 05 | [`05-quick-access.html`](05-quick-access.html) | Quick access overlay (recent captures) |
| 06 | [`06-video-trimmer.html`](06-video-trimmer.html) | Video trimmer & exporter |
| 07 | [`07-settings.html`](07-settings.html) | Settings window |
| 08 | [`08-history.html`](08-history.html) | History of past captures |
| 09 | [`09-scrolling-capture.html`](09-scrolling-capture.html) | Scrolling capture of long pages |
| — | — | [Background service, tray & command line](#background-service-tray--command-line) |

Shared code: `annotate.js` (annotation engine used by 02 and 03), `ui.js` (icons, toasts, helpers), `desktop.js` (fake desktop the overlays are drawn over), `shared.css`.

---

## User flows

**Screenshot:** Capture menu → Capture & annotate → Quick access → Image editor

**Long page:** Capture & annotate → Scrolling capture → Quick access → Image editor

**Recording:** Capture menu → Recording → Quick access → Video trimmer

**Past captures:** History (shortcut, or `H` in the Capture menu) → copy, save, drag out, or open in the Image editor / Video trimmer / To GIF

Screens pass data to each other: the capture tool hands the finished image to Quick access or the editor, the recorder hands the recording (duration, region, audio settings) to Quick access, and Quick access opens the trimmer with that recording. Every finished capture is also added to History (08).

---

## 01 · Capture menu

Shown when capture is triggered. All monitors are **frozen** (a still image of each) and dimmed, with a compact menu in the centre: four mode cards and one footer row. Kept minimal on purpose: no header and no shortcut list; secondary shortcuts are in tooltips.

### Cancelling
- No frozen-screen badge: the dimmed screens show that capture is active. The footer shows `Esc` cancel.
- `Esc` cancels and unfreezes the screens. No toast: nothing is left on screen to show one.

### Capture modes
Each card shows an icon, the mode name, a one-line description and its key.

| Key | Mode | Goes to |
|-----|------|---------|
| `1` | **Screenshot** — region, window or full screen | 02 Capture & annotate |
| `2` | **Record** — video of an area, with audio | 04 Recording |
| `3` | **Grab text** — OCR any text on screen | In place (see below) |
| `4` | **Pick colour** — magnifier, copies the colour | In place (see below) |

- Choose with `1`–`4`, `←`/`→` (or `Tab`), or by hovering. `Enter` or a click starts the mode.
- Each mode has its own colour (purple / red / blue / amber); the selected card is outlined in it.

### Options
- **Audio** toggles in the footer: two icon buttons, **System** (`S`) and **Microphone** (`M`). On = green icon, off = crossed-out icon; the tooltip says e.g. "Microphone: off  M". The group is tinted red while Record is selected. Shared with Settings (default: system on, mic off).
- **History** clock button (`H`) and **Settings** gear (`Ctrl+,`) at the right of the footer. Both leave the capture (screens unfreeze) before opening.

### Grab text (OCR)
- Hint bar: "Drag over any text", `Esc` back.
- Crosshair cursor; drag a region (the outside is dimmed; the size is shown as `W × H`).
- Selections smaller than 8×8 px are ignored.
- **Scan animation** sweeps down the region, then each recognised line is highlighted.
- Results panel, placed next to the region and kept on screen:
  - Header: "Extracted text", word count, line count, language badge (`EN`).
  - Editable textarea with the text.
  - **Copy**, **Copy as one line** (newlines become spaces), **New area**.
  - Empty state: "No text found — Try a larger area, or one with readable text."
- `Esc` returns to the menu, also when Grab text was opened straight from its shortcut (the same goes for Pick colour).

### Pick colour
- Hidden cursor; a small **crosshair** (open centre) marks the pixel being picked, also during fine aim. A **loupe**: 15×15 px area magnified to 154 px, with a pixel grid, the centre pixel outlined, and a swatch plus value label. The loupe flips to stay on screen.
- **`Shift` = fine aim:** the cursor moves at ¼ speed.
- **Click** copies the colour and adds it to a **recent picks** strip (up to 8, newest first). Clicking a swatch copies it again.
- **Format switch:** HEX / RGB / HSL (changes both copied values and labels).
- Hint bar: Pick colour · Click to copy · `Shift` fine aim · `Esc` done.
- **Done** / `Esc` returns to the menu.

---

## 02 · Capture & annotate (Screenshot)

Full-screen overlay on the frozen screen.

### Region selection
- Hint bar: Drag to select · Click a window to snap · `Space` full screen · `Esc` cancel. "Click a window to snap" only shows when snapping is available.
- **Crosshair guides** follow the cursor.
- **Window snapping** (Settings › Capture, on by default; needs a desktop that lists its windows: KWin, Hyprland, Sway, EWMH window managers on X11, and Windows; not stock GNOME on Wayland): hovering highlights the window under the cursor with a dashed outline and a label showing `Window title · W × H`. Clicking (without dragging) selects it.
- **Drag** to select a free region; a live `W × H` label is shown.
- A click with no window under it, or a drag under 6 px, selects the **full screen**. `Space` also selects the full screen.
- Everything outside the selection is dimmed.

### Edit phase
- Selection has **8 resize handles** (corners and edges) and can be **moved** by dragging inside it with the Select tool. It stays within screen bounds.
- Size label (`W × H`, in device pixels) stays above the region.
- Cursor changes by context: resize arrows, move, grab, text, crosshair.
- **Floating toolbar** sits under the selection; it moves above when there is no room, and popovers open in the matching direction.
- Annotations are clipped to the selection.

### Toolbar
- Annotation tools: Select, Pen, Line, Arrow, Rectangle, Ellipse, Highlighter, Text, Step counter, Pixelate (see [Annotation engine](#annotation-engine-shared)).
- Colour & stroke popover, Undo, Redo.
- Actions:

| Action | Shortcut | Behaviour |
|--------|----------|-----------|
| Open in editor | `Ctrl+E` | Flattens the image and opens it in 03 Image editor |
| Scrolling capture | `Ctrl+L` | Unfreezes the screens and opens 09 Scrolling capture with the same region |
| Pin to screen | `Ctrl+P` | Pins the image as a floating window at the same place, above other windows; drag to move, × to close ("Pinned — drag to move, × to close" shows on the first hover) |
| **Done** (primary) | `Enter` | Does what Settings › Capture › *Enter key does* says (Copy, Save or Copy & save; Copy by default), then goes to Quick access |
| Cancel | `Esc` | Back to region selection |

- Without a button: `Ctrl+C` copies PNG to clipboard ("Copied W × H") and `Ctrl+S` saves PNG to `~/Pictures/Recap/Screenshot <timestamp>.png`; both then go to Quick access.

- `Esc` order: cancel the text being typed, or deselect the selected annotation → back to region select → back to the Capture menu (also when Screenshot was opened straight from its shortcut).
- `Delete` / `Backspace` removes the selected annotation. Undo `Ctrl+Z`, redo `Ctrl+Shift+Z` / `Ctrl+Y`.
- Output: the region cropped from the frozen screen with annotations drawn on top, without selection handles.

---

## 03 · Image editor

A normal app window: top bar, tool rail on the left, canvas in the middle, Beautify panel on the right.

### Top bar
- Brand ("Recap Editor"), file name and size.
- **Settings** gear (`Ctrl+,`, opens Settings › Annotation), **Open…** (`Ctrl+O`; file picker, images only), **Done** (primary, `Enter`): the composed image is copied and/or saved as Settings › Capture › *Enter key does* says, goes to Quick access, and the window closes.
- Closing (`Ctrl+W` or the window's ×) with changes that are not copied or saved asks "Close without finishing?" — "<name> has changes that are not copied or saved." — **Discard**, **Cancel**, **Done**. `Esc` dismisses the question.

### Loading images
- Opens with the screenshot from the capture tool or Quick access.
- **Open** with a file dialog, **paste** an image (`Ctrl+V`), or **drag and drop** onto the canvas (shows a "Drop image to open" area).
- Loading a new image clears the annotations. Stroke and text sizes scale with image size (unit = max(1, longest side / 1000)).

### Canvas
- Dotted background; the image is fitted to the view (never above 100%) and the zoom % is shown in the bottom-left corner.
- Hint: "Paste or drop an image to edit it".

### Tools (vertical rail)
All annotation tools from 02 **plus Crop**: Select, Crop, Pen, Line, Arrow, Rectangle, Ellipse, Highlighter, Text, Step counter, Pixelate. Popovers open to the right.

### Crop
- Drag a crop rectangle → floating bar shows `W × H`, **Cancel**, **Apply** (`Enter`).
- Applying crops the base image, moves existing annotations to match, can be undone, switches back to Arrow and shows "Cropped to W × H".
- `Esc` cancels a pending crop and deselects.

### Beautify panel
Can be switched on and off; when off the controls are greyed out and the output is the plain image.

- **Background**
  - 12 gradient presets.
  - Custom two-colour gradient (start → end colour pickers); picking a preset fills in these colours.
  - **Angle** slider 0–360° (default 135°).
- **Frame**
  - **Padding** 0–160 (default 64).
  - **Corners** radius 0–40 (default 12).
  - **Shadow** 0–100 (default 55): blur, offset and opacity all scale with this value.
  - Padding, radius and shadow scale with image size.
- **Aspect ratio:** Auto / 16:9 / 4:3 / 1:1 / 9:16. The canvas is enlarged (never cropped) to match, with the image centred.

### Export
- **Format:** PNG / JPG (JPG quality 0.92).
- **Scale:** 1× / 2×.
- Output size shown live (`Output W × H px`).
- Saved images go to `~/Pictures/Recap/<name>-edited.<ext>`.
- Without a button: `Ctrl+C` (unless text is selected) copies the composed PNG and `Ctrl+S` saves; the window stays open.

---

## 04 · Recording

Full-screen overlay on the **live** screen (not frozen). On X11 without a compositing manager (bare i3 or Openbox) the area is chosen on the frozen screen instead, and while recording only the border and the control bar are drawn.

### Area selection
- Hint bar: Drag an area or click a window ("Drag an area" where snapping is unavailable) · `Space` full screen · **System** / **Mic** audio toggles (values come from the Capture menu) · `Esc` cancel.
- Crosshair guides, window snapping with title label, and dimmed outside, as in 02 but in red.
- Regions smaller than 40×30 fall back to the hovered window or the full screen.
- **Width and height are rounded to even numbers** (needed by the encoder).

### Countdown
- **3-second countdown** in the middle of the region: big number, circular progress ring, "Click or Space to start now".
- Animated dashed red border with corner brackets.
- Click or `Space` skips it; `Esc` goes back to area selection.

### While recording
- Solid red **border with corner brackets** around the region (drawn outside it so it isn't recorded).
- **Control bar** under the region (moves above or inside if there's no room):
  - Recording dot + **timer** (`MM:SS`).
  - Info: `W×H · 30 fps · <size> MB`, updated live.
  - **System audio** button with a 5-bar **level meter** (top bar turns amber at peak). Shows "off for this recording" if it was disabled.
  - **Mic** button with level meter; **click to mute/unmute** while recording (only if the mic was enabled).
  - **Pause / Resume** (`Space`).
  - **Stop** (`Ctrl+Enter`) — saves `Recording <timestamp>.mp4`, shows "Saved MM:SS recording", goes to Quick access.
  - **Restart** — sets the timer back to zero and resumes if paused.
  - **Discard** (`Esc`) — throws the recording away and goes back to area selection.
- **Paused state:** amber animated dashed border, "PAUSED" label above the region, timer stopped, toast "Paused — press Space to resume".
- Mic mute state resets for each new recording.

---

## 05 · Quick access

A floating stack of recent captures in the **bottom-left corner** (Settings › Quick access › Corner) of the screen the user is at, over the desktop. It hides while a capture overlay is up, so each capture shows it on the current screen.

- **Show after capture** is off by default on GNOME's Wayland session: it has no layer shell, so the stack would open in the middle of the screen. Captures are still copied or saved, without a card. Where layer shell is missing, the stack shows on the screen the last capture was taken on.

### Stack
- Cards slide in from the left and slide out when dismissed.
- No header or toolbar: the stack is only cards. Cards leave on their own (auto-dismiss) or with their × button.
- Empty state: "Quick access is empty."

### Card
- **Thumbnail** with a type badge:
  - Screenshot: `PNG`
  - Recording: `MP4 · m:ss`, with a play icon
  - GIF: `GIF · m:ss`
- **Info line:** file name (shortened), `W × H · size · time ago`. Card, info line and hover overlay are shared with History (08) (`.cap` in `shared.css`).
- **Auto-dismiss bar** counting down; the card is removed when it runs out.
- **Drag the card out** to drop the file into another app.
- **Recordings play on hover**; GIF cards always animate (at their own frame rate).

### Hover actions
- Centre: **Copy** (image or file to clipboard) and **Save** (`~/Pictures/Recap/` for images, `~/Videos/Recap/` for video).
- Icon toolbar, top-right (tooltips name each): type actions, then **Pin** (keep — stops auto-dismiss; toggles) and **Dismiss** (×).
- By type:
  - Screenshot: **Edit** → 03 Image editor.
  - Recording: **Trim** → 06 Trimmer, **To GIF**.
  - GIF: **Trim**.
- Bottom-right: "Drag to an app" hint.

### Convert to GIF popover
- **Frame rate:** 10 / 15 / 24 (default 15).
- **Width:** 480 / 640 / Full (default 640).
- **Loop forever** toggle (on by default).
- Live **estimate**: `≈ size · N frames`.
- **Cancel** / **Convert**.
- While converting, the card shows a progress overlay ("Converting to GIF…", progress bar, `Frame x / N · fps · width`, **Cancel**). Cancel stops the conversion, deletes the unfinished file and shows the toast "Conversion cancelled". When done a new GIF card is added and the toast "GIF ready · size" is shown.
- The popover opens to the right of the card. History (08) uses the same popover and progress overlay (shared styles in `shared.css`).

---

## 06 · Video trimmer

An app window: top bar, preview + transport + timeline on the left, settings panel on the right.

### Top bar
- Brand ("Recap Trim"), file name, `W × H · 30 fps · duration`.
- **Settings** gear (`Ctrl+,`), **Cancel** (closes the window; `Ctrl+W`), **Done** (primary, `Enter`, `Ctrl+S`, `Ctrl+E`): exports with the panel's settings to `~/Videos/Recap/`; when it finishes, the window closes and the file goes to Quick access.

### Preview
- Video preview at the correct aspect ratio; click to play/pause.
- Corner label shows the time **from the trim start**.

### Transport
| Control | Shortcut |
|---------|----------|
| Go to trim start | `Home` |
| Play / pause | `Space` |
| Go to trim end | `End` |
| Loop trimmed range (on by default) | `L` |
| Speed: 0.5× / 1× / 2× | — |
| Step one frame | `←` / `→` |
| Step one second | `Shift+←` / `Shift+→` |

- Clock: `current / total`.
- Playing from outside the range jumps to the trim start. Without loop, playback stops at the trim end.

### Timeline
- **Time ruler** whose tick spacing adapts to the width (1s / 2s / 5s labels).
- **Filmstrip** lane of frame thumbnails.
- **Audio waveform** lanes: **System** (blue) and **Mic** (green), with labels.
- **Trim range** with left/right handles; the parts outside are shaded; the range length is shown on it.
- Interactions:
  - Drag a **handle** to set start/end (playhead follows).
  - Drag **inside the range** to move the whole range.
  - Click or drag elsewhere to **seek**; drag the playhead.
  - **Double-click** the range to play it.
  - Minimum range length: 0.3 s.
- Redraws on window resize.

### Trim panel
- **Start** and **End** fields you can type into (`m:ss.s` or seconds); invalid values are ignored and values are clamped.
- **Start here** (`I`) / **End here** (`O`) set the point at the playhead.
- **Length** and the amount cut, e.g. `(−2.8s)`.

### Export as
- **Format:** MP4 / GIF / WebM.
- MP4/WebM: **Quality** Original / High / Small.
- GIF: **Frame rate** 10 / 15 / 24, **Width** 480 / 640 / Full. Both start from Settings › Quick access › GIF defaults.
- **Audio:** System audio and Microphone toggles; unchecked tracks are left out. Disabled for GIF ("GIFs have no audio").
- Live **estimated size** (based on length, format, quality and audio tracks).

### Export dialog
- Progress dialog: `Exporting <FMT>`, `start → end · length`, progress bar, `Frame x / N`, %, **Cancel**.
- When finished, the window closes and `<name> (trimmed).<ext>` appears in Quick access, where it can be copied, saved elsewhere or dragged out.
- If it fails: the error and **Close**.

---

## 07 · Settings

An app window: top bar, section list on the left, settings in the middle.

### Opening
- `recap settings [SECTION]`, the "Recap Settings" launcher entry, **Settings…** in the tray menu, `Ctrl+,` or the gear button in the Capture menu (footer), Image editor and Trimmer (top bar), or **Change** in the History footer.
- Each entry point opens the matching section: Capture menu → Capture, Editor → Annotation, Trimmer → Files, History → History.
- From the Capture menu, opening Settings cancels the capture and unfreezes the screens first (the overlay would cover the window).
- Changes reach screens that are already open (e.g. toggling Microphone in Settings updates the open Capture menu).
- Only **one** Settings window exists; opening it again focuses it.
- Deep link to a section (e.g. open straight at **Recording**).

### Window
- Top bar: brand ("Recap Settings"), "Changes save automatically" status (flashes **Saved** after each change), **search** box (`Ctrl+F`; `Esc` clears).
- Section list with icons; the section in view is highlighted while scrolling. Search hides rows that don't match and dims empty sections.
- Every section except About has **Reset section**.
- **No Save button:** each change is written immediately.

### Sections
| Section | Settings (default) |
|---|---|
| **General** | Launch at login (on) · Show in system tray (on; needs a panel with tray support, which stock GNOME lacks) · Toast notifications (on) |
| **Shortcuts** | Global shortcuts: Open capture menu (`Print`), Screenshot (`Shift+Print`), Record (`Super+Shift+R`), Scrolling capture (`Super+Shift+S`), Grab text (`Super+Shift+T`), Pick colour (`Super+Shift+C`), Open history (`Super+Shift+H`). **On Windows:** `Print`, `Shift+Print`, `Ctrl+Print`, `Ctrl+Shift+Print`, with Scrolling capture, Pick colour and Open history not set (Windows keeps the Win-key shortcuts, and Snipping Tool or PowerToys hold most others) |
| **Capture** | Window snapping (on) · Crosshair guides (on) · Enter key does Copy / Save / Copy & save (Copy) |
| **Annotation** | Starting tool (Arrow) · Starting colour, 9-colour palette (red) · Starting stroke Thin/Medium/Thick (Medium) · Remember last used (off) |
| **Recording** | System audio (on) · Microphone (off) · Microphone device (System default) · Frame rate 30/60 (30) · Countdown before recording (on) |
| **Quick access** | Show after capture (on; off on GNOME Wayland, which has no layer shell and would open the card mid-screen) · Auto-dismiss Never/5s/10s/30s (10s) · Corner bottom left/right (left) · Play recordings on hover (on) · GIF defaults: fps 10/15/24 (15), width 480/640/Full (640), loop (on) |
| **Files** | Screenshots folder (`~/Pictures/Recap`) · Recordings & GIFs folder (`~/Videos/Recap`) · Screenshot and recording file-name patterns · Editor format PNG/JPG (PNG) · JPG quality 50–100 (92) |
| **Text & colour** | Grab text languages, multi-select from installed Tesseract data (English) · Colour format HEX/RGB/HSL (HEX) |
| **History** | Remember the last 10/25/50/100/250 (50) · Keep captures that were only copied (on) · Open history |
| **About** | Version · Settings file path with **Open** · **Reset all…** (asks first) |

### Shortcut recorder
- Click a shortcut, press the new keys. The field shows held modifiers while you press.
- A modifier is required, except for `Print`, `F1`–`F12`, `Pause`, `Scroll Lock`, `Insert`.
- `Backspace` / `Delete` clears it ("Not set"); `Esc` or clicking elsewhere cancels.
- A shortcut already used by another action is rejected with "Used by <action>".
- **Where the desktop binds the shortcuts** (the GlobalShortcuts portal: KDE, GNOME, Hyprland) its keys are the real ones. The page shows them, says "Your desktop manages these shortcuts", and clicking one opens the desktop's own shortcut settings (on KDE: System Settings › Keyboard › Shortcuts › Recap) instead of recording. The section then has no Reset.
- **Elsewhere** Recap binds them itself: on Sway and Hyprland through the compositor, on X11 with key grabs. A key another app already grabbed shows **Taken by another app**.
- **The Flatpak on Sway** can't bind keys from its sandbox: the page shows the `bindsym` lines for the chosen keys, with a copy button, to add to the Sway config.
- **On Windows** the note adds that most Win-key shortcuts belong to Windows, and links to the Windows setting that stops Print Screen from opening Snipping Tool.

### File-name patterns
- Placeholders `{date}` (`2026-12-02`), `{time}` (`14-32-07`), `{n}` (counter). The extension is added automatically.
- Live preview under the label. Empty names and names with `/` show an error and are not saved.

### Shared with other screens
- **Audio toggles** are the same values as `S` / `M` in the Capture menu; changing either updates both.
- **Colour format** is the same value as the switch in Pick colour.
- Changed defaults apply to the **next** capture or window. Open Editor and Trimmer windows keep their current tool, colour and stroke.
- Language list needs at least one language selected.

### Managed settings
- Settings fixed by the system configuration (`recap/managed.toml` in `` or `~/.config`, written by the NixOS and Home Manager modules from `programs.recap.settings`) are **locked**: the row is greyed out and says "Set by your system configuration". Reset leaves them alone.

### Desktop-dependent defaults
- Some defaults depend on where Recap runs: Quick access › Show after capture is off on GNOME Wayland, and Windows has its own shortcuts (above). They are true defaults: Reset returns to them.

---

## 08 · History

A **bottom sheet** of past captures over the live desktop. Same cards as Quick access, but it keeps captures after Quick access has dismissed them.

### Sheet
- Slides up from the **bottom centre** of the screen and sits on the bottom edge (rounded top corners, grab handle). Size: up to 820 px wide and 520 px tall (or 62% of the screen height); three cards per row, so most of the desktop stays visible.
- The desktop behind is **dimmed lightly**: a gradient, darker at the bottom where the sheet comes from, lighter towards the top.
- Closing slides it back down and lifts the dim. A small "Open history" pill stays at the bottom centre in the mockup.

### Opening and closing
- Global shortcut (`Super+Shift+H`, set in Settings), `H` or the clock button in the Capture menu footer (leaves the capture first), `recap history`, **History** in the tray menu or a middle click on the tray icon, or **Open** in Settings › History.
- It opens on the screen the user is at. It doesn't open over a recording (the tray greys it out).
- `Esc`, ×, or a click on the dimmed desktop closes it. Only one History sheet exists.

### Layout
- Header: "History", count against the limit (`12 / 50`), filter **All / Screenshots / Recordings / GIFs**, close.
- Cards in a grid, newest first, grouped **Today / Yesterday / Earlier**.
- Footer: "Keeps the last N captures" (plus "M pinned, always kept"), **Change** (opens Settings › History), **Clear history…** (asks first).
- Empty states: "History is empty…" and "Nothing of this type in history."

### Card
- Thumbnail with the Quick access badge (`PNG`, `MP4 · m:ss`, `GIF · m:ss`); recordings play on hover, GIFs always animate.
- Card and info line look exactly like a Quick access card (shared `.cap` style): glass card, one line with the file name, then `W × H · size · time`; captures that were never saved add "· copied only".
- **Drag out:** drag any card to drop the file into another app (file manager, chat, email, browser upload). As soon as the drag starts, the sheet **slides down out of the way** and the dim is removed, so every drop target is visible. When the drag ends (dropped or cancelled) the sheet slides back up.
- Hover actions: the same overlay as a Quick access card:
  - Centre: **Copy** (image or file) and **Save** (copied-only captures are saved to the default folder; saved ones offer Save as…).
  - Icon toolbar, top-right (tooltips name each): **Edit** (screenshots) or **Trim** (recordings, GIFs), **To GIF** (recordings), **Show in folder**, **Pin** (always kept, never pruned; a pin mark stays top-left when not hovered), **Remove from history** (the file is kept).
  - Bottom-right: "Drag to an app" hint. The type badge stays bottom-left.
- **To GIF:** the same Convert to GIF popover and progress overlay as Quick access (frame rate, width, loop, live estimate). The popover floats beside the card. The finished GIF is added to the top of History as a new capture (and to Quick access in the app).
- **Missing file:** if a saved file was moved or deleted, the card is greyed out with "File was moved or deleted" and a **Remove** button.

### What is kept
- Every finished capture is added: screenshots (copied, saved or pinned), recordings, GIFs, and Editor/Trimmer exports.
- **Limit** (Settings › History): last 10 / 25 / 50 / 100 / 250 (default 50). When over the limit, the oldest unpinned entries are removed. Lowering the limit applies at once ("Removed N oldest captures…").
- Removing an entry or pruning never deletes saved files. Captures that were only copied are stored in `~/.local/share/recap/history/` and are deleted with their entry.
- **Keep captures that were only copied** (default on). Off: only saved files are added.
- **Clear history** removes all entries, pinned ones included.

---

## 09 · Scrolling capture

Captures content longer than the screen (a web page, a chat, a document) as one tall image. Unlike a screenshot, the screen is **live**: the user scrolls the app and Recap stitches each new frame onto the image.

### Starting
- From Capture & annotate (02): **Scrolling capture** button (`Ctrl+L`) in the toolbar. The selected region is carried over and the screens unfreeze ("Screens unfrozen — scroll the page to capture more").
- Global shortcut **Scrolling capture** (`Super+Shift+S`, Settings › Shortcuts; no default on Windows, where Snipping Tool owns it) and `recap scroll` go straight to area selection. The tray menu has a **Scrolling capture** item after Screenshot.
- Not a card in the Capture menu (01): the menu stays at four modes.
- Like recording, it asks to share the screens (on Wayland, the portal's dialog). Where Auto-scroll is possible it also asks to control the pointer, in the same dialog.

### Area selection
- Hint bar: Scrolling capture · Drag over the part that scrolls · Click a window to use its whole scroll area · `Esc` cancel.
- Hovering a window highlights it with a dashed outline and the label `Scroll area · <window title> · W × H`. A click selects the whole window; a toolbar or other fixed part inside it is found once the page moves (see Fixed headers).
- A dragged region is used as drawn. A click (or a drag under 40 px) on the bare desktop is refused: "Nothing scrolls there — pick an area inside a scrollable window". The same toast shows if the page has not moved five seconds after capturing began.
- `Esc` goes back to the Capture menu (the screens freeze again).

### Capturing
- The region gets a **marching outline** just outside it (purple; red while there is a gap); the rest of the screen is dimmed. Nothing is drawn inside the region, so Recap never ends up in the image. The label above shows the output size, `W × H` in device pixels, growing as you scroll.
- The overlay is **click-through**: the mouse wheel, scroll bar and scroll keys (`↑` `↓` `PgUp` `PgDn` `Space` `Home` `End`) reach the app as usual. The pointer is left out of the frames.
- **Keys:** the app keeps the keyboard. `Enter`, `Esc`, `Ctrl+C`, `Ctrl+S` and `Ctrl+E` reach Recap after a click on the toolbar. Pressing the Scrolling capture shortcut again (or `recap scroll`) while capturing does **Done**.
- Frames are grabbed about 30 times a second. A frame that overlaps the image (by at least 24 px) extends it, **up or down**, so scrolling back up is harmless. Content that changes in place (a blinking caret) and a moving scroll bar do not disturb it.
- **Fixed headers:** a header that stays put while the page scrolls is detected and kept **once** at the top, not repeated in every frame; a fixed footer is kept once at the bottom. Small marks on both sides of the outline show where the header ends, and the label says "header kept once".
- **Auto-scroll** button scrolls down one wheel notch at a time, each once the page has moved, until the end of the page ("Reached the end of the page"). Scrolling up by hand, or **Stop**, ends it. Where the desktop does not let Recap scroll (a portal without remote desktop, or permission refused) the button is disabled and its tooltip says so.
- **Start over** (restart icon) throws away what was stitched and starts again from the current position ("Started over from this point").
- **Limit:** 20,000 px tall; stitching stops there ("Reached the 20,000 px limit").

### Gaps
- Scrolling faster than one region-height between two frames (a hard fling, `End`) leaves rows that were never seen. The new frames are kept aside, the outline turns red, and the status reads "**Gap** — scrolled too fast. Scroll back up slowly to fill it".
- Once frames connect the two parts, they merge and the warning clears.
- Finishing with a gap keeps only the part that includes the starting point; the toast adds "the part after the gap was left out".

### Live preview
- A glass panel beside the region (on whichever side has room) shows the stitched image shrunk to fit, growing as you scroll.
- A purple frame marks what the region shows right now. Gaps are drawn as red dashed bands, and parts after a gap are dimmed.
- Footer: output size and how many times taller than wide it is. (The mockup's "% of page" header is left out: Recap cannot know how long the page is.)

### Toolbar
Under the region (above it when there is no room):

| Item | Shortcut | Behaviour |
|------|----------|-----------|
| Status | — | "Scroll the page to capture more" → "Capturing · N px — keep scrolling" (or "Auto-scrolling… N px") → "Reached the end · N px"; red when there is a gap |
| Auto-scroll / Stop | — | See above |
| Start over | — | See above |
| Open in editor | `Ctrl+E` | Opens the stitched image in 03 Image editor |
| **Done** (primary) | `Enter` | Does what Settings › Capture › *Enter key does* says, as in 02 |
| Cancel | `Esc` | Back to area selection |

- Without a button, as in 02: `Ctrl+C` copies the PNG and `Ctrl+S` saves it to `~/Pictures/Recap/Screenshot <timestamp>.png`.
- Done, Copy and Save then go to Quick access (05), like a normal screenshot. The output is a regular screenshot: History, the editor and Quick access treat it the same way.
- No annotation tools while capturing (the screen is live); annotate in the editor afterwards.

---

## Background service, tray & command line

Not a screen of its own: what keeps Recap ready and lets other programs and the desktop reach it.

### Background service
- One process runs in the background (`recap daemon`), so a shortcut opens the frozen screens at once. Any `recap` command starts it on demand and hands it the command.
- **Launch at login** (Settings › General) starts it with the session.

### Command line
| Command | Does |
|---------|------|
| `recap`, `recap capture` | Freeze the screens and open the capture menu |
| `recap screenshot` | Straight to region select |
| `recap record` | Straight to recording area select |
| `recap scroll` | Straight to scrolling capture area select; while capturing, Done |
| `recap text` | Grab text from a region |
| `recap colour` | Pick a colour |
| `recap history` | Show History |
| `recap edit FILE` | Open an image in the Image editor |
| `recap trim FILE` | Open a video in the Trimmer |
| `recap settings [SECTION]` | Open Settings, e.g. `recap settings recording` |
| `recap stop` | Stop the recording in progress |
| `recap daemon` / `recap quit` | Run / stop the background service |
| `recap help` / `recap version` | Help and version |

The global shortcuts run the same commands.

### System tray
- An icon in the panel while the service runs (Settings › General › Show in system tray). Needs a panel with tray support; stock GNOME has none.
- Left or right click opens the menu; a middle click opens History.
- **Menu:** Capture…, Screenshot, Scrolling capture, Record, Grab text, Pick colour (each with its shortcut) · History · Settings… · Quit Recap.
- **While recording:** **Stop recording** replaces the capture items, History is greyed out, and the tooltip shows "Recording · m:ss" (or "Recording paused · m:ss").

---

## Annotation engine (shared)

Used by 02 Capture & annotate and 03 Image editor (`annotate.js`).

### Tools
| Tool | Key | Behaviour |
|------|-----|-----------|
| Select / move | `V` | Click to select a shape, drag to move it, `Delete`/`Backspace` removes it. A selected shape shows handles (see below) |
| Crop *(editor only)* | `C` | Drag a crop rectangle, then Apply/Cancel |
| Pen | `P` | Freehand, smoothed curves |
| Line | `L` | Straight line; `Shift` snaps to 45° |
| Arrow | `A` | Line with a filled head and soft shadow; `Shift` snaps to 45° |
| Rectangle | `R` | Rounded-corner outline; `Shift` makes a square |
| Ellipse | `E` | Outline; `Shift` makes a circle |
| Highlighter | `H` | Wide, see-through (38%) freehand stroke |
| Text | `T` | Click to type; `Enter` confirms, `Shift+Enter` adds a line, `Esc` cancels; drop shadow |
| Step counter | `N` | Click to place numbered circles (1, 2, 3…, next = highest + 1); white ring, text colour picked for contrast |
| Pixelate | `B` | Drag a rectangle to pixelate the image underneath; block size follows the stroke size |

- Tool keys do nothing while typing in a text box or with a modifier held.
- Very small drags are ignored.

### Handles
With Select, the selected shape shows handles that reshape it. Handles are drawn above everything, so one on the edge of the capture region stays whole.
- **Line, arrow:** a handle at each end and one in the middle (filled in the accent colour). Dragging an end moves only that end; `Shift` snaps it to 45° from the other end. The curve keeps its bend relative to the line.
- **Curves:** dragging the middle handle bends a line or arrow into a smooth curve through that point; the arrowhead follows the curve. `Shift` keeps the bend symmetric. Dragging it back to the middle (within 4 units) makes the line straight again.
- **Rectangle, ellipse, pixelate:** four corner and four edge handles. Corners move against the opposite corner (`Shift` keeps it square); edges move one side. Dragging past the opposite side flips the box.
- Pen, highlighter, text and step counters have no handles; they are only moved.
- The cursor shows what a handle does (resize arrows on box handles, a crosshair on line handles). A selected shape's handles win over the capture region's own resize handles.

### Style
- **Colour palette (9):** red `#ff4d5e`, orange `#ff9f1a`, yellow `#ffd23f`, green `#3ddc97`, blue `#3fa7ff`, purple `#a66bff`, pink `#ff6fae`, white, near-black, plus a **custom colour** picker. Default: red.
- **Stroke:** Thin (2) / Medium (4) / Thick (8). This also sets text size, step circle size and pixelate block size.
- Popover button shows the current colour.

### History
- **Undo** `Ctrl+Z`, **Redo** `Ctrl+Shift+Z` / `Ctrl+Y`; buttons are disabled when there is nothing to undo/redo.
- Moving, reshaping or deleting a shape and cropping can all be undone (one step per drag).

### Output
- Exports draw annotations without selection outlines.
- Shapes are stored in image pixel coordinates, so they stay sharp on HiDPI screens and at any export scale.

---

## Shared behaviour & conventions

- **Toasts** confirm every action (copy, save, pin, mute…) with an icon; they hide after about 2.4 s. Settings › General › Toast notifications turns them off.
- **Tooltips** show the action name and shortcut.
- **Default save locations:** `~/Pictures/Recap/` (images), `~/Videos/Recap/` (video/GIF). On Windows, `Recap` in the user's Pictures and Videos folders.
- **File names:** `Screenshot <YYYY-MM-DD HH-MM-SS>.png`, `Recording <timestamp>.mp4`, `<name>-edited.<ext>`, `<name> (trimmed).<ext>`, GIF uses the recording name with `.gif`.
- **HiDPI:** overlays work in device pixels; sizes shown are in device pixels.
- **Multi-monitor:** all monitors freeze together; the Capture menu appears on the monitor with the cursor. Quick access and History open on the screen the user is at.
- **Platforms:** Wayland captures through xdg-desktop-portal and PipeWire. On X11 Recap reads the X server directly (no permission dialogs) and snaps through EWMH. Windows: see [docs/03-windows](../03-windows/index.html). The Flatpak on GNOME needs screenshot permission once.
- **Clipboard:** images are copied as PNG; recordings and GIFs are copied as files.
- **Look:** dark theme, frosted-glass panels, colour per mode (Screenshot purple, Record red, OCR blue, Colour amber, Quick access and History green, Trimmer blue, Settings neutral grey).
- **Capture cards:** Quick access (05) and History (08) use one card design: glass card, one-line info, the same hover overlay (Copy / Save in the middle, icon toolbar top-right, "Drag to an app" hint), the same GIF popover and progress overlay.

## Mockup-only (not product features)

- `desktop.js` draws a fake desktop so snapping, OCR and colour picking have something to work with; OCR returns the known text positions instead of doing real recognition.
- Encoding, GIF conversion, export and saving to disk are simulated (timers and progress bars).
- The Capture menu (01) shows "Cancelled — screens unfrozen" on `Esc`; the page has no other way to show that the capture ended. The app shows nothing.
- The mockups show the Linux/Wayland look only: no tray, no command line, no managed settings, no platform-specific shortcut notes.
- "Replay demo" (in the empty state of Quick access) and the demo items it adds.
- Data is passed between pages with browser storage and URL parameters; the real app will pass it internally.
- Scrolling capture (09) raises the fake browser and gives it a long page that really scrolls; stitching copies rows from that page instead of matching real frames.
- Settings (07) are kept in `localStorage` instead of `settings.toml`; the folder picker, "Open" settings file and the system shortcut dialog are simulated.
- History (08) starts with fixed demo entries (including one missing file); "Restore demo" and the "Open history" pill exist only in the mockup. Edit opens the editor with a demo image.
