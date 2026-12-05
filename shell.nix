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
      ]);

    # Plus ffmpeg on PATH, as the package's wrapper adds it.
    buildInputs = deps.buildInputs ++ [ deps.ffmpeg ];

    # Tesseract language data
    TESSDATA_PREFIX = deps.tessdata;

    RUST_BACKTRACE = "1";

    # Qt logs to journald when stderr is not a terminal; keep QML warnings in the output.
    QT_FORCE_STDERR_LOGGING = "1";

    shellHook = ''
      export QMAKE="${deps.qmake}"
      # Let `cargo run` find Qt plugins and QML modules without wrapping the binary
      export QT_PLUGIN_PATH="${deps.qtPluginPath}''${QT_PLUGIN_PATH:+:$QT_PLUGIN_PATH}"
      export QML2_IMPORT_PATH="${deps.qmlImportPath}''${QML2_IMPORT_PATH:+:$QML2_IMPORT_PATH}"
    '';
  }
)
