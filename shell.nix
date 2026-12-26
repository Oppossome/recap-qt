# Development shell for Recap.
#   nix-shell            # enter the shell
#   nix-shell --run 'cargo run'
# The build inputs and environment are shared with the package (nix/deps.nix).
{
  pkgs ? import <nixpkgs> { },
}:

let
  deps = pkgs.callPackage ./nix/deps.nix { };
in
pkgs.mkShell (
  deps.env
  // {
    name = "recap-dev";

    # Debug C++ (cxx-qt, moc) is built without -O; fortify would warn on every file.
    hardeningDisable = [ "fortify" ];

    nativeBuildInputs =
      deps.nativeBuildInputs
      ++ (with pkgs; [
        # Rust toolchain
        cargo
        rustc
        rustfmt
        clippy
        rust-analyzer
        # Linker for RUSTFLAGS below (the nixpkgs build is wrapped, so RUNPATH is kept)
        mold
        # Compiler cache for CXX below
        ccache
        # X11 checks: the x11_live tests and --grab on the xcb platform (CI › X11)
        xvfb-run
      ]);

    # cxx-qt otherwise picks gold, which links each Qt binary in ~5.6 s against mold's ~0.8 s.
    # cxx-qt leaves the linker alone when RUSTFLAGS already sets -fuse-ld.
    RUSTFLAGS = "-C link-arg=-fuse-ld=mold";

    # Plus ffmpeg on PATH, as the package's wrapper adds it.
    buildInputs = deps.buildInputs ++ [ deps.ffmpeg ];

    # Tesseract language data
    TESSDATA_PREFIX = deps.tessdata;

    RUST_BACKTRACE = "1";

    # Qt logs to journald when stderr is not a terminal; keep QML warnings in the output.
    QT_FORCE_STDERR_LOGGING = "1";

    shellHook = ''
      export QMAKE="${deps.qmake}"
      # cxx-qt-build regenerates and recompiles ~100 C++ files on every bridge or QML edit, and
      # almost all of them are unchanged; ccache cuts that step from ~46 s to ~16 s. Set here, not
      # as an attribute, because the cc-wrapper setup hook overwrites CXX.
      export CXX="ccache $CXX"
      # Let `cargo run` find Qt plugins and QML modules without wrapping the binary
      export QT_PLUGIN_PATH="${deps.qtPluginPath}''${QT_PLUGIN_PATH:+:$QT_PLUGIN_PATH}"
      export QML2_IMPORT_PATH="${deps.qmlImportPath}''${QML2_IMPORT_PATH:+:$QML2_IMPORT_PATH}"
      # The same without the desktop's own plugins, which are built against another Qt and
      # can crash a process at quit: the integration tests (tests/tray.rs) start the daemon
      # with only these, as the package's wrapper would.
      export RECAP_OWN_QT_PLUGIN_PATH="${deps.qtPluginPath}"
      export RECAP_OWN_QML2_IMPORT_PATH="${deps.qmlImportPath}"
    '';
  }
)
