<div align="center">

<img src=".github/logo.svg" width="128" alt="Armadarr logo">

# Armadarr

</div>

Media management meant to replace the \*arr stack and Autoscan. A Go server and a SvelteKit client share a Connect RPC contract in `proto/`.

## Development

Run `nix develop`, or use direnv, to get every tool. `just dev` needs a PostgreSQL database over a Unix socket and credentials for TMDB and TVDB:

```bash
export POSTGRES_HOST=/run/postgresql   # socket directory
export POSTGRES_DATABASE=armadarr_dev
export POSTGRES_USERNAME=armadarr_dev
export POSTGRES_PASSWORD=...           # optional, or POSTGRES_PASSWORD_FILE
export TMDB_API_TOKEN=...               # or TMDB_API_TOKEN_FILE
export TVDB_API_KEY=...                 # or TVDB_API_KEY_FILE
export TVDB_PIN=...                     # if required, or TVDB_PIN_FILE
just install
just dev
```

`just dev` runs the Go server on `127.0.0.1:3000` without authentication and Vite with hot reload. Open the URL Vite prints, and restart after a Go change. Use a development database only: stored credentials are sealed with a fixed key.

The Nix development shell puts the Silero speech detector on `PATH` and sets `ARMADARR_VAD_MODEL` to the pinned model, so `just dev` needs no extra speech setup.

Tests need no database. Each test binary starts its own disposable PostgreSQL.

```bash
just            # list the recipes
just generate   # regenerate Go and TypeScript code after editing proto/
just test       # server and client tests, including Storybook stories
just storybook  # browse the client components on port 6006
just check      # format, lint and type checks
just fix        # format and apply safe lint fixes
just build      # one armadarr binary serving the app and the API
```

## Deployment

The [NixOS module](flake.nix) runs Armadarr with two listeners:

- **Admin:** a Unix socket that only Caddy reaches, for tailnet users.
- **Public, optional:** a loopback port for cloudflared, serving only the request screens to people Cloudflare Access admits.

```nix
services.armadarr = {
  enable = true;
  admin.host = "armadarr.example.ts.net"; # private Caddy hostname, no scheme or port
  secrets.encryptionKeyFile = "/run/secrets/armadarr-key"; # head -c 32 /dev/urandom | base64
  secrets.tmdbTokenFile = "/run/secrets/tmdb-token";
  secrets.tvdbApiKeyFile = "/run/secrets/tvdb-key";
  # secrets.tvdbPinFile if the TVDB project requires a subscriber PIN
  # postgres.{host,port,database,user} and secrets.postgresPasswordFile if not the defaults
  # public.address, public.access.teamDomain and public.access.audience for cloudflared
};
```

Back up the encryption key apart from the database. Without it, every stored credential must be entered again.

Before enabling the service:

1. Create the PostgreSQL database and a role that can run migrations. Armadarr connects only over the Unix socket.
2. Set up a dedicated Caddy virtual host built with `caddy-tailscale`. It must refuse connections from the server itself, run `tailscale_auth` on the direct peer, then forward:

   ```caddyfile
   reverse_proxy unix//run/armadarr-private.sock {
    header_up Tailscale-User {http.auth.user.tailscale_user}
    header_up X-Forwarded-For {remote_host}
   }
   ```

   Anyone this route admits is a full admin, so put any access policy on it. No other route may forward to the socket.

3. For the public listener, point the cloudflared tunnel at `public.address`, not at Caddy, and limit the Access policy to the intended emails or domain.

The socket is `root:caddy` with mode `0660`. If Caddy runs under another group, set `admin.socketGroup` to a group only Caddy uses.

Give the service user write access to the registered media directories, for example with `users.users.armadarr.extraGroups`. Deployments outside the NixOS module must provide `ffprobe` and `ffmpeg` on `PATH`.

