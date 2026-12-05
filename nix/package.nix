# Recap as one derivation, written for callPackage (architecture §04 › Packaging › Nix).
# default.nix and flake.nix wrap it; shell.nix shares its inputs through deps.nix.
{
  lib,
  callPackage,
  rustPlatform,
  dbus,
  ffmpeg,
  deps ? callPackage ./deps.nix { inherit ffmpeg; },
}:

let
  cargoToml = lib.importTOML ../Cargo.toml;
  root = ../.;
in
rustPlatform.buildRustPackage (
  deps.env
  // {
    pname = "recap";
    inherit (cargoToml.workspace.package) version;

    # Only what the build reads: editing docs does not rebuild.
    src = lib.fileset.toSource {
      inherit root;
      fileset = lib.fileset.unions [
        ../Cargo.toml
        ../Cargo.lock
        ../crates
        ../assets
        ../packaging
      ];
    };

    # No git dependencies, so no output hashes to keep up to date.
    cargoLock.lockFile = ../Cargo.lock;
    cargoBuildFlags = [
      "-p"
      "recap"
    ];
    cargoTestFlags = [ "--workspace" ];

    inherit (deps) nativeBuildInputs buildInputs;
    nativeCheckInputs = [
      dbus
      deps.ffmpeg
    ];

    preConfigure = ''
      export QMAKE=${deps.qmake}
    '';

    # The integration tests start their own private dbus-daemon and scratch HOME, which fits
    # the build sandbox. Live tests stay #[ignore].
    preCheck = ''
      export QT_QPA_PLATFORM=offscreen
      export QT_QUICK_BACKEND=software
      export HOME=$(mktemp -d)
      export XDG_RUNTIME_DIR=$(mktemp -d)
    '';

    postInstall = ''
      install -Dm644 packaging/org.recap.Recap.desktop -t $out/share/applications
      install -Dm644 packaging/org.recap.Recap.Settings.desktop -t $out/share/applications
      install -Dm644 packaging/org.recap.Recap.metainfo.xml -t $out/share/metainfo
      install -Dm644 packaging/org.recap.Recap.svg -t $out/share/icons/hicolor/scalable/apps
      install -Dm644 packaging/org.recap.Recap.service.in \
        $out/share/dbus-1/services/org.recap.Recap.service
      substituteInPlace $out/share/dbus-1/services/org.recap.Recap.service \
        --replace-fail '@bindir@' "$out/bin"
    '';

    qtWrapperArgs = [
      # ffmpeg and ffprobe without RECAP_FFMPEG. swaymsg and hyprctl are not added: they must
      # match the running compositor, so they come from the session's PATH.
      "--prefix PATH : ${lib.makeBinPath [ deps.ffmpeg ]}"
      "--set-default TESSDATA_PREFIX ${deps.tessdata}"
      # What autostart and compositor bindings run: the wrapper, found on PATH at login,
      # rather than the unwrapped binary in a store path a later update removes.
      "--set-default RECAP_EXEC recap"
    ];

    meta = {
      description = "Screenshot, screen recording and annotation tool for Linux";
      homepage = "https://github.com/Oppossome/recap-qt";
      license = lib.licenses.mit;
      mainProgram = "recap";
      platforms = lib.platforms.linux;
    };
  }
)
