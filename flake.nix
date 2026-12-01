{
  description = "Armadarr - Media management stack";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    git-hooks = {
      url = "github:cachix/git-hooks.nix";
      inputs.nixpkgs.follows = "nixpkgs";
    };
  };

  outputs = {
    self,
    nixpkgs,
    git-hooks,
  }: let
    supportedSystems = ["x86_64-linux" "aarch64-linux" "aarch64-darwin"];
    forAllSystems = nixpkgs.lib.genAttrs supportedSystems;
    pkgsFor = system: import nixpkgs {inherit system;};

    # JS tooling runs from app/frontend/node_modules so hooks use the versions
    # pinned in its package.json.
    gitHooksFor = system:
      git-hooks.lib.${system}.run {
        src = ./.;
        hooks = {
          commit-msg = {
            enable = true;
            name = "commit-msg";
            entry = "app/frontend/node_modules/.bin/devkit commit-msg";
            stages = ["commit-msg"];
          };
          alejandra = {
            enable = true;
            settings.verbosity = "quiet";
          };
          lockfile = {
            enable = true;
            name = "Check lockfile";
            entry = "pnpm --dir app/frontend install --frozen-lockfile --silent";
            pass_filenames = false;
            always_run = true;
          };
          vp-staged = {
            enable = true;
            name = "vp staged";
            entry = "pnpm --dir app/frontend exec vp staged";
            pass_filenames = false;
            always_run = true;
          };
          # vp staged formats app/frontend only; this formats the rest of the repository.
          oxfmt = {
            enable = true;
            name = "oxfmt";
            entry = "app/frontend/node_modules/.bin/oxfmt -c app/frontend/node_modules/@antoine-bouteiller/devkit/dist/fmt.json";
            files = "\\.(md|ya?ml|json5?)$";
            excludes = ["^app/frontend/" "^vendor/"];
            # The built-in oxfmt hook limits itself to JavaScript and TypeScript.
            types_or = [];
          };
          svelte-check = {
            enable = true;
            name = "svelte-check";
            entry = "pnpm --dir app/frontend run check:svelte";
            files = "^app/frontend/.*\\.(ts|svelte)$";
            pass_filenames = false;
          };
          golangci-lint = {
            enable = true;
            name = "golangci-lint";
            entry = "golangci-lint run --fix";
            files = "(\\.go|^go\\.(mod|sum))$";
            pass_filenames = false;
          };
          buf = {
            enable = true;
            name = "buf lint and generate";
            entry = "sh -c 'buf lint && buf generate'";
            files = "^(proto/|buf\\.)";
            pass_filenames = false;
          };
          knip = {
            enable = true;
            name = "knip";
            entry = "pnpm --dir app/frontend knip";
            pass_filenames = false;
            always_run = true;
          };
          knip-production = {
            enable = true;
            name = "knip (production)";
            entry = "pnpm --dir app/frontend knip:production";
            pass_filenames = false;
            always_run = true;
          };
        };
      };
  in
    {
      devShells = forAllSystems (system: let
        pkgs = pkgsFor system;
        gitHooks = gitHooksFor system;
      in {
        default = pkgs.mkShell {
          packages = [pkgs.go pkgs.golangci-lint pkgs.buf pkgs.nodejs pkgs.pnpm pkgs.just pkgs.alejandra pkgs.postgresql pkgs.sqlc] ++ gitHooks.enabledPackages;
          inherit (gitHooks) shellHook;
          # Storybook tests drive this Chromium; app/frontend/package.json pins playwright to playwright-driver's version.
          PLAYWRIGHT_BROWSERS_PATH = pkgs.playwright-driver.browsers-chromium;
          PLAYWRIGHT_SKIP_VALIDATE_HOST_REQUIREMENTS = "true";
        };
      });

      checks = forAllSystems (system: let
        deployment = nixpkgs.lib.nixosSystem {
          system = "x86_64-linux";
          modules = [
            self.nixosModules.default
            {
              services.armadarr = {
                enable = true;
                admin.host = "armadarr.home";
                secrets.encryptionKeyFile = "/run/secrets/armadarr-encryption-key";
                public = {
                  address = "127.0.0.1:3001";
                  access = {
                    teamDomain = "https://example.cloudflareaccess.com";
                    audience = "armadarr-app";
                  };
                };
              };
            }
          ];
        };
        inherit (deployment.config.systemd.sockets.armadarr) listenStreams socketConfig;
        inherit (deployment.config.systemd.services.armadarr) environment;
      in {
        armadarr-nixos-auth = assert listenStreams == ["/run/armadarr-private.sock"];
        assert socketConfig.SocketUser == "root";
        assert socketConfig.SocketGroup == "caddy";
        assert socketConfig.SocketMode == "0660";
        assert socketConfig.FileDescriptorName == "private";
        assert !(environment ? ARMADARR_ADMIN_LOGINS);
        assert !(environment ? ARMADARR_TAILSCALE_SOCKET);
        assert environment.ARMADARR_ADMIN_HOST == "armadarr.home";
        assert environment.ARMADARR_PUBLIC_LISTEN == "127.0.0.1:3001";
        assert environment.ARMADARR_ACCESS_TEAM_DOMAIN == "https://example.cloudflareaccess.com";
        assert environment.ARMADARR_ACCESS_AUD == "armadarr-app";
        assert !(environment ? ARMADARR_DEV_LISTEN);
          (pkgsFor system).writeText "armadarr-nixos-auth" "ok";
      });

      packages = forAllSystems (system: let
        pkgs = pkgsFor system;
        inherit (pkgs) lib;

        pnpmLock = pkgs.callPackage ./nix/pnpm-lock.nix {} ./app/frontend/pnpm-lock.yaml;

        web = pkgs.stdenvNoCC.mkDerivation {
          pname = "armadarr-web";
          version = "unstable";

          src = lib.fileset.toSource {
            root = ./app/frontend;
            fileset = lib.fileset.unions [
              ./app/frontend/package.json
              ./app/frontend/pnpm-lock.yaml
              ./app/frontend/pnpm-workspace.yaml
              ./app/frontend/tsconfig.json
              ./app/frontend/vite.config.ts
              ./app/frontend/static
              ./app/frontend/src
            ];
          };

          nativeBuildInputs = [pkgs.nodejs pkgs.pnpm];

          configurePhase = ''
            runHook preConfigure
            export HOME=$TMPDIR
            export pnpm_config_store_dir=$TMPDIR/pnpm-store
            export pnpm_config_pm_on_fail=ignore
            export pnpm_config_trust_lockfile=true
            export pnpm_config_update_notifier=false
            export pnpm_config_reporter=append-only
            cp --no-preserve=mode ${pnpmLock} pnpm-lock.yaml
            pnpm install --offline --frozen-lockfile --ignore-scripts
            patchShebangs node_modules/{*,.*}
            runHook postConfigure
          '';

          buildPhase = ''
            runHook preBuild
            pnpm exec vp build
            runHook postBuild
          '';

          installPhase = ''
            runHook preInstall
            cp -r dist/client "$out"
            runHook postInstall
          '';
        };

        # The client is embedded through app/frontend/embed.go, so the server is one
        # static binary.
        armadarr = pkgs.buildGoModule {
          pname = "armadarr";
          version = "unstable";

          src = lib.fileset.toSource {
            root = ./.;
            fileset = lib.fileset.unions [
              ./go.mod
              ./go.sum
              ./vendor
              (lib.fileset.fileFilter (file: file.hasExt "go") ./app/backend)
              ./app/backend/internal/database/migrations
              ./app/frontend/embed.go
              ./app/frontend/dist/.gitkeep
            ];
          };

          vendorHash = null;
          subPackages = ["app/backend/cmd/armadarr"];
          env.CGO_ENABLED = 0;
          ldflags = ["-s" "-w"];
          # The startup tests run against a disposable cluster started with initdb and pg_ctl.
          nativeCheckInputs = [pkgs.postgresql];

          preBuild = ''
            cp -r ${web} app/frontend/dist/client
          '';

          passthru = {inherit web;};

          # The NixOS module's ExecStart relies on this.
          meta.mainProgram = "armadarr";
        };
      in {
        default = armadarr;
        inherit armadarr web;
      });
    }
    // {
      nixosModules.default = {
        config,
        lib,
        pkgs,
        ...
      }: let
        cfg = config.services.armadarr;
      in {
        options.services.armadarr = {
          enable = lib.mkEnableOption "armadarr media management service";
          package = lib.mkOption {
            type = lib.types.package;
            default = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
            description = "The armadarr package to use.";
          };
          dataDir = lib.mkOption {
            type = lib.types.path;
            default = "/var/lib/armadarr";
            description = "Directory for armadarr data files.";
          };
          admin = {
            host = lib.mkOption {
              type = lib.types.str;
              description = "Hostname Caddy serves Armadarr on, without a scheme or port.";
            };
            socketGroup = lib.mkOption {
              type = lib.types.str;
              default = "caddy";
              description = "Group allowed to open the private socket.";
            };
          };
          public = {
            address = lib.mkOption {
              type = lib.types.nullOr lib.types.str;
              default = null;
              description = "Loopback host and port for cloudflared. Null disables the public surface.";
            };
            access = {
              teamDomain = lib.mkOption {
                type = lib.types.str;
                description = "HTTPS origin of the Cloudflare Access team.";
              };
              audience = lib.mkOption {
                type = lib.types.str;
                description = "Cloudflare Access application audience tag.";
              };
            };
          };
          postgres = {
            host = lib.mkOption {
              type = lib.types.str;
              default = "/run/postgresql";
              description = "Absolute path of the directory containing the PostgreSQL Unix socket.";
            };
            port = lib.mkOption {
              type = lib.types.port;
              default = 5432;
              description = "Port number in the socket file name .s.PGSQL.<port>.";
            };
            database = lib.mkOption {
              type = lib.types.str;
              default = "armadarr";
              description = "Database name.";
            };
            user = lib.mkOption {
              type = lib.types.str;
              default = "armadarr";
              description = "Database role, which must be allowed to run migrations.";
            };
          };
          secrets = {
            postgresPasswordFile = lib.mkOption {
              type = lib.types.nullOr lib.types.str;
              default = null;
              description = "File holding the database role's password. Null for peer authentication.";
            };
            encryptionKeyFile = lib.mkOption {
              type = lib.types.str;
              description = "File holding at least 32 bytes that seal stored credentials. Back it up apart from the database.";
            };
          };
          user = lib.mkOption {
            type = lib.types.str;
            default = "armadarr";
            description = "User account under which Armadarr runs";
          };
          group = lib.mkOption {
            type = lib.types.str;
            default = "armadarr";
            description = "Group under which Armadarr runs";
          };
        };

        config = lib.mkIf cfg.enable {
          users.users = lib.mkIf (cfg.user == "armadarr") {
            armadarr = {
              group = cfg.group;
              home = cfg.dataDir;
              isSystemUser = true;
            };
          };

          users.groups = lib.mkIf (cfg.group == "armadarr") {
            armadarr = {};
          };

          systemd.sockets.armadarr = {
            description = "Armadarr private listener";
            wantedBy = ["sockets.target"];
            listenStreams = ["/run/armadarr-private.sock"];
            socketConfig = {
              SocketUser = "root";
              SocketGroup = cfg.admin.socketGroup;
              SocketMode = "0660";
              FileDescriptorName = "private";
            };
          };

          systemd.services.armadarr = {
            description = "Armadarr media management service";
            # postgresql-setup creates the roles and databases a local PostgreSQL ensures.
            after = ["network.target" "armadarr.socket" "postgresql.service" "postgresql-setup.service"];
            requires = ["armadarr.socket"];
            wantedBy = ["multi-user.target"];

            serviceConfig = {
              ExecStart = "${cfg.package}/bin/armadarr";

              StateDirectory = "armadarr";
              WorkingDirectory = cfg.dataDir;
              UMask = "002";

              User = cfg.user;
              Group = cfg.group;
              Restart = "on-failure";

              CapabilityBoundingSet = "";
              NoNewPrivileges = true;
              PrivateDevices = true;
              ProtectHome = true;
            };

            environment =
              {
                ARMADARR_ADMIN_HOST = cfg.admin.host;
                POSTGRES_HOST = cfg.postgres.host;
                POSTGRES_PORT = toString cfg.postgres.port;
                POSTGRES_DATABASE = cfg.postgres.database;
                POSTGRES_USERNAME = cfg.postgres.user;
                ARMADARR_ENCRYPTION_KEY_FILE = cfg.secrets.encryptionKeyFile;
              }
              // lib.optionalAttrs (cfg.secrets.postgresPasswordFile != null) {
                POSTGRES_PASSWORD_FILE = cfg.secrets.postgresPasswordFile;
              }
              // lib.optionalAttrs (cfg.public.address != null) {
                ARMADARR_PUBLIC_LISTEN = cfg.public.address;
                ARMADARR_ACCESS_TEAM_DOMAIN = cfg.public.access.teamDomain;
                ARMADARR_ACCESS_AUD = cfg.public.access.audience;
              };
          };
        };
      };
    };
}
