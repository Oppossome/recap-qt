# Home Manager module: `programs.recap` (architecture §04 › Packaging › Nix). flake.nix
# passes `self` so the default package is this flake's own build. Autostart is left to
# Settings › General › Launch Recap at login, which writes its own entry for the `recap` on PATH.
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
    home.packages = [ cfg.package ];

    # org.recap.Recap in ~/.local/share/dbus-1/services: a second `recap` reaches the
    # running daemon by D-Bus activation.
    dbus.packages = [ cfg.package ];
  };
}
