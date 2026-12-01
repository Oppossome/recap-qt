# Milestone 7: Packaging and distribution

This milestone makes recap-qt installable without a Go toolchain:
- release builds for Linux and Windows;
- distro packages, an AppImage and a Flatpak;
- a Windows installer and winget;
- CI that runs the existing checks on both operating systems.

It also unlocks the KDE-native backends. KWin only lets a program use `org.kde.KWin.ScreenShot2` and its private screencast protocol when an installed `.desktop` file declares them for that executable.

Most of this is infrastructure (CI, release config, packaging manifests), so per `AGENTS.md` each section is confirmed before it's added. The open questions at the end need answers first.

## 0. Prerequisites in the code

- **Version stamping:** release builds set `-ldflags "-X main.version=<tag> -s -w"` and `-trimpath`. `recap-qt version` already prints `main.version`.
- **App identity:** one app ID used everywhere, proposed as `io.github.oppossome.recap_qt`. It names the desktop file, the AppStream ID, the Flatpak ID, the icon name and the Windows AppUserModelID.
- **Icons:** the tray icon is drawn in code today. A generator in `tools/iconsgen` (a `go run` program) writes the PNG sizes (16–512) and the multi-size `.ico` from the same drawing code, so the icon has one source of truth. The outputs are generated files and are never hand-edited.
- **Desktop entry** (`recap-qt.desktop`):
  ```ini
  [Desktop Entry]
  Type=Application
  Name=recap-qt
  Exec=/usr/bin/recap-qt
  Icon=io.github.oppossome.recap_qt
  Categories=Utility;Graphics;
  X-KDE-DBUS-Restricted-Interfaces=org.kde.KWin.ScreenShot2
  X-KDE-Wayland-Interfaces=zkde_screencast_unstable_v1,org_kde_plasma_window_management
  ```
  `Exec` must match the installed path exactly for KWin to authorise it. Each package sets its own path.
- **AppStream metainfo** (`io.github.oppossome.recap_qt.metainfo.xml`): the description, screenshots, OARS rating, licence and releases. Flathub requires it, and software centres use it.
- **`recap-qt doctor`:** a new CLI command that prints:
  - the session (Wayland or X11, the desktop);
  - which capture, recording and hotkey backends are usable;
  - which runtime tools are found (ffmpeg, gst-launch with pipewiresrc and x264enc, tesseract with its languages, wl-copy or xclip);
  - which portal interfaces are present.

  It includes the stale-portal check: if the portal frontend lacks `XDG_CURRENT_DESKTOP`, it suggests `systemctl --user restart xdg-desktop-portal.service`. Bug reports from packaged installs then have something concrete to paste.
- **Windows binary:**
  - It is built with `-H windowsgui` so the daemon doesn't open a console window.
  - CLI commands call `AttachConsole(ATTACH_PARENT_PROCESS)` at startup, so `recap-qt capture screen -o x.png` run from a terminal still prints output and returns its exit code.
  - An icon, version info and a manifest (PerMonitorV2 DPI awareness, UTF-8 code page) are embedded with `go-winres`, pinned via `go get -tool`. It generates `.syso` files at release time; they are not committed.

## 1. CI (GitHub Actions)

- **`ci.yml`** runs on push and PR:
  - **Linux:** `cachix/install-nix-action` with a Nix store cache, then `nix-shell --run '…'` for tests, lint (Linux and Windows) and both builds. CI then uses exactly the development environment.
  - **Windows** (`windows-latest`): `go test ./...` with `CGO_ENABLED=0`. Windows-only code (GDI, the clipboard, hotkeys, named pipes) is compiled but has never had its tests run on Windows.
- **`release.yml`** runs on `v*` tags and does everything in sections 2–5, then publishes a GitHub Release with checksums.

## 2. Release builds (GoReleaser)

GoReleaser handles the archives, checksums, deb/rpm (nfpm), the AUR `-bin` package, the winget manifest and the GitHub Release. It runs from CI, installed by its action. It is not added to `go.mod`, because its dependency tree is very large.

