# Development environment for recap-qt. Enter with `nix develop` (flake) or
# `nix-shell` (the root shell.nix imports this file).
{ pkgs ? import <nixpkgs> { } }:

let
  # The package defines the libraries and runtime tools; evaluating it here
  # does not build it.
  recap-qt = pkgs.callPackage ./package.nix { };

  # Qt 6 for the miqt bindings, layer-shell-qt for Wayland placement, and the
  # Wayland/X11 libraries.
  guiLibs = recap-qt.buildInputs;

  # Qt finds its platform plugins (wayland, xcb, offscreen) through these.
  # nixpkgs normally wraps Qt programs to set them; `go run` binaries are not
  # wrapped.
  qtPluginPath = pkgs.lib.makeSearchPath pkgs.qt6.qtbase.qtPluginPrefix guiLibs;
in
pkgs.mkShell {
  nativeBuildInputs = with pkgs; [
    go
    gopls
    pkg-config
    git
  ];

  # Runtime tools recap-qt shells out to, and the GStreamer plugins for
  # Wayland recording (ScreenCast portal -> PipeWire -> GStreamer).
  buildInputs = guiLibs ++ recap-qt.runtimeTools ++ recap-qt.gstPlugins;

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
