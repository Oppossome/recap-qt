{
  description = "Recap: screenshots, screen recording and annotation for Linux";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs =
    { self, nixpkgs }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
      ];
      forAll = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
    in
    {
      packages = forAll (pkgs: {
        default = pkgs.callPackage ./nix/package.nix { };
      });

      apps = forAll (pkgs: {
        default = {
          type = "app";
          program = "${self.packages.${pkgs.stdenv.hostPlatform.system}.default}/bin/recap";
        };
      });

      # `pkgs.recap`, built with the nixpkgs the overlay is applied to.
      overlays.default = final: _prev: {
        recap = final.callPackage ./nix/package.nix { };
      };

      # `programs.recap.enable = true;` (README › Installing › In your own flake).
      nixosModules.default = import ./nix/nixos-module.nix { inherit self; };
      homeManagerModules.default = import ./nix/home-module.nix { inherit self; };
      # The same module under the other name flakes use for it.
      homeModules = self.homeManagerModules;

      devShells = forAll (pkgs: {
        default = import ./shell.nix { inherit pkgs; };
      });
    };
}
