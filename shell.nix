# Development environment for goshot. Enter with `nix-shell`.
{ pkgs ? import <nixpkgs> { } }:

let
  # Libraries Gio links against or dlopens at runtime.
  guiLibs = with pkgs; [
    wayland
    libxkbcommon
    libGL
    vulkan-loader
    libx11
    libxcursor
    libxfixes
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
    vulkan-headers
    libffi

    # Runtime tools goshot shells out to.
    ffmpeg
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
}
