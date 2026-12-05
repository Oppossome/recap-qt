# What building Recap needs, shared by the package (nix/package.nix) and the dev shell
# (shell.nix) so the two cannot drift (architecture §04 › Packaging).
{
  qt6,
  kdePackages,
  llvmPackages,
  pkg-config,
  cmake,
  clang,
  dbus,
  pipewire,
  wayland,
  libxkbcommon,
  ffmpeg,
  tesseract,
  leptonica,
}:

let
  qt = qt6;
in
rec {
  # qmake from qtbase only knows qtbase. cxx-qt-build asks qmake where every module lives,
  # so point it at one merged tree with all the modules we link.
  qtEnv = qt.env "recap-qt-${qt.qtbase.version}" [
    qt.qtdeclarative
    qt.qtwayland
    qt.qtsvg
    qt.qtmultimedia
  ];

  nativeBuildInputs = [
    pkg-config
    cmake
    clang
    qt.wrapQtAppsHook
  ];

  buildInputs = [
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
    # OCR ("Grab text")
    tesseract
    leptonica
  ];

  # Recording, trimming and GIF export run the ffmpeg CLI.
  inherit ffmpeg;
  # All of nixpkgs' Tesseract language data.
  tessdata = "${tesseract}/share/tessdata";

  env = {
    # bindgen (PipeWire bindings) needs libclang
    LIBCLANG_PATH = "${llvmPackages.libclang.lib}/lib";
    # build.rs links LayerShellQt when these are set
    LAYER_SHELL_QT_INCLUDE = "${kdePackages.layer-shell-qt.dev}/include";
    LAYER_SHELL_QT_LIB = "${kdePackages.layer-shell-qt}/lib";
  };

  # cxx-qt locates Qt through qmake. Exported in a hook because Qt's setup hook overwrites
  # QMAKE with qtbase's own qmake.
  qmake = "${qtEnv}/bin/qmake";

  # For `cargo run` from the dev shell: the plugins and QML modules wrapQtAppsHook would add.
  qtPluginPath = builtins.concatStringsSep ":" (
    map (p: "${p}/${qt.qtbase.qtPluginPrefix}") [
      qt.qtbase
      qt.qtwayland
      qt.qtsvg
      kdePackages.layer-shell-qt
      qt.qtmultimedia
    ]
  );
  qmlImportPath = builtins.concatStringsSep ":" (
    map (p: "${p}/${qt.qtbase.qtQmlPrefix}") [
      qt.qtdeclarative
      qt.qtmultimedia
    ]
  );
}
