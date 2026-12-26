# Recap

A screenshot, screen recording and annotation tool for Linux and Windows, built with Rust and Qt 6 (QML).

![Recap: screenshots, recordings & annotation for Linux & Windows](docs/00-screenshots/social-preview.png)

## Features

- **Screenshot**: select a region, window or full screen, then annotate it in place with arrows, shapes, text, numbered steps, highlighter and pixelate.
- **Record**: record an area of the screen with system audio and/or microphone.
- **Scrolling capture**: scroll a page, chat or document (or let Auto-scroll do it) and get it as one tall image.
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
| **Settings** | **Capture menu** |
| ![Settings](docs/00-screenshots/settings.png) | ![Capture menu](docs/00-screenshots/capture-menu.png) |

## Installing

On Linux, Recap targets Wayland desktops first. It captures the screen through xdg-desktop-portal and PipeWire.

It also runs in X11 sessions (Xorg: i3, XFCE, Openbox, Plasma or GNOME on Xorg…). There it reads the X server directly, with no permission dialogs, snaps to windows through EWMH and binds its shortcuts with key grabs unless the desktop offers the GlobalShortcuts portal. If another app already owns a key, Settings › Shortcuts says so. Without a compositing manager (bare i3 or Openbox) the recording area is chosen on the frozen screen, and History shows without its dim.

On GNOME's default Wayland session, apps can't place their own windows, so Quick access and pinned images would open in the middle of the screen. Quick access is therefore off by default there (captures are still copied or saved); turn it on in Settings › Quick access, or use the "Ubuntu on Xorg" session to get it in the corner. The Flatpak on GNOME needs screenshot permission once: if captures do nothing, run `flatpak permission-set screenshot screenshot org.recap.Recap yes`.

**Nix** (flake or `nix-build`; to add it to your NixOS or Home Manager config, see [In your own flake](#in-your-own-flake)):

```sh
nix run github:Oppossome/recap-qt          # try it
nix profile install github:Oppossome/recap-qt
```

**Flatpak**: download `recap-vX.Y.Z-x86_64.flatpak` from the [latest release](https://github.com/Oppossome/recap-qt/releases/latest) and install it with `flatpak install --user recap-*.flatpak` (the KDE runtime comes from Flathub). Every `v*` tag attaches one; pushes to `main` build one as a CI artifact. To build it yourself:

```sh
flatpak-builder --user --install-deps-from=flathub --install --force-clean \
  build packaging/flatpak/org.recap.Recap.yml
flatpak run org.recap.Recap
```

In the Flatpak on Sway, Recap can't bind keys from its sandbox: Settings › Shortcuts shows the `bindsym` lines to add to your Sway config instead.

**Windows** (11, x64; 10 is untested): download `recap-vX.Y.Z-x86_64-setup.exe` from the same release and run it. It installs for your account only, into `%LOCALAPPDATA%\Programs\Recap`, without administrator rights. It is not signed yet, so SmartScreen may warn first. To build it yourself, see [docs/03-windows](docs/03-windows/index.html) §09: `packaging\windows\setup.ps1`, then `packaging\windows\package.ps1`.

### In your own flake

Add Recap as an input:

```nix
{
  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    recap = {
      url = "github:Oppossome/recap-qt";
      # Build against your nixpkgs, so Recap shares your Qt. Leave it out to keep Recap's own pin.
      inputs.nixpkgs.follows = "nixpkgs";
    };
  };
}
```

Then enable it with the module for your setup. There is no binary cache, so the first build compiles Recap from source.

**NixOS** installs the package and registers its D-Bus service:

```nix
nixosConfigurations.myhost = nixpkgs.lib.nixosSystem {
  modules = [
    ./configuration.nix
    recap.nixosModules.default
    { programs.recap.enable = true; }
  ];
};
```

Screen capture also needs `xdg.portal` (with your desktop's backend) and `services.pipewire`. KDE Plasma and GNOME turn both on. On other setups the module prints a warning while either is off.

**Home Manager** does the same for one user:

```nix
homeConfigurations.me = home-manager.lib.homeManagerConfiguration {
  # …
  modules = [
    recap.homeManagerModules.default   # also exported as recap.homeModules.default
    { programs.recap.enable = true; }
  ];
};
```

Both modules take `programs.recap.package` to swap in another build. Without a module, add `recap.packages.${pkgs.stdenv.hostPlatform.system}.default` to `environment.systemPackages` or `home.packages`, or apply `recap.overlays.default` to get `pkgs.recap`.

To start Recap at login, turn on Settings › General › **Launch Recap at login**, or set `general.launch_at_login` as shown below. Its autostart entry runs the `recap` on your `PATH`, so it keeps working after updates.

#### Settings from Nix

Both modules take `programs.recap.settings`, keyed like `~/.config/recap/settings.toml`. Open that file from Settings › About to see every key and its current value.

```nix
programs.recap = {
  enable = true;
  settings = {
    general.launch_at_login = true;
    shortcuts.screenshot = "Super+Shift+S";
    files.screenshots_dir = "~/Pictures/Screenshots";
    recording.fps = 60;
    quick_access.gif.fps = 24;
    text_colour.ocr_languages = [ "eng" "deu" ];
  };
};
```

- The settings go to a separate `recap/managed.toml`: `/etc/xdg/recap/` from NixOS (every user), `~/.config/recap/` from Home Manager. Recap keeps writing its own `settings.toml`, so Home Manager never finds a changed file in its way.
- Settings from Nix win, and the Settings window locks them ("Set by your system configuration"). Home Manager's win over NixOS's. Anything you leave out stays editable in the app.
- Remove a key and your own value for it comes back: Recap never writes the Nix values into `settings.toml`.
- Recap reads them at start: after a switch, run `recap quit` and start it again.
- An unknown key or an invalid value (`recording.fps = 45`) is a mistake in the whole layer: Recap ignores all of it, shows a warning, and logs which file and key were wrong.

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
  scroll             scrolling capture: pick an area, then scroll it
  text               grab text from a region
  colour             pick a colour
  history            show the history of past captures
  edit FILE          open an image in the editor
  trim FILE          open a video in the trimmer
  settings [SECTION] open Settings, e.g. `recap settings recording`
  stop               stop the recording in progress
  daemon             run the background service (started on demand)
  quit               stop the background service
  help               show this help
  version            show the version
```

When a command starts the service (outside the Flatpak), its messages go to `~/.local/state/recap/recap.log` (`$XDG_STATE_HOME`); attach it when reporting a bug. With `RECAP_DEBUG=1` they print to the terminal instead. The Flatpak's service logs to the journal.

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
| `recap-stitch` | Scrolling capture: joins overlapping frames into one tall image |

Design mockups and the feature spec are in [`docs/01-design`](docs/01-design). The architecture notes are in [`docs/02-architecture`](docs/02-architecture).

## License

[MIT](LICENSE)
