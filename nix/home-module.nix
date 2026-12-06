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
  toml = pkgs.formats.toml { };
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

    settings = lib.mkOption {
      inherit (toml) type;
      default = { };
      example = lib.literalExpression ''
        {
          files.screenshots_dir = "~/Pictures/Screenshots";
          shortcuts.screenshot = "Super+Shift+S";
          recording.fps = 60;
        }
      '';
      description = ''
        Recap settings, keyed like {file}`~/.config/recap/settings.toml`. Written to
        {file}`~/.config/recap/managed.toml`, so Recap keeps writing its own
        {file}`settings.toml`. These win over it and over NixOS's `programs.recap.settings`,
        and are locked in Recap's Settings window; your own value comes back when a key is
        removed here. Recap reads them when it starts (`recap quit`, then run it again).
      '';
    };
  };

  config = lib.mkIf cfg.enable {
    home.packages = [ cfg.package ];

    xdg.configFile."recap/managed.toml" = lib.mkIf (cfg.settings != { }) {
      source = toml.generate "recap-managed.toml" cfg.settings;
    };

    # org.recap.Recap in ~/.local/share/dbus-1/services: a second `recap` reaches the
    # running daemon by D-Bus activation.
    dbus.packages = [ cfg.package ];
  };
}