| Target | Build |
|---|---|
| `linux/amd64` | Native runner, cgo (Gio links wayland, xkbcommon, EGL, Vulkan, X11) |
| `linux/arm64` | Native `ubuntu-24.04-arm` runner in a separate job. GoReleaser OSS has no split/merge builds, so the job uploads its artifacts to the same release. |
| `windows/amd64`, `windows/arm64` | Cross-compiled with `CGO_ENABLED=0` |

The Linux builds run on the oldest supported Ubuntu runner, so the glibc requirement stays low.

## 3. Linux packages

**Runtime dependencies** (required unless marked as recommended):
- `ffmpeg`;
- `gstreamer` with `plugins-good` (`pipewiresrc`) and `plugins-ugly` (`x264enc`), for Wayland recording;
- `wl-clipboard` or `xclip`;
- `tesseract` (recommended) plus `tesseract-data-eng`;
- libwayland, libxkbcommon, libEGL and libvulkan.

| Format | How | Notes |
|---|---|---|
| **.deb / .rpm** | GoReleaser nfpm | Installs `/usr/bin/recap-qt`, the desktop file, icons and metainfo. Dependencies are declared by distro name. |
| **AUR** | GoReleaser publishes `recap-qt-bin`. A source `recap-qt` PKGBUILD is maintained in the AUR. | Needs an AUR account and an SSH key secret. |
| **AppImage** | `appimagetool` in CI. Only recap-qt and its desktop file and icons are bundled; ffmpeg, GStreamer and tesseract come from the host. | The executable runs from `/tmp/.mount_*`, so KWin's restricted interfaces can't be authorised. On KDE it uses the portal. This is documented. |
| **Nix** | `package.nix` with `buildGoModule`. `wrapProgram` adds the runtime tools to `PATH`, sets `GST_PLUGIN_SYSTEM_PATH_1_0` and `LD_LIBRARY_PATH` for the libraries Gio dlopens, and installs the desktop file. | Also usable as `nix-build`. Upstreaming to nixpkgs is a later step. |
| **Flatpak** | See section 4. | |

## 4. Flatpak (Flathub)

- **Manifest** `io.github.oppossome.recap_qt.yml`:
  - **Runtime:** the `org.freedesktop.Platform` runtime with the Go SDK extension.
  - **Dependencies:** Go modules come from a generated sources file, because Flatpak builds offline. tesseract and the `eng` data, wl-clipboard and xclip are bundled modules. ffmpeg comes from the `org.freedesktop.Platform.ffmpeg-full` extension. GStreamer and pipewiresrc are in the runtime.
- **Permissions:**
  - `--socket=wayland`, `--socket=fallback-x11`, `--device=dri`, `--share=ipc`;
  - `--talk-name=org.kde.StatusNotifierWatcher` for the tray and `--talk-name=org.freedesktop.Notifications`;
  - `--filesystem=xdg-pictures` and `xdg-videos` for the default save folders.
- **Code changes it needs:**
  - **Autostart:** inside Flatpak (detected via `/.flatpak-info`), use the Background portal's `RequestBackground` with `autostart=true` instead of writing `~/.config/autostart`. This is a new branch in `platform/autostart`.
  - **Capture and scripts:** KWin ScreenShot2 and the placement script need `--talk-name=org.kde.KWin`, and KWin can't authorise sandboxed apps by path anyway. In Flatpak, recap-qt uses the portal backends and the popup isn't placed by the KWin script. This is detected and documented, with no silent fallback: the `auto` backend resolves to `portal`, and an explicit `kwin` is an error.
  - **IPC:** the socket lives in `$XDG_RUNTIME_DIR/app/<id>/`. The CLI inside the sandbox is reached with `flatpak run io.github.oppossome.recap_qt capture area`, which the README documents for desktop shortcut bindings.
- **Submission:** to Flathub after the manifest builds in CI. It needs screenshots in the metainfo.

## 5. Windows

