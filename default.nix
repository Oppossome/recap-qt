# `nix-build` entry point: builds recap-qt with the channel's nixpkgs.
# With flakes, use `nix build` instead.
{ pkgs ? import <nixpkgs> { } }:
pkgs.callPackage ./packaging/nix/package.nix { }
