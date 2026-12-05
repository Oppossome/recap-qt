# Development shell for Recap.
#   nix-shell            # enter the shell
#   nix-shell --run 'cargo run'
{ pkgs ? import <nixpkgs> { } }:

let
  qt = pkgs.qt6;
  # qmake from qtbase only knows qtbase. cxx-qt-build asks qmake where every module
  # lives, so point it at one merged tree with all the modules we link.
  qtEnv = qt.env "recap-qt-${qt.qtbase.version}" [
    qt.qtdeclarative
    qt.qtwayland
    qt.qtsvg
    qt.qtmultimedia
  ];
in
pkgs.mkShell {
  name = "recap-dev";

  # Debug C++ (cxx-qt, moc) is built without -O; fortify would warn on every file.
  hardeningDisable = [ "fortify" ];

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

    # Trimmer preview and hover playback (Qt Multimedia, FFmpeg backend)
    qt.qtmultimedia

    # Quick access, History, pinned images: wlr-layer-shell surfaces (KWin, Sway, Hyprland)
    kdePackages.layer-shell-qt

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

  # Tesseract language data
  TESSDATA_PREFIX = "${pkgs.tesseract}/share/tessdata";

  # build.rs links LayerShellQt when these are set (optional outside this shell)
  LAYER_SHELL_QT_INCLUDE = "${pkgs.kdePackages.layer-shell-qt.dev}/include";
  LAYER_SHELL_QT_LIB = "${pkgs.kdePackages.layer-shell-qt}/lib";

  RUST_BACKTRACE = "1";

  # Qt logs to journald when stderr is not a terminal; keep QML warnings in the output.
  QT_FORCE_STDERR_LOGGING = "1";

  shellHook = ''
    # cxx-qt locates Qt through qmake. Set here because the Qt setup hook overwrites
    # QMAKE with qtbase's own qmake.
    export QMAKE="${qtEnv}/bin/qmake"
    # Let `cargo run` find Qt plugins and QML modules without wrapping the binary
    export QT_PLUGIN_PATH="${qt.qtbase}/${qt.qtbase.qtPluginPrefix}:${qt.qtwayland}/${qt.qtbase.qtPluginPrefix}:${qt.qtsvg}/${qt.qtbase.qtPluginPrefix}:${pkgs.kdePackages.layer-shell-qt}/${qt.qtbase.qtPluginPrefix}:${qt.qtmultimedia}/${qt.qtbase.qtPluginPrefix}''${QT_PLUGIN_PATH:+:$QT_PLUGIN_PATH}"
    export QML2_IMPORT_PATH="${qt.qtdeclarative}/${qt.qtbase.qtQmlPrefix}:${qt.qtmultimedia}/${qt.qtbase.qtQmlPrefix}''${QML2_IMPORT_PATH:+:$QML2_IMPORT_PATH}"
  '';
}
