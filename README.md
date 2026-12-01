<div align="center">

<img src=".github/logo.svg" width="128" alt="Armadarr logo">

# Armadarr

</div>

Full-stack media management meant to replace the \*arr stack and Autoscan. The server is written in Go, the client is a SvelteKit single-page app, and they share a Connect RPC contract defined in `proto/`.

## Setup

Requires Nix. `nix develop` (or direnv with the bundled `.envrc`) provides Go, golangci-lint, buf, Node.js, pnpm and just.

```bash
just install
just dev
```

`just dev` starts the Go server on `127.0.0.1:3000` with unauthenticated admin access and runs the Vite dev server with hot reload. Vite proxies `/api` to Go. Open the URL Vite prints. Ctrl-C stops both. Restart `just dev` after a Go change.

`just build` writes a single `armadarr` binary that serves the web app at `/` and the API under `/api`. To run it locally for development, set `ARMADARR_DEV_LISTEN` to a loopback address such as `127.0.0.1:3000`. Do not set it in production.

## Deployment

Run `nix build` to build with Nix. The [NixOS module](flake.nix) at `nixosModules.default` replaces `services.armadarr.port` with separate private and public listeners.

Set `services.armadarr.admin.host` to the private Caddy hostname without a scheme or port. Use a Caddy build with `caddy-tailscale`. On the dedicated private virtual host, reject server-origin connections, including its own Tailscale addresses. Run `tailscale_auth` on the direct peer and then match the plugin's authenticated full login to the owner's login. Neither check uses forwarded client IPs. Forward to the private socket only after all checks pass:

```caddyfile
reverse_proxy unix//run/armadarr-private.sock {
	header_up Tailscale-User {http.auth.user.tailscale_user}
	header_up X-Forwarded-For {remote_host}
}
```

The socket is owned by `root:caddy` with mode `0660`. If Caddy uses a different group, set `services.armadarr.admin.socketGroup` to a group dedicated to Caddy. No other route should forward to this socket. `Tailscale-User` is trusted only here and must be overwritten, never copied from a request header.

Configure Caddy before enabling Armadarr. Caddy holds the admin membership policy and queries tailscaled for the caller’s identity.

To enable the optional public listener, set `services.armadarr.public.address` to a loopback address for cloudflared. Set `services.armadarr.public.access.teamDomain` to the Access team's HTTPS origin and `services.armadarr.public.access.audience` to the application's AUD tag. Point the tunnel to the loopback address, not to Caddy. Restrict the Access policy to the intended email addresses or domain. The public listener does not expose admin RPCs.

## Layout

- `app/backend/`: Go server (`cmd/armadarr`, `internal/`)
- `app/frontend/`: SvelteKit client, a self-contained pnpm project. Its design system lives in `src/components/ui/`, styled from the tokens in `src/styles/theme/tokens.css` ([styling spec](app/frontend/src/styles/styling.spec.md)); `docs/mockups/index.html` is the visual reference.
- `proto/`: Connect RPC contract shared by both

## Development

Run `just` to list the recipes:

```bash
just generate   # Regenerate Go and TypeScript code after editing proto/
just test       # Server tests, and client tests including Storybook stories in headless Chromium
just storybook  # Browse the client components on port 6006
just memory     # Server memory against its budget, in three fresh processes
just fix        # Format and apply safe lint fixes
just check      # Format, lint and type checks, without changing files
just knip       # Unused files, exports and dependencies in the client
```
