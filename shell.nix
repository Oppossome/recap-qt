# Development shell for Recap.
#   nix-shell            # enter the shell
#   nix-shell --run 'cargo run'
{ pkgs ? import <nixpkgs> { } }:

let
  qt = pkgs.qt6;
in
pkgs.mkShell {
  name = "recap-dev";

  nativeBuildInputs = with pkgs; [
    # Rust toolchain
    cargo
    rustc
    rustfmt
    clippy
    rust-analyzer

    # Build tooling for native deps (cxx-qt, bindgen, ffmpeg bindings)
    pkg-config
    cmake
    clang
    qt.wrapQtAppsHook
  ];

  buildInputs = with pkgs; [
    # UI: Qt 6 (Widgets/QML) + Wayland platform plugin
    qt.qtbase
    qt.qtdeclarative
    qt.qtwayland
    qt.qtsvg

    # Screen capture (xdg-desktop-portal ScreenCast/Screenshot over D-Bus, PipeWire streams)
    dbus
    pipewire
    wayland
    libxkbcommon

    # Recording, trimming, GIF export
    ffmpeg

    # OCR ("Grab text")
    tesseract
    leptonica
  ];

  # bindgen needs libclang
  LIBCLANG_PATH = "${pkgs.llvmPackages.libclang.lib}/lib";

  # cxx-qt locates Qt through qmake
  QMAKE = "${qt.qtbase}/bin/qmake";

  # Tesseract language data
  TESSDATA_PREFIX = "${pkgs.tesseract}/share/tessdata";

  RUST_BACKTRACE = "1";

  shellHook = ''
    # Let `cargo run` find Qt plugins and QML modules without wrapping the binary
    export QT_PLUGIN_PATH="${qt.qtbase}/${qt.qtbase.qtPluginPrefix}:${qt.qtwayland}/${qt.qtbase.qtPluginPrefix}:${qt.qtsvg}/${qt.qtbase.qtPluginPrefix}''${QT_PLUGIN_PATH:+:$QT_PLUGIN_PATH}"
    export QML2_IMPORT_PATH="${qt.qtdeclarative}/${qt.qtbase.qtQmlPrefix}''${QML2_IMPORT_PATH:+:$QML2_IMPORT_PATH}"
  '';
}
