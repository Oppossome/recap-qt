# Development environment for recap-qt. Enter with `nix-shell`.
{ pkgs ? import <nixpkgs> { } }:

let
  # Qt 6 for the miqt bindings, plus layer-shell-qt for Wayland overlay and
  # popup placement.
  qtLibs = with pkgs; [
    qt6.qtbase
    qt6.qtwayland
    kdePackages.layer-shell-qt
  ];

  guiLibs = qtLibs ++ (with pkgs; [
    wayland
    libx11
    libxcb
  ]);

  # Qt finds its platform plugins (wayland, xcb, offscreen) through these.
  # nixpkgs normally wraps Qt programs to set them; `go run` binaries are not
  # wrapped.
  qtPluginPath = pkgs.lib.makeSearchPath pkgs.qt6.qtbase.qtPluginPrefix qtLibs;
in
pkgs.mkShell {
  nativeBuildInputs = with pkgs; [
    go
    gopls
    pkg-config
    git
  ];

  buildInputs = guiLibs ++ (with pkgs; [
    # Runtime tools recap-qt shells out to.
    ffmpeg-full # the default ffmpeg lacks x11grab (no libxcb)
    tesseract
    wl-clipboard
    xclip

    # Wayland screen recording: ScreenCast portal -> PipeWire -> GStreamer.
    pipewire
    gst_all_1.gstreamer
    gst_all_1.gst-plugins-base
    gst_all_1.gst-plugins-good
    gst_all_1.gst-plugins-bad
    gst_all_1.gst-plugins-ugly
  ]);

  CGO_ENABLED = "1";
  LD_LIBRARY_PATH = pkgs.lib.makeLibraryPath guiLibs;
  QT_PLUGIN_PATH = qtPluginPath;

  # nix-shell points TMPDIR at a per-shell /tmp/nix-shell-* dir that it deletes
  # on exit. Tools that capture this env (e.g. the VS Code Nix Env Selector)
  # outlive the shell and keep the dead path, breaking `go` ("creating work
  # dir"). Use the system temp dir instead.
  shellHook = ''
    export TMPDIR=/tmp TMP=/tmp TEMP=/tmp TEMPDIR=/tmp
  '';
}
