This folder bundles everything around Nix and NixOS.

We use Nix to ship a satellite packages and its updates.
Nix is a package manager that can be used on most Linux distributions.

NixOS integrates tightly with Nix and offers completely repeatable builds, and is used to build satellite host images.

`nixpkg` contains all files relevant for building satellite and Doris Nix packages.

`nixos` contains all files relevant for building the satellite host images. It depends on the package from `nixpkg`.
