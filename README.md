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

To import completed torrents, set `services.armadarr.downloadRoot` (`ARMADARR_DOWNLOAD_ROOT`) to the absolute directory both services see. Leave it unset to prevent reads from downloads. The NixOS unit cannot read `/home`. Hardlink mode, the default, needs the download and library on the same filesystem and permission to link the source files. Select Copy in Library Settings if those conditions do not hold.

## Layout

- `app/backend/`: Go server
- `app/frontend/`: SvelteKit client. Components live in `src/components/ui/`, styled from `src/styles/theme/tokens.css` ([styling spec](docs/styling.spec.md)). `docs/mockups/index.html` is the visual reference.
- `proto/`: the Connect RPC contract
- `docs/`: design specs
