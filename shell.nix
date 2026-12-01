# `nix-shell` entry point; the environment lives in packaging/nix/shell.nix.
# With flakes, use `nix develop` instead.
{ pkgs ? import <nixpkgs> { } }:
import ./packaging/nix/shell.nix { inherit pkgs; }
