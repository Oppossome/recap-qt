# Milestone 8: KDE-native recording backend

This milestone was split out of Milestone 7. It needs the desktop file that the Milestone 7 packages install: KWin authorises `zkde_screencast_unstable_v1` only for the executable that an installed `.desktop` file names in `X-KDE-Wayland-Interfaces`. That key is already in `packaging/linux/io.github.oppossome.recap_qt.desktop`.

## KDE-native backends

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

## Verification
- Protocol messages are unit-tested against recorded byte sequences.
- With the deb or the Nix package installed on KDE Wayland, check that:
  - `recap-qt -v record screen --backend kwin` records without a portal dialog;
  - `record window` records the picked window;
  - `auto` falls back to `portal` and logs the reason when the protocol global isn't advertised, for example under the AppImage or Flatpak.