Configure subtitle providers and translation providers under **Settings → Subtitles**. Search and the daily job use enabled accounts only. The current providers support English subtitles. A scheduled search can send subtitle text to enabled translation providers after 72 hours without a match. Gemini runs before Google Translate when both are enabled. Check account quotas, provider terms and translation costs before enabling them. Existing enabled settings take effect on upgrade.

Subtitle timing checks use Silero to detect speech offline. The NixOS module puts `armadarr-silero-vad` on the service's `PATH` alongside `ffmpeg` and `ffprobe` and sets `ARMADARR_VAD_MODEL` to the pinned model in the Nix store.

For deployments outside the NixOS module, put `armadarr-silero-vad` on `PATH` and set `ARMADARR_VAD_MODEL` to an absolute path readable by the service. The Nix helper and model can be built separately as shown below. Without Nix, build the helper against the CPU ONNX Runtime headers and library (the pinned Nix build uses ONNX Runtime 1.27.1). Use the pinned [Silero v5.1 model](https://raw.githubusercontent.com/snakers4/silero-vad/84768cefdf5a3852400e9d8237f7315d14b64a08/src/silero_vad/data/silero_vad.onnx) and verify its SHA-256 before installing it: `2623a2953f6ff3d2c1e61740c6cdb7168133479b267dfef114a4a3cc5bdd788f`.

```sh
# Set ORT_INCLUDE to the directory containing onnxruntime_cxx_api.h and
# ORT_LIB to the directory containing the CPU ONNX Runtime library.
c++ -std=c++17 -O2 -isystem "$ORT_INCLUDE" -L"$ORT_LIB" -Wl,-rpath,"$ORT_LIB" \
  app/backend/internal/integrations/vad/native/main.cpp -lonnxruntime -o armadarr-silero-vad
# Install the resulting binary on PATH, install the model, then smoke test:
armadarr-silero-vad --model "$ARMADARR_VAD_MODEL" -- speech.wav silence.wav
```

The helper takes mono 16 kHz signed 16-bit PCM WAVs and prints one list of half-open sample intervals per input, in order. It needs neither networking at runtime nor Whisper weights. Building the Nix helper runs the native segmentation tests in its check phase:

```sh
helper=$(nix build --no-link --print-out-paths .#armadarr-silero-vad)
model=$(nix build --no-link --print-out-paths .#armadarr-silero-vad-model)
```

For fixture qualification, run from the repo root in a network-disabled environment with packaged FFmpeg and FFprobe on `PATH`. Set `AUTOSCAN_SPEECH_FIXTURE` to the absolute path of the [pinned Autoscan speech fixture directory](https://github.com/antoine-bouteiller/autoscan/tree/49ad6f7d12d3bce9a369f56c0437ae2bcd411011/tests/fixtures/speech):

```sh
PATH="$helper/bin:$PATH" ARMADARR_VAD_MODEL="$model" \
  go test -count=1 -v ./app/backend/internal/integrations/vad/testdata/qualification
go test -count=1 -v -run 'Test(AudioWindow|PresentationRuntime|Sample)' \
  ./app/backend/internal/integrations/ffmpeg ./app/backend/internal/integrations/ffprobe \
  ./app/backend/internal/core/subtitles/check
```

To import completed torrents, set `services.armadarr.downloadRoot` (`ARMADARR_DOWNLOAD_ROOT`) to the absolute directory both services see. Leave it unset to prevent reads from downloads. The NixOS unit cannot read `/home`. Hardlink mode, the default, needs the download and library on the same filesystem and permission to link the source files. Select Copy in Library Settings if those conditions do not hold.

## Layout

- `app/backend/`: Go server
- `app/frontend/`: SvelteKit client. Components live in `src/components/ui/`, styled from `src/styles/theme/tokens.css` ([styling spec](docs/styling.spec.md)). `docs/mockups/index.html` is the visual reference.
- `proto/`: the Connect RPC contract
- `docs/`: design specs
