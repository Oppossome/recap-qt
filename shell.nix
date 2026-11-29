# Development environment for goshot. Enter with `nix-shell`.
{ pkgs ? import <nixpkgs> { } }:

let
  # GTK4 stack the gotk4 bindings link against, plus gtk4-layer-shell for
  # Wayland overlay and popup placement.
  guiLibs = with pkgs; [
    gtk4
    gtk4-layer-shell
    glib
    cairo
    pango
    graphene
    gdk-pixbuf
    gobject-introspection
    wayland
    libx11
    libxcb
  ];
in
pkgs.mkShell {
  nativeBuildInputs = with pkgs; [
    go
    gopls
    pkg-config
    git
  ];

  buildInputs = guiLibs ++ (with pkgs; [
    libffi

    # Runtime tools goshot shells out to.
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

  # nix-shell points TMPDIR at a per-shell /tmp/nix-shell-* dir that it deletes
  # on exit. Tools that capture this env (e.g. the VS Code Nix Env Selector)
  # outlive the shell and keep the dead path, breaking `go` ("creating work
  # dir"). Use the system temp dir instead.
  shellHook = ''
    export TMPDIR=/tmp TMP=/tmp TEMP=/tmp TEMPDIR=/tmp
  '';
}
