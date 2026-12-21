{
  description = "rex-workspaces: a Rex session per repository, and in it a tab per Git worktree";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";

  outputs =
    { self, nixpkgs }:
    let
      systems = [ "aarch64-darwin" "x86_64-darwin" "aarch64-linux" "x86_64-linux" ];
      forAll = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
      # The last release, which tagpr keeps in VERSION. Between releases the
      # revision tells builds apart, and a running watcher of another
      # revision is replaced by the next action
      version = nixpkgs.lib.trim (builtins.readFile ./VERSION);
      revision = self.shortRev or self.dirtyShortRev or "unknown";
    in
    {
      packages = forAll (pkgs: rec {
        rex-workspaces = pkgs.buildGoModule {
          pname = "rex-workspaces";
          version = "${version}-${revision}";
          src = self;
          vendorHash = null;
          env.CGO_ENABLED = 0;
          ldflags = [ "-s" "-w" "-X main.Version=v${version}" "-X main.Revision=${revision}" ];
          # CI runs the tests, which need git and a Rex-less environment
          doCheck = false;
          # The plugin, for Rex to load: lua/ goes on package.path. And the
          # skill for agents, in skills/<name>/
          postInstall = ''
            mkdir -p $out/share/rex-workspaces
            cp -r ${self}/lua ${self}/skills $out/share/rex-workspaces/
          '';
          meta = {
            description = "A Rex session per repository, and in it a tab per Git worktree";
            homepage = "https://github.com/babarot/rex-workspaces";
            mainProgram = "rex-workspaces";
          };
        };
        default = rex-workspaces;
      });
    };
}
