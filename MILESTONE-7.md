# Milestone 7: Packaging and distribution

This milestone makes recap-qt installable without a Go toolchain:
- release builds for Linux and Windows;
- distro packages, an AppImage, a Flatpak and a Nix flake;
- a Windows installer and winget;
- CI that runs the existing checks on both operating systems.

It also unlocks KWin's ScreenShot2 interface. KWin only authorises a program for it when an installed `.desktop` file declares it for that executable. The KDE screencast recording backend, which the same desktop file enables, is in `MILESTONE-8.md`.

## Decisions
- **App ID:** `io.github.oppossome.recap_qt` (`internal/appinfo.ID`). It names the desktop file, the AppStream ID, the Flatpak ID, the icon and the Windows AppUserModelID. Qt sets it as the desktop file name, which is the Wayland app_id.
- **Layout:** one top-level `packaging/` directory holds all packaging files. Workflows live in `.github/workflows/`.
- **Targets:** linux/amd64, linux/arm64 and windows/amd64. windows/arm64 comes later.
- **No GoReleaser:** since the move to Qt, every target needs cgo and Qt built natively, and GoReleaser OSS can't merge builds from different runners. Releases are built with plain Actions jobs plus the nfpm CLI.
- **Windows code signing:** builds are unsigned for now, and the README documents the SmartScreen warning. Revisit SignPath's open-source programme later.

## 0. Prerequisites in the code
- **Version stamping:** release builds use `-trimpath -ldflags "-s -w -X main.version=<version>"`.
- **Icons:**
  - `internal/appinfo.Icon` draws the icon, and the tray uses it.
  - `go run ./tools/iconsgen` writes `packaging/icons/hicolor/*/apps/<id>.png` and `packaging/windows/recap-qt.ico`. These are generated files.
  - A test fails when the committed icons are stale.
