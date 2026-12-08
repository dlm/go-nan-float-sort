{
  description = "NaN handling in slices.Sort: measurements";

  inputs = {
    nixpkgs.url = "github:nixos/nixpkgs?ref=nixos-26.05";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs =
    {
      nixpkgs,
      flake-utils,
      ...
    }:
    flake-utils.lib.eachDefaultSystem (
      system:
      let
        pkgs = nixpkgs.legacyPackages.${system};
        # nixpkgs doesn't package benchstat, so build it from golang.org/x/perf.
        benchstat = pkgs.buildGoModule {
          pname = "benchstat";
          version = "0-unstable-2026-10-09";
          src = pkgs.fetchFromGitHub {
            owner = "golang";
            repo = "perf";
            rev = "be2c69fb417e05de5fec05c732911f4c5f172606";
            hash = "sha256-Ura+yZPbWLQDB/R+OTSrUpKZtEjDvpitdpabKgDSm2M=";
          };
          vendorHash = "sha256-caW4rox/r2eq0HxACaAsuDLAeGIKUiLgKtJol8OXzDE=";
          subPackages = [ "cmd/benchstat" ];
        };
      in
      {
        devShells.default = pkgs.mkShell {
          packages = with pkgs; [
            benchstat
            git
            go
            golangci-lint
            gopls
            gotools
            just
            nixfmt
          ];
        };
      }
    );
}
