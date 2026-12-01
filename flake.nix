{
  description = "recap-qt: screenshot and screen recording tool for Wayland, X11 and Windows";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs =
    { self, nixpkgs }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
      ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
      version = "0-unstable-${builtins.substring 0 8 (self.lastModifiedDate or "19700101")}";
      recapFor = pkgs: pkgs.callPackage ./packaging/nix/package.nix { inherit version; };
    in
    {
      overlays.default = final: _prev: { recap-qt = recapFor final; };

      packages = forAllSystems (pkgs: rec {
        recap-qt = recapFor pkgs;
        default = recap-qt;
      });

      apps = forAllSystems (pkgs: {
        default = {
          type = "app";
          program = nixpkgs.lib.getExe (recapFor pkgs);
          meta.description = "Run recap-qt";
        };
      });

      devShells = forAllSystems (pkgs: {
        default = import ./packaging/nix/shell.nix { inherit pkgs; };
      });

      checks = forAllSystems (pkgs: {
        recap-qt = recapFor pkgs;
      });
    };
}
