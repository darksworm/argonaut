{
  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-26.05";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs =
    {
      self,
      flake-utils,
      nixpkgs,
      ...
    }:
    flake-utils.lib.eachDefaultSystem (
      system:
      let
        pkgs = nixpkgs.legacyPackages.${system};
      in
      {
        env.CGO_ENABLED = 0;
        packages.default = pkgs.buildGo127Module {
          pname = "argonaut";
          name = "argonaut";
          meta = with pkgs.lib; {
            description = "Keyboard-first terminal UI for Argo CD";
            homepage = "https://github.com/darksworm/argonaut";
            license = licenses.gpl3Only;
            maintainers = [
              maintainers.okwilkins
              "darksworm"
            ];
            mainProgram = "argonaut";
          };
          src = ./.;
          vendorHash = "sha256-vy/7tU3yUy+Sl/+BgheIXV1wjMbL3ksqCie62XcPly8=";
          proxyVendor = true;
          subPackages = [ "cmd/app" ];
          ldflags = [
            "-s"
            "-w"
            "-X main.commit=${self.rev or "dev"}"
            "-X main.buildDate=1970-01-01T00:00:00Z"
          ];

          # Skip tests as Nix has limited network access
          checkFlags = [
            "-skip=TestLoadPool|TestNewHTTP"
          ];
          # The rollback diff tests run `git diff --no-index`; the build sandbox has no git.
          nativeCheckInputs = [ pkgs.gitMinimal ];
          nativeBuildInputs = [ pkgs.makeWrapper ];
          # delta formats diffs. --suffix keeps a delta the user installed first on PATH.
          postInstall = ''
            mv $out/bin/app $out/bin/argonaut
            wrapProgram $out/bin/argonaut --suffix PATH : ${pkgs.lib.makeBinPath [ pkgs.delta ]}
          '';
        };

        apps.default = {
          type = "app";
          program = "${self.packages.${system}.default}/bin/argonaut";
        };
        devShells.default = pkgs.mkShell {
          inputsFrom = [ self.packages.${system}.default ];
          packages = with pkgs; [
            self.packages.${system}.default
            argocd
            delta
            go_1_27
            gopls
            gotools
            golangci-lint
            watchexec
          ];
          shellHook = ''
            echo "Argonaut development environment"
            echo "Go version: $(go version)"
          '';
        };
        checks = {
          build = self.packages.${system}.default;
          format = pkgs.runCommand "check-format" { } ''
            ${pkgs.nixpkgs-fmt}/bin/nixpkgs-fmt --check ${./.}
            touch $out
          '';
        };
      }
    );
}
