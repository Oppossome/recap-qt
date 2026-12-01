# recap-qt, packaged in nixpkgs style (callPackage) so it can be upstreamed.
{
  lib,
  buildGoModule,
  pkg-config,
  qt6,
  kdePackages,
  wayland,
  libx11,
  libxcb,
  ffmpeg-full,
  gst_all_1,
  pipewire,
  tesseract,
  wl-clipboard,
  xclip,
  version ? "dev",
}:

let
  root = ../..;

  # GStreamer elements used for Wayland recording: pipewiresrc (from
  # pipewire), videoconvert (base), x264enc (ugly) and their dependencies.
  gstPlugins = (with gst_all_1; [
    gstreamer
    gst-plugins-base
    gst-plugins-good
    gst-plugins-bad
    gst-plugins-ugly
  ]) ++ [ pipewire ];

  # Programs recap-qt runs: recording, OCR and the clipboard.
  runtimeTools = [
    ffmpeg-full # the default ffmpeg lacks x11grab (no libxcb)
    gst_all_1.gstreamer # gst-launch-1.0, gst-inspect-1.0
    tesseract
    wl-clipboard
    xclip
  ];
in
buildGoModule {
  pname = "recap-qt";
  inherit version;

  src = lib.fileset.toSource {
    inherit root;
    fileset = lib.fileset.unions [
      (root + "/go.mod")
      (root + "/go.sum")
      (root + "/cmd")
      (root + "/internal")
      (root + "/packaging/linux")
      (root + "/packaging/icons")
    ];
  };

  vendorHash = "sha256-beaTp9DSttigXKWJI+33NdxhqIBOh1iO9RpOzb9YX+w=";
  # Vendoring only downloads modules; the Qt wrap hook fails without qtbase.
  overrideModAttrs = old: {
    nativeBuildInputs = lib.remove qt6.wrapQtAppsHook old.nativeBuildInputs;
  };

  subPackages = [ "cmd/recap-qt" ];

  ldflags = [
    "-s"
    "-w"
    "-X main.version=${version}"
  ];

  nativeBuildInputs = [
    pkg-config
    qt6.wrapQtAppsHook
  ];

  buildInputs = [
    qt6.qtbase
    qt6.qtwayland
    kdePackages.layer-shell-qt
    wayland
    libx11
    libxcb
  ];

  # Tests need a Qt platform plugin but no display.
  preCheck = ''
    export QT_QPA_PLATFORM=offscreen
  '';

  # stage.sh lays out the desktop file, metainfo and icons, as for the
  # other Linux packages.
  postInstall = ''
    bash packaging/linux/stage.sh $out/bin/recap-qt $out/bin/recap-qt
    cp -r dist/stage/usr/share $out/
  '';

  # wrapQtAppsHook adds the Qt plugin paths (wayland, layer-shell). The
  # runtime tools go on PATH, and autostart entries name "recap-qt" rather
  # than this store path, so they keep working after upgrades.
  preFixup = ''
    qtWrapperArgs+=(
      --prefix PATH : ${lib.makeBinPath runtimeTools}
      --prefix GST_PLUGIN_SYSTEM_PATH_1_0 : ${lib.makeSearchPathOutput "lib" "lib/gstreamer-1.0" gstPlugins}
      --set RECAP_QT_EXEC recap-qt
    )
  '';

  # The dev shell (shell.nix) reuses these.
  passthru = { inherit gstPlugins runtimeTools; };

  meta = {
    description = "Screenshot and screen recording tool with annotation, OCR and a tray daemon";
    homepage = "https://github.com/Oppossome/recap-qt";
    license = lib.licenses.mit;
    mainProgram = "recap-qt";
    platforms = lib.platforms.linux;
  };
}