- **Desktop entry and metainfo:** in `packaging/linux/`. Each package replaces `@EXEC@` with its exact installed path, because KWin matches that path.
- **Autostart launcher:** the autostart entry runs:
  - `$APPIMAGE` for an AppImage;
  - `$RECAP_QT_EXEC` when a packager sets it (Nix sets `recap-qt`, so the entry survives upgrades and keeps the wrapper's environment);
  - otherwise the running executable.
- **`recap-qt doctor`** prints:
  - the session, the desktop and whether it runs in Flatpak;
  - which capture backends open;
  - the recording tools, including the GStreamer `pipewiresrc` and `x264enc` elements;
  - the clipboard tool;
  - tesseract and the configured languages;
  - the hotkey backend;
  - the portal interfaces, plus the stale-portal check: a frontend running without `XDG_CURRENT_DESKTOP` gets the hint `systemctl --user restart xdg-desktop-portal.service`.

  It exits 1 when a required check fails.
- **Windows binary:**
  - built with `-H windowsgui`;
  - CLI commands call `AttachConsole(ATTACH_PARENT_PROCESS)` (`internal/platform/console`), but the daemon doesn't;
  - `go-winres` (a `go tool`) embeds the icon, the version info and a manifest with PerMonitorV2 DPI awareness. go-winres can't set the UTF-8 active code page; recap-qt and Qt use the wide Win32 APIs, so this isn't needed;
  - `.syso` files are generated at release time only.

## 1. CI (`.github/workflows/ci.yml`)
- **Linux:**
  - Nix with a store cache;
  - `nix develop -c` running tests, lint and build;
  - `nix flake check`, which builds the package and so verifies `vendorHash`.
- **Windows:** MSYS2 UCRT64 with Go, GCC and Qt 6, running tests (offscreen), lint and build.
- **Flatpak:** `flatpak-builder` builds the manifest.

## 2. Releases (`.github/workflows/release.yml`, on `v*` tags)

| Job | Runner | Output |
|---|---|---|
| linux (amd64) | `ubuntu-24.04` | tar.gz install tree, deb, rpm, AppImage |
| linux (arm64) | `ubuntu-24.04-arm` | the same |
| windows | `windows-latest` + MSYS2 UCRT64 | zip and Inno Setup installer. `packaging/windows/bundle.sh` runs `windeployqt6` and copies the remaining UCRT64 DLLs. |
| flatpak | flatpak-builder container | `.flatpak` bundle |
| publish | – | `SHA256SUMS` and the GitHub Release. A tag with `-` is a prerelease. |
| winget | – | `wingetcreate update Oppossome.recap-qt`. Needs the `WINGET_TOKEN` secret. |

Ubuntu 24.04 is the oldest release with Qt 6 layer-shell-qt, so it sets the glibc floor. If a secret is missing, its job logs a notice and skips. Actions are pinned to commit SHAs.

## 3. Linux packages

| Format | Files | Notes |
|---|---|---|
| deb / rpm | `packaging/linux/nfpm.yaml`, `stage.sh` | Dependencies are declared by distro name. |
| AppImage | `packaging/appimage/build.sh` | linuxdeploy with its Qt plugin bundles Qt, the wayland/xcb plugins and layer-shell-qt. ffmpeg, GStreamer and tesseract come from the host. KWin can't authorise it, so on KDE it uses the portal. |
| Nix | `flake.nix`, `default.nix`, `shell.nix`, `packaging/nix/` | See below. |
| Flatpak | `packaging/flatpak/` | See section 4. |

**Nix:**
- `packaging/nix/package.nix` uses `buildGoModule` in callPackage style, so it can be upstreamed to nixpkgs.
- `wrapQtAppsHook` sets the Qt plugin paths, and the wrapper adds:
  - ffmpeg-full, GStreamer, tesseract, wl-clipboard and xclip to `PATH`;
  - `GST_PLUGIN_SYSTEM_PATH_1_0`;
  - `RECAP_QT_EXEC=recap-qt`.
- It installs the desktop file, metainfo and icons.
- `flake.nix` exposes:
  - `packages.{default,recap-qt}`;
  - `apps.default`;
  - `devShells.default` (`packaging/nix/shell.nix`);
  - `checks`;
  - `overlays.default`.
- `vendorHash` must be updated after `go.mod` changes.

## 4. Flatpak (Flathub)
- **Manifest:** `packaging/flatpak/io.github.oppossome.recap_qt.yml`.
  - Runtime: `org.kde.Platform` 6.11 with the Go SDK extension.
  - Bundled modules:
    - layer-shell-qt;
    - leptonica, tesseract and the `eng` data;
    - wl-clipboard and xclip;
    - x264 and gst-plugins-ugly (`x264enc`);
    - the ffmpeg CLI (the runtime ships only libraries).
  - The Go modules come from `go-sources.json` and `modules.txt`, generated by `update-go-sources.sh`.
- **Permissions:**
  - wayland, fallback-x11, ipc, dri;
  - the PipeWire socket and pulseaudio;
  - the tray watcher and notifications;
  - `xdg-pictures` and `xdg-videos`.
- **Behaviour in the sandbox:**
  - `auto` capture resolves to `portal`, and an explicit `kwin` is an error;
  - popups aren't placed by the KWin script;
  - the IPC socket is in `$XDG_RUNTIME_DIR/app/$FLATPAK_ID/`;
  - autostart uses the Background portal's `RequestBackground`.
- **Before submitting to Flathub:**
  - add screenshots to the metainfo;
  - switch the app's own source from `dir` to a git tag.

## 5. Windows
- **Zip:** the bundled `recap-qt` folder, the README and the LICENSE.
- **Installer** (`packaging/windows/recap-qt.iss`):
  - installs per user to `%LocalAppData%\Programs\recap-qt`;
  - adds a Start Menu shortcut;
  - has a "Start recap-qt when I log in" task that writes the same `HKCU\…\Run` value as `platform/autostart`;
  - runs `recap-qt quit` before upgrading or uninstalling;
  - removes the Run value on uninstall and keeps config and screenshots;
  - supports `/VERYSILENT`.
- **winget:**
  - the first manifest is submitted by hand with `wingetcreate new`, declaring `Gyan.FFmpeg` and `UB-Mannheim.TesseractOCR` as dependencies;
  - CI updates it after that.

## Verification
- **CI:** both workflows are green on a prerelease tag (for example `v0.1.0-rc1`).
- **Install tests:**
  - the deb on Ubuntu 24.04 and Debian 13, and the rpm on Fedora;
  - the AppImage on a clean distro;
  - `flatpak-builder --install` on KDE;
  - the installer (including `/VERYSILENT`) and `winget install --manifest` in a Windows VM.

  For each install, run `recap-qt doctor`, a capture, a recording and OCR, and check that autostart survives a re-login.
- **On this machine:** with the Nix package installed, ScreenShot2 is authorised with no portal fallback.

## Manual follow-ups
- The winget job runs only when the `WINGET_TOKEN` secret is set; without it, it logs a notice and skips. The Flatpak bundle is always built and attached to releases, and the Flathub submission stays manual.
- Generate `packaging/flatpak/go-sources.json` and `modules.txt` (`packaging/flatpak/update-go-sources.sh`).
- Make the first winget submission and create the `WINGET_TOKEN` secret.
- Add screenshots and submit to Flathub. Flathub verification of the `io.github.oppossome` ID needs the GitHub repo to be public.
