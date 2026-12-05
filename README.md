# Recap

A screenshot, screen recording and annotation tool for Linux, built with Rust and Qt 6 (QML).

![Capture menu](docs/00-screenshots/capture-menu.png)

## Features

- **Screenshot**: select a region, window or full screen, then annotate it in place with arrows, shapes, text, numbered steps, highlighter and pixelate.
- **Record**: record an area of the screen with system audio and/or microphone.
- **Grab text**: OCR any text on screen (Tesseract).
- **Pick colour**: a magnifier that copies the colour as HEX, RGB or HSL.
- **Image editor**: crop, annotate and "beautify" captures with gradient backgrounds, padding, rounded corners and shadows.
- **Video trimmer**: trim recordings and export them as MP4, WebM or GIF.
- **Quick access and history**: recent captures stay close at hand. You can copy, save, drag out, pin or reopen them.

## Screenshots

| Capture & annotate | Image editor |
|---|---|
| ![Annotating a screenshot](docs/00-screenshots/annotate.png) | ![Image editor with Beautify](docs/00-screenshots/editor.png) |
| **Video trimmer** | **Grab text** |
| ![Video trimmer](docs/00-screenshots/trimmer.png) | ![Grab text (OCR)](docs/00-screenshots/grab-text.png) |
| **Pick colour** | **History** |
| ![Colour picker](docs/00-screenshots/pick-colour.png) | ![History](docs/00-screenshots/history.png) |
| **Settings** | |
| ![Settings](docs/00-screenshots/settings.png) | |

## Installing

Recap targets Wayland desktops. It captures the screen through xdg-desktop-portal and PipeWire.

**Nix** (flake or `nix-build`):

```sh
nix run github:Oppossome/recap-qt          # try it
nix profile install github:Oppossome/recap-qt
```

**Flatpak**: CI builds a `recap.flatpak` bundle on every push to `main` (the `flatpak` job's artifact). To build it yourself:

```sh
flatpak-builder --user --install-deps-from=flathub --install --force-clean \
  build packaging/flatpak/org.recap.Recap.yml
flatpak run org.recap.Recap
```

In the Flatpak on Sway, Recap can't bind keys from its sandbox: Settings › Shortcuts shows the `bindsym` lines to add to your Sway config instead.

## Building

It needs Qt 6 (declarative, wayland, svg, multimedia), FFmpeg, Tesseract and, optionally, layer-shell-qt. The easiest way to get everything is the Nix shell:

```sh
nix-shell --run 'cargo build --release'
./target/release/recap
```

## Usage

`recap` runs as a small background service that starts on demand. Bind these commands to keys in your compositor, or set the global shortcuts in Settings:

```
Usage: recap [COMMAND]

Commands:
  (none), capture    freeze the screens and open the capture menu
  screenshot         go straight to region select
  record             go straight to recording area select
  text               grab text from a region
  colour             pick a colour
  history            show the history of past captures
  edit FILE          open an image in the editor
  trim FILE          open a video in the trimmer
  settings [SECTION] open Settings, e.g. `recap settings recording`
  stop               stop the recording in progress
  daemon             run the background service (started on demand)
  quit               stop the background service
```

## Development

```sh
nix-shell --run 'cargo test --workspace'
nix-shell --run 'cargo clippy --workspace --all-targets -- -D warnings'
```

The workspace is split into crates under [`crates/`](crates):

| Crate | Purpose |
|---|---|
| `recap-app` | The `recap` binary: Qt/QML UI, daemon and CLI |
| `recap-core` | Shared types: geometry, captures, settings, history, paths |
| `recap-capture` | Screen capture backends: frozen screens, window list, screencast |
| `recap-annotate` | Annotation model: shapes, tools, hit-testing, undo/redo |
| `recap-beautify` | Beautify maths: layout, gradients, shadow blur |
| `recap-media` | Recording: audio capture, FFmpeg encoding |
| `recap-ocr` | A small wrapper around Tesseract |

Design mockups and the feature spec are in [`docs/01-design`](docs/01-design). The architecture notes are in [`docs/02-architecture`](docs/02-architecture).

## License

[MIT](LICENSE)
