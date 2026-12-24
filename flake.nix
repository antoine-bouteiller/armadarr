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

    # JS tooling runs from the pnpm workspace's node_modules so hooks use the
    # versions pinned in its package.json files.
    gitHooksFor = system:
      git-hooks.lib.${system}.run {
        src = ./.;
        hooks = {
          commit-msg = {
            enable = true;
            name = "commit-msg";
            entry = "pnpm exec devkit commit-msg";
            stages = ["commit-msg"];
          };
          alejandra = {
            enable = true;
            settings.verbosity = "quiet";
          };
          lockfile = {
            enable = true;
            name = "Check lockfile";
            entry = "pnpm install --frozen-lockfile --silent";
            pass_filenames = false;
            always_run = true;
          };
          vp-staged = {
            enable = true;
            name = "vp staged";
            entry = "pnpm exec vp staged";
            pass_filenames = false;
            always_run = true;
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
            entry = "pnpm knip";
            pass_filenames = false;
            always_run = true;
          };
          knip-production = {
            enable = true;
            name = "knip (production)";
            entry = "pnpm knip:production";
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
        inherit (self.packages.${system}) armadarr-silero-vad armadarr-silero-vad-model;
      in {
        default = pkgs.mkShell {
          packages = [pkgs.go pkgs.golangci-lint pkgs.buf pkgs.nodejs pkgs.pnpm pkgs.just pkgs.alejandra pkgs.postgresql pkgs.sqlc pkgs.ffmpeg-headless armadarr-silero-vad] ++ gitHooks.enabledPackages;
          inherit (gitHooks) shellHook;
          ARMADARR_VAD_MODEL = toString armadarr-silero-vad-model;
          # Storybook tests drive this Chromium; app/frontend/package.json pins playwright to playwright-driver's version.
          PLAYWRIGHT_BROWSERS_PATH = pkgs.playwright-driver.browsers-chromium;
          PLAYWRIGHT_SKIP_VALIDATE_HOST_REQUIREMENTS = "true";
          # Type-aware lint loads app/frontend/tsconfig.json, whose Svelte content mapper tsrs-lint only runs with this flag.
          TSRS_LINT_RUN_EXTERNAL_CODE = "1";
        };
      });

      packages = forAllSystems (system: let
        pkgs = pkgsFor system;
        inherit (pkgs) lib;

        pnpmLock = pkgs.callPackage ./nix/pnpm-lock.nix {} ./pnpm-lock.yaml;

        armadarr-silero-vad = pkgs.stdenv.mkDerivation {
          pname = "armadarr-silero-vad";
          version = "unstable";
          src = ./app/backend/internal/integrations/vad/native;
          buildInputs = [pkgs.onnxruntime];
          dontConfigure = true;

          buildPhase = ''
            runHook preBuild
            $CXX -std=c++17 -O2 -Wall -Wextra -Wpedantic -Werror \
              -isystem ${lib.getDev pkgs.onnxruntime}/include/onnxruntime \
              main.cpp -lonnxruntime -o armadarr-silero-vad
            runHook postBuild
          '';

          doCheck = true;
          checkPhase = ''
            runHook preCheck
            $CXX -std=c++17 -O2 -Wall -Wextra -Wpedantic -Werror -I . \
              ${./app/backend/internal/integrations/vad/testdata/qualification/native/segments_test.cpp} -o segments-test
            ./segments-test
            runHook postCheck
          '';

          installPhase = ''
            runHook preInstall
            install -Dm755 armadarr-silero-vad "$out/bin/armadarr-silero-vad"
            runHook postInstall
          '';

          meta.mainProgram = "armadarr-silero-vad";
        };

        armadarr-silero-vad-model = pkgs.fetchurl {
          url = "https://raw.githubusercontent.com/snakers4/silero-vad/84768cefdf5a3852400e9d8237f7315d14b64a08/src/silero_vad/data/silero_vad.onnx";
          sha256 = "2623a2953f6ff3d2c1e61740c6cdb7168133479b267dfef114a4a3cc5bdd788f";
        };

        web = pkgs.stdenvNoCC.mkDerivation {
          pname = "armadarr-web";
          version = "unstable";

          src = lib.fileset.toSource {
            root = ./.;
            fileset = lib.fileset.unions [
              ./package.json
              ./pnpm-lock.yaml
              ./pnpm-workspace.yaml
              ./app/frontend/package.json
              ./app/frontend/tsconfig.json
              ./app/frontend/vite.config.ts
              ./app/frontend/project.inlang
              ./app/frontend/messages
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
            patchShebangs node_modules/{*,.*} app/frontend/node_modules/{*,.*}
            runHook postConfigure
          '';

          buildPhase = ''
            runHook preBuild
            pnpm --dir app/frontend exec vp build
            runHook postBuild
          '';

          installPhase = ''
            runHook preInstall
            cp -r app/frontend/dist/client "$out"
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
              ./app/backend/cmd/armadarr/testdata
              ./app/frontend/embed.go
              ./app/frontend/messages/en.json
              ./app/frontend/dist/.gitkeep
            ];
          };

          vendorHash = null;
          subPackages = ["app/backend/cmd/armadarr"];
          env.CGO_ENABLED = 0;
          ldflags = ["-s" "-w"];
          # Startup tests use a disposable PostgreSQL cluster and require ffprobe on PATH.
          nativeCheckInputs = [pkgs.postgresql pkgs.ffmpeg-headless];

          preBuild = ''
            cp -r ${web} app/frontend/dist/client
          '';

          passthru = {inherit web;};

          # The NixOS module's ExecStart relies on this.
          meta.mainProgram = "armadarr";
          meta.license = lib.licenses.gpl3Only;
        };
      in {
        default = armadarr;
        inherit armadarr armadarr-silero-vad armadarr-silero-vad-model web;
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
        inherit (self.packages.${pkgs.stdenv.hostPlatform.system}) armadarr-silero-vad armadarr-silero-vad-model;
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
          downloadRoot = lib.mkOption {
            type = lib.types.nullOr lib.types.path;
            default = null;
            description = "Absolute directory shared with qBittorrent. Null disables reading completed downloads.";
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
            tmdbTokenFile = lib.mkOption {
              type = lib.types.str;
              description = "File holding the TMDB read access token.";
            };
            tvdbApiKeyFile = lib.mkOption {
              type = lib.types.str;
              description = "File holding the TVDB project API key.";
            };
            tvdbPinFile = lib.mkOption {
              type = lib.types.nullOr lib.types.str;
              default = null;
              description = "File holding the TVDB subscriber PIN, if required.";
            };
            telegramBotTokenFile = lib.mkOption {
              type = lib.types.nullOr lib.types.str;
              default = null;
              description = "File holding the Telegram bot token. Set it with telegram.chatId, or leave both null to disable notifications.";
            };
          };
          telegram.chatId = lib.mkOption {
            type = lib.types.nullOr lib.types.str;
            default = null;
            description = "Telegram chat that receives notifications. Set it with secrets.telegramBotTokenFile, or leave both null to disable notifications.";
          };
          byparr.enable = lib.mkEnableOption "a Byparr companion on 127.0.0.1:8191 that solves Cloudflare challenges on source requests";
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

          # Armadarr does not wait for the companion: an unavailable solver only blocks challenged requests.
          virtualisation.oci-containers.containers = lib.mkIf cfg.byparr.enable {
            byparr = {
              image = "ghcr.io/thephaseless/byparr:3.1.1@sha256:c66fa161187b8fa527bfad7eefa2647ea1c553f77df68cbffd6fe83366d1787b";
              ports = ["127.0.0.1:8191:8191"];
            };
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
            path = [pkgs.ffmpeg-headless armadarr-silero-vad];

            serviceConfig = {
              Type = "notify";
              ExecStart = "${cfg.package}/bin/armadarr";

              StateDirectory = "armadarr";
              WorkingDirectory = cfg.dataDir;
              UMask = "002";

              User = cfg.user;
              Group = cfg.group;
              Restart = "on-failure";
              RestartSec = "5s";

              CapabilityBoundingSet = "";
              NoNewPrivileges = true;
              PrivateDevices = true;
              ProtectHome = true;
            };

            environment =
              {
                ARMADARR_ADMIN_HOST = cfg.admin.host;
                ARMADARR_VAD_MODEL = toString armadarr-silero-vad-model;
                POSTGRES_HOST = cfg.postgres.host;
                POSTGRES_PORT = toString cfg.postgres.port;
                POSTGRES_DATABASE = cfg.postgres.database;
                POSTGRES_USERNAME = cfg.postgres.user;
                ARMADARR_ENCRYPTION_KEY_FILE = cfg.secrets.encryptionKeyFile;
                TMDB_API_TOKEN_FILE = cfg.secrets.tmdbTokenFile;
                TVDB_API_KEY_FILE = cfg.secrets.tvdbApiKeyFile;
              }
              // lib.optionalAttrs (cfg.downloadRoot != null) {
                ARMADARR_DOWNLOAD_ROOT = toString cfg.downloadRoot;
              }
              // lib.optionalAttrs (cfg.secrets.postgresPasswordFile != null) {
                POSTGRES_PASSWORD_FILE = cfg.secrets.postgresPasswordFile;
              }
              // lib.optionalAttrs (cfg.secrets.tvdbPinFile != null) {
                TVDB_PIN_FILE = cfg.secrets.tvdbPinFile;
              }
              // lib.optionalAttrs (cfg.secrets.telegramBotTokenFile != null) {
                TELEGRAM_BOT_TOKEN_FILE = cfg.secrets.telegramBotTokenFile;
              }
              // lib.optionalAttrs (cfg.telegram.chatId != null) {
                TELEGRAM_CHAT_ID = cfg.telegram.chatId;
              }
              // lib.optionalAttrs cfg.byparr.enable {
                BYPARR_API_URL = "http://127.0.0.1:8191";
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