- **Zip:** `recap-qt.exe`, README and LICENSE.
- **Installer:** Inno Setup, built on the Windows release runner.
  - It installs per user by default (no admin) to `%LocalAppData%\Programs\recap-qt`.
  - It adds a Start Menu shortcut and has a "Start recap-qt when I log in" checkbox, which writes the same `HKCU\…\Run` value that `platform/autostart` uses.
  - Before upgrading or uninstalling, it runs `recap-qt quit` so a running daemon releases the exe. Uninstalling removes the Run value; config and screenshots are kept.
  - It supports silent installs (`/VERYSILENT`), which winget requires.
- **winget:** GoReleaser opens a PR to `microsoft/winget-pkgs` from a fork, which needs a token. ffmpeg (`Gyan.FFmpeg`) and tesseract (`UB-Mannheim.TesseractOCR`) are declared as package dependencies. recap-qt still fails with explicit errors and `recap-qt doctor` explains what's missing, because winget dependency support is not guaranteed.
- **Code signing:** unsigned builds trigger SmartScreen warnings. Options are SignPath's free OSS programme, a paid certificate, or shipping unsigned at first. This needs a decision.

## 6. KDE-native backends

These are enabled by an installed desktop file.

- **ScreenShot2:** with the desktop file installed, KWin authorises it reliably. Today it sometimes refuses and recap-qt falls back to the portal.
- **New recording backend `kwin`** (`platform/record`): what Spectacle does.
  - It connects to the Wayland display, binds `zkde_screencast_unstable_v1`, and asks KWin to stream:
    - an output: `stream_output`;
    - a window: `stream_window` with the UUID from KWin's interactive picker, `org.kde.KWin.queryWindowInfo` over D-Bus;
    - a region: `stream_region`.
  - KWin replies with a PipeWire node ID, which feeds the existing pipeline as `pipewiresrc path=<node>`. There is no portal dialog, no permission prompt, and it doesn't depend on the portal frontend being healthy.
  - **Wayland client:** a small wire-protocol client in `platform/wayland` (a Unix socket, the registry, one interface, fd-less requests), not a large binding library. Protocol messages are unit-tested against recorded byte sequences.
  - **Selection order:** on KDE Wayland, `auto` picks `kwin` when the global is advertised. When it isn't (not installed, AppImage, Flatpak), it uses `portal`, and `-v` logs the reason, the same way the capture backends do.
  - **New feature:** this backend makes **window recording** possible on KDE Wayland (`recap-qt record window`).

## Docs
- README: an install section per platform, the runtime dependency table, the Flatpak and AppImage limitations, and `recap-qt doctor`.
- `AGENTS.md`: add the packaging directory to the layout section once it's agreed.

## Verification
- **CI:** both workflows green on a test tag in a fork or on a prerelease tag.
- **Install in VMs or containers:**
  - deb on Debian and Ubuntu, rpm on Fedora, the AUR package on Arch;
  - the AppImage on a clean distro;
  - the Flatpak with `flatpak-builder --install` on KDE;
  - the Windows installer and winget (`winget install --manifest`) in a Windows VM.

  For each install: `recap-qt doctor`, a capture, a recording, OCR, and that autostart survives a re-login.
- **On this machine:** with the deb or Nix package installed, ScreenShot2 is authorised without fallback, and `record --backend kwin` works without the portal.

## Open questions
1. **App ID:** `io.github.oppossome.recap_qt`? It needs the GitHub repo at `github.com/Oppossome/recap-qt` to be public for Flathub verification.
2. **Directory for packaging files:** `AGENTS.md` discourages extra template directories without a concrete need. Packaging is a concrete need; I'd propose a single `packaging/` folder for the desktop file, metainfo, Flatpak manifest, Inno Setup script and `package.nix`. Is that acceptable?
3. **Which targets for the first release:** all of them, or start with GitHub Release archives plus deb/rpm, AUR and Nix, and add Flatpak, winget and the installer afterwards?
4. **Windows code signing:** SignPath (free, with an application process), a paid certificate, or unsigned for now?
5. **KDE recording backend:** keep it here as section 6, or split it into its own milestone? It's the largest code change in this plan.
