# NixOS module: `programs.recap` (architecture §04 › Packaging › Nix). flake.nix passes
# `self` so the default package is this flake's own build.
{ self }:
{
  config,
  lib,
  pkgs,
  ...
}:

let
  cfg = config.programs.recap;
in
{
  options.programs.recap = {
    enable = lib.mkEnableOption "Recap, the screenshot, screen recording and annotation tool";

    package = lib.mkOption {
      type = lib.types.package;
      default = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
      defaultText = lib.literalExpression "recap.packages.\${pkgs.stdenv.hostPlatform.system}.default";
      description = "The Recap package to install.";
    };
  };

  config = lib.mkIf cfg.enable {
    environment.systemPackages = [ cfg.package ];

    # org.recap.Recap: a second `recap` (a shortcut, the tray, a launcher) reaches the
    # running daemon by D-Bus activation.
    services.dbus.packages = [ cfg.package ];

    # Capture goes through xdg-desktop-portal and PipeWire. Not switched on here: the portal
    # backend depends on the desktop (its module usually sets both up), and NixOS refuses a
    # portal without one.
    warnings =
      lib.optional (!config.xdg.portal.enable) ''
        programs.recap: xdg.portal.enable is off, so Recap cannot capture the screen. Enable it
        with the backend for your desktop in xdg.portal.extraPortals (KDE and GNOME set this up).
      ''
      ++ lib.optional (!config.services.pipewire.enable) ''
        programs.recap: services.pipewire.enable is off; screen recording needs PipeWire.
      '';
  };
}
