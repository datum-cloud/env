{
  description = "datumctl-env: the env plugin for datumctl";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/master";

  outputs =
    { self, nixpkgs }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
        "x86_64-darwin"
        "aarch64-darwin"
      ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
    in
    {
      packages = forAllSystems (pkgs: {
        default = pkgs.buildGoModule {
          pname = "datumctl-env";
          version = "dev";
          src = ./.;
          # Hash of the vendored Go modules. Update it when go.mod or go.sum
          # change: build once with lib.fakeHash and copy the hash from the error.
          vendorHash = "sha256-uDHIu3nFax33KLpEJQlDmwy8LMFzriBG7dq0VZD82HQ=";
          subPackages = [ "cmd/datumctl-env" ];
          # Match the release build, which goreleaser makes with CGO_ENABLED=0.
          env.CGO_ENABLED = 0;
          # test/plugin needs envtest binaries, which CI installs with setup-envtest.
          doCheck = false;
          meta = {
            description = "The env plugin for datumctl";
            license = pkgs.lib.licenses.asl20;
            mainProgram = "datumctl-env";
          };
        };
      });

      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          packages = [
            pkgs.go
            pkgs.golangci-lint
            pkgs.goreleaser
            pkgs.go-task
          ];
          # Use the toolchain from nixpkgs and never download another one.
          # go.mod's toolchain line may name a newer patch release than
          # nixpkgs has; Go builds with the local one as long as it meets the
          # go directive. buildGoModule sets the same for `nix build`.
          env.GOTOOLCHAIN = "local";
        };
      });
    };
}
