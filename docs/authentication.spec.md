---
title: Authentication
status: amended
author: Antoine Bouteiller
date: 2026-11-30
module:
  - app/backend/internal/auth
  - app/backend/internal/server
  - app/backend/internal/config
  - app/backend/cmd/armadarr
  - app/backend/internal/gen
  - proto/armadarr/v1/session.proto
  - app/frontend/src/gen
  - app/frontend/src/routes
  - app/frontend/src/components/app-shell
  - app/frontend/src/components/navigation
  - app/frontend/src/lib/client
  - app/frontend/src/app.html
  - app/frontend/static
  - flake.nix
  - justfile
  - README.md
related:
  - docs/project_foundation.spec.md
  - docs/database_schema.spec.md
---

## Why

Armadarr takes over Seerr's role, so people outside the tailnet need to request movies and series.
The rest of the app holds indexer keys, the download client, the Plex token and the library on
disk, and stays reachable only from the tailnet. `docs/project_foundation.spec.md` `[NG-1]` left
the admin API without authentication because only Tailscale reached it. That no longer holds once
the same host serves a public entry point and runs Caddy, qBittorrent and Plex: any process on the
host can open a local port. Cloudflare Access already authenticates internet users before they
reach the host, and Tailscale already authenticates every tailnet device. The app reuses both and
keeps no password of its own.

- `[G-1]` Serve the request surface to people Cloudflare Access admits, and nothing else: no admin
  service is reachable through the public entry point, whoever the caller is.
- ~~`[G-2.2]` Let Caddy admit only the configured owner, authenticated over Tailscale, to the
  admin surface.~~
- `[G-2.3]` Serve the admin surface only to callers Caddy authenticated over Tailscale. Who Caddy
  admits is the deployment's policy, not Armadarr's.
- `[G-3.1]` Only a verified Access token or a Caddy identity assertion over the protected private
  socket can establish who a caller is. Loopback or an HTTP header alone grants nothing.
- `[NG-1]` Containing code execution in the process. Both surfaces share one process, one database
  role and the encryption key (`[KD-1]`).
- `[NG-2]` Roles within a surface. Everyone admitted to a surface has the same rights there.
- `[NG-3]` Passwords, app-issued sessions and a sign-in screen. A LAN device without Tailscale
  cannot reach the admin surface.
- `[NG-4]` Cloudflare Access service tokens. Their tokens carry no email and are refused.

## Design

- `[PI-1]` Surface by mounting: a listener serves only the handlers mounted on it. No handler
  checks which surface it runs on.
- `[PI-2.1]` Verify the Access signature in Armadarr. Trust Caddy's authentication only over
  the private socket, where OS permissions identify who can make the assertion.
- `[PI-3.2]` Fail closed: the public listener needs a usable Access signing key and the private
  socket needs an accepted Caddy assertion. Caddy does not forward requests it cannot authenticate.

```mermaid
flowchart LR
  inet[Browser on the internet] --> cfa[Cloudflare Access] --> cfd[cloudflared]
  cfd -->|"loopback TCP, Cf-Access-Jwt-Assertion"| pub
  ts[Browser on the tailnet] --> caddy[Caddy]
  caddy -->|"/run/armadarr-private.sock, Tailscale-User"| priv
  subgraph proc[armadarr process]
    pub["public listener: request services"]
    priv["private listener: every service"]
  end
  pub -.->|signing keys| jwks[Access team certs]
  caddy -.->|WhoIs| tsd[tailscaled LocalAPI]
```

| Decision                       | Choice                                                                                                                                                                                                                                        | Rationale                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| ------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `[KD-1]` Topology              | One process with two listeners (`[CT-1]`). One listener serving both proxies, and two processes with separate OS users and database roles, were rejected.                                                                                     | Separate handler sets already stop an Access misconfiguration or a missing role check from exposing admin services. A second listener ties each verifier to the one proxy that can connect to it. With one listener, the verifier would be chosen from the request's `Host` and headers, so admin access would depend on how Cloudflare forwards them, and a loopback port would let any local process forge `X-Forwarded-For`. A second process would only add `[NG-1]`, at the cost of per-table grants kept in step with every migration and a hand-off for approved requests. Since the handler sets are split, a later split into two processes is a deployment change. |
| `[KD-2]` Public authentication | The Access token in the `Cf-Access-Jwt-Assertion` header, verified in the app with the standard library and RS256 only (`[CT-3]`).                                                                                                            | Cloudflare recommends the header over the `CF_Authorization` cookie, which is not always passed. Accepting one algorithm rules out algorithm confusion. The check is a few dozen lines of `crypto/rsa`, so it needs no JOSE dependency in `vendor/`.                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `[KD-3]` Public membership     | The Access policy alone decides who signs in. The app keeps no allowlist for the public surface and identifies a user by the token's `email`.                                                                                                 | A second list would duplicate the policy. A user unknown to the app starts with `auto_approve` false (`docs/database_schema.spec.md` `[CT-10]`), so an identity admitted by a loose policy can only file pending requests.                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| ~~`[KD-4.2]` Admin admission~~ | ~~Caddy authenticates the caller with `tailscale_auth`, admits only the configured owner's full login, and asserts that login on the private socket (`[CT-4.2]`). Armadarr makes no WhoIs call.~~                                             | ~~The private route uses the same trusted-proxy boundary as a Caddy route backed by an external authenticator. There is no second identity lookup or admin membership list in Armadarr.~~                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `[KD-4.3]` Admin admission     | Caddy authenticates the caller with `tailscale_auth`, applies the deployment's admission policy, and asserts the authenticated full login on the private socket (`[CT-4.3]`). Armadarr makes no WhoIs call and compares the login to no list. | The private route uses the same trusted-proxy boundary as a Caddy route backed by an external authenticator. Who may administer is deployment policy, so there is no second identity lookup or admin membership list in Armadarr.                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `[KD-5.1]` Private transport   | systemd creates the Unix socket as `root:<caddy group>` with mode `0660`. Caddy overwrites the upstream identity header and sets `X-Forwarded-For` to the direct peer address for logging.                                                    | The Caddy route, not a client-supplied header or the app's HTTP peer address, establishes identity. The socket must not be reused by routes that skip Caddy's checks.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| `[KD-6]` Development           | `ARMADARR_DEV_LISTEN` replaces the private socket with a loopback TCP address that admits every request as the login `dev` (`[CT-5.2]`).                                                                                                      | `just dev`, the Vite proxy and the memory test need the admin surface without systemd, Caddy or tailscaled. The variable's name says it is for development, and a non-loopback address is refused.                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `[KD-7]` Cross-origin requests | Both listeners are wrapped in `http.CrossOriginProtection`.                                                                                                                                                                                   | A browser carries both identities to any page that targets the app: the Access cookie, and the device's tailnet address. Connect already refuses form content types; this also covers a later handler that is not Connect.                                                                                                                                                                                                                                                                                                                                                                                                                                                   |

## Outcome

- `[SO-1]` A person Cloudflare Access admits reaches the request surface as their email. A request
  without a valid Access token for this application is refused. — demonstrated by `[VC-1]`
- `[SO-2]` No service reaches the public listener unless it is listed for it, including services
  added later. — demonstrated by `[VC-2]`
- `[SO-3.2]` Caddy gates the private surface. Armadarr carries the asserted full login through
  `GetSession` and refuses a missing or invalid assertion. The public surface does not use
  Caddy's assertion. — demonstrated by `[VC-3.2]`
- `[SO-4]` A missing required private setting or socket, or incomplete public verifier
  configuration, stops startup. — demonstrated by `[VC-4.2]`
- ~~`[SO-5]` The NixOS module serves the private listener on a socket that only Caddy's group can
  open. — demonstrated by `[VC-5.2]`~~
- `[SO-5.1]` Without `ARMADARR_DEV_LISTEN`, the server serves the private surface on the systemd
  socket named `private`. — demonstrated by `[VC-5.3]`
- ~~`[SO-6]` On the public surface the client shows only the request screens. — demonstrated by
  `[VC-6.2]`~~
- ~~`[SO-6.1]` On the public surface the client shows only Discover and the request screens. —
  demonstrated by `[VC-6.3]`~~
- `[SO-6.2]` On the public surface the client shows only Discover, search, title pages and the
  request screens. — demonstrated by `[VC-6.4]`

## Contracts

### [CT-1] Surfaces

Kind: boundary · Anchor: `app/backend/internal/server/server.go#Public`, `app/backend/internal/server/server.go#Private`, `app/backend/cmd/armadarr/main.go#run`

| Listener | Transport                                          | Authenticates with                               | Mounts                                                                                  | `Identity.Login`               |
| -------- | -------------------------------------------------- | ------------------------------------------------ | --------------------------------------------------------------------------------------- | ------------------------------ |
| public   | loopback TCP for cloudflared, optional             | Access token                                     | the client, `HealthService`, `SessionService`, and the services the requests spec lists | lowercased email               |
| private  | systemd socket for Caddy, or `ARMADARR_DEV_LISTEN` | Caddy identity assertion, or none in development | the client and every service                                                            | Tailscale login name, or `dev` |

- A service reaches the public listener only by being named in `server.publicServices`.
- A service named in `server.publicServices` contains only RPCs that every person Access admits
  may call. A feature with admin operations puts them in a separate service, such as a public
  `RequestService` and a private `RequestAdminService`.
- Every request on a listener is authenticated, including client files and the health check.
- A refused request answers `401` with no detail. The reason and the caller's address are logged
  at `WARN`: the remote address on the public listener, and the last `X-Forwarded-For` entry on
  the private one, whose remote address is the socket.
- A streaming RPC is authenticated when it starts. Revoking access or letting a token expire
  does not end a stream already open.

### ~~[CT-2] Auth package~~

Kind: api · Anchor: `app/backend/internal/auth/auth.go#Require`, `app/backend/internal/server/server.go#Service`

```go
// app/backend/internal/auth/auth.go
type Surface int

const (
	Public Surface = iota + 1
	Private
)

type Identity struct {
	Surface Surface
	Login   string
}

// Verifier returns the caller's login or an error naming why the request is refused.
type Verifier interface {
	Verify(r *http.Request) (login string, err error)
}

// Require answers 401 when v refuses r, and otherwise calls next with the identity in the context.
func Require(s Surface, v Verifier, next http.Handler) http.Handler

func FromContext(ctx context.Context) (Identity, bool)

func NewAccess(cfg config.Access, client *http.Client) Verifier // [CT-3]
func NewCaddy(host string) Verifier                             // [CT-4.2]
func Dev() Verifier                                             // admits every request as "dev"

// app/backend/internal/server/server.go
type Service struct {
	Name    string // the fully qualified name, such as armadarrv1connect.HealthServiceName
	Path    string
	Handler http.Handler
}

// Public mounts the services whose Name is in publicServices and ignores the others.
func Public(client fs.FS, v auth.Verifier, services []Service) http.Handler

// Private mounts every service.
func Private(client fs.FS, v auth.Verifier, services []Service) http.Handler

var publicServices = []string{armadarrv1connect.HealthServiceName, armadarrv1connect.SessionServiceName}
```

`app/backend/cmd/armadarr` builds one `[]server.Service` from every feature and passes it to
both. A feature therefore never chooses its listener. Exposing a service publicly is a change to
`publicServices`.

`auth` reads no database. A feature that needs a `users` row maps `Identity.Login` to it through
the users domain.

### [CT-2.1] Auth package

Kind: api · Anchor: `app/backend/internal/auth/auth.go#Require`, `app/backend/internal/server/server.go#Service`

```go
// app/backend/internal/auth/auth.go
type Surface int

const (
	Public Surface = iota + 1
	Private
)

type Identity struct {
	Surface Surface
	Login   string
}

// Verifier returns the caller's login or an error naming why the request is refused.
type Verifier interface {
	Verify(r *http.Request) (login string, err error)
}

// Require answers 401 when v refuses r, and otherwise calls next with the identity in the context.
func Require(s Surface, v Verifier, next http.Handler) http.Handler

func FromContext(ctx context.Context) (Identity, bool)

func NewAccess(cfg config.Access, client *http.Client) Verifier // [CT-3]
func NewCaddy(host string) Verifier                             // [CT-4.3]
func Dev() Verifier                                             // admits every request as "dev"

// app/backend/internal/server/server.go
// Service registers a Connect service's handlers, such as armadarrv1connect.RegisterHealthServiceHandler.
type Service func(*connect.Server)

// Public mounts only the procedures under a name in publicServices and ignores the others.
func Public(client fs.FS, v auth.Verifier, services []Service) http.Handler

// Private mounts every procedure.
func Private(client fs.FS, v auth.Verifier, services []Service) http.Handler

var publicServices = []string{armadarrv1connect.HealthServiceName, armadarrv1connect.SessionServiceName}
```

`app/backend/cmd/armadarr` builds one `[]server.Service` from every feature and passes it to
both. A feature therefore never chooses its listener. Exposing a service publicly is a change to
`publicServices`. `Public` filters on each procedure's path, `/<service name>/<method>`, so a
`Service` that registers several services exposes only the public ones, and a service whose name
extends a public one, such as `armadarr.v1.HealthServiceAdmin`, stays private.

`auth` reads no database. A feature that needs a `users` row maps `Identity.Login` to it through
the users domain.

### [CT-3] Access token verification

Kind: invariant · Anchor: `app/backend/internal/auth/access.go#NewAccess`

A token is accepted when all of these hold:

- It is a compact JWS whose header has `alg` `RS256` and a `kid` present in the key set.
- Its RSA PKCS #1 v1.5 SHA-256 signature verifies under that key.
- `iss` equals `ARMADARR_ACCESS_TEAM_DOMAIN`, and `aud` contains `ARMADARR_ACCESS_AUD`.
- `exp` is later than now minus 60 s, and `nbf`, when present, is earlier than now plus 60 s.
- `email` is not empty. The login is the email in lower case.

The key set is the `keys` array of `<team domain>/cdn-cgi/access/certs`, with entries of `kty`
`RSA` only. It is fetched on first use and every hour, and again on an unknown `kid` at most once a
minute. A fetch times out after 10 s and reads at most 64 KiB. A failed fetch keeps the previous
keys. With no keys, every token is refused.

### ~~[CT-4.2] Private Caddy handoff~~

Kind: boundary · Anchor: `app/backend/internal/auth/caddy.go#NewCaddy`, `app/backend/cmd/armadarr/main.go#run`

Only the dedicated private Caddy virtual host proxies to `/run/armadarr-private.sock`. Caddy
requires the `caddy-tailscale` plugin. In order, the route:

1. Requires a direct tailnet connection and rejects traffic from the server itself, including
   loopback and the server's own Tailscale IPs. It uses the direct peer address, not an address
   derived from a request header.
2. Runs `tailscale_auth` against the direct peer, not a forwarded client IP. It stops if
   tailscaled cannot authenticate the peer.
3. Compares the login produced by the plugin to the configured owner's exact full login.
4. Preserves the request host. It replaces `Tailscale-User` with the authenticated full login and
   `X-Forwarded-For` with the direct peer address. Trusted proxy settings on other routes do not
   affect either value.

After those checks, Caddy forwards via:

```caddyfile
reverse_proxy unix//run/armadarr-private.sock {
	header_up Tailscale-User {http.auth.user.tailscale_user}
	header_up X-Forwarded-For {remote_host}
}
```

The verifier on the inherited Unix socket requires `Host`, without a port, to equal
`ARMADARR_ADMIN_HOST`. It accepts exactly one `Tailscale-User` value, trimmed of surrounding
whitespace, and refuses empty values or values containing a comma. The full login becomes
`Identity.Login`. `X-Forwarded-For` is optional and used only for refusal logs. The public
listener and development listener do not use the identity header.

### [CT-4.3] Private Caddy handoff

Kind: boundary · Anchor: `app/backend/internal/auth/caddy.go#NewCaddy`, `app/backend/cmd/armadarr/main.go#run`

Only the dedicated private Caddy virtual host proxies to `/run/armadarr-private.sock`. Caddy
requires the `caddy-tailscale` plugin. In order, the route:

1. Requires a direct tailnet connection and rejects traffic from the server itself, including
   loopback and the server's own Tailscale IPs. It uses the direct peer address, not an address
   derived from a request header.
2. Runs `tailscale_auth` against the direct peer, not a forwarded client IP. It stops if
   tailscaled cannot authenticate the peer.
3. Applies the deployment's admission policy, if any. Every caller the route forwards gets full
   admin rights. Armadarr does not check which login Caddy admits.
4. Preserves the request host. It replaces `Tailscale-User` with the authenticated full login and
   `X-Forwarded-For` with the direct peer address. Trusted proxy settings on other routes do not
   affect either value.

After those checks, Caddy forwards via:

```caddyfile
reverse_proxy unix//run/armadarr-private.sock {
	header_up Tailscale-User {http.auth.user.tailscale_user}
	header_up X-Forwarded-For {remote_host}
}
```

The verifier on the inherited Unix socket requires `Host`, without a port, to equal
`ARMADARR_ADMIN_HOST`. It accepts exactly one `Tailscale-User` value, trimmed of surrounding
whitespace, and refuses empty values or values containing a comma. The full login becomes
`Identity.Login`. `X-Forwarded-For` is optional and used only for refusal logs. The public
listener and development listener do not use the identity header.

### [CT-5.2] Configuration

Kind: config · Anchor: `app/backend/internal/config/config.go#Load`, `flake.nix#nixosModules.default`

| Variable                      | Required                      | Meaning                                                                                                      |
| ----------------------------- | ----------------------------- | ------------------------------------------------------------------------------------------------------------ |
| `ARMADARR_DEV_LISTEN`         | no                            | a loopback `host:port` for the private listener with `auth.Dev()`. Unset: the systemd socket named `private` |
| `ARMADARR_ADMIN_HOST`         | without `ARMADARR_DEV_LISTEN` | the private hostname Caddy serves Armadarr on, without a scheme or port                                      |
| `ARMADARR_PUBLIC_LISTEN`      | no                            | a loopback `host:port` for cloudflared. Unset: no public listener                                            |
| `ARMADARR_ACCESS_TEAM_DOMAIN` | with `ARMADARR_PUBLIC_LISTEN` | `https://<team>.cloudflareaccess.com`                                                                        |
| `ARMADARR_ACCESS_AUD`         | with `ARMADARR_PUBLIC_LISTEN` | the Access application's AUD tag                                                                             |

- `PORT` is removed. `just dev` sets `ARMADARR_DEV_LISTEN=127.0.0.1:3000`, which the Vite proxy targets.
- `config.Load` fails, naming the variable, when a listen address is not loopback, when a required
  variable is missing, or when `ARMADARR_DEV_LISTEN` is unset and systemd passed no socket named
  `private`. The socket is accepted only when `LISTEN_PID` equals the process id.
- The development listener logs a `WARN` at startup that the admin surface is unauthenticated.

`services.armadarr` in `flake.nix`:

| Option                     | Maps to                                             |
| -------------------------- | --------------------------------------------------- |
| `admin.host`               | `ARMADARR_ADMIN_HOST`                               |
| `admin.socketGroup`        | `SocketGroup` of `armadarr.socket`, default `caddy` |
| `public.address`           | `ARMADARR_PUBLIC_LISTEN`, default `null`            |
| `public.access.teamDomain` | `ARMADARR_ACCESS_TEAM_DOMAIN`                       |
| `public.access.audience`   | `ARMADARR_ACCESS_AUD`                               |

`armadarr.socket` listens on `/run/armadarr-private.sock` with `SocketMode=0660` and
`FileDescriptorName=private`. The module sets no development variable. The socket group must be
dedicated to Caddy.

Configure the Caddy handoff before enabling the service. Admin membership is configured only in Caddy.

### [CT-6] Session API

Kind: api · Anchor: `proto/armadarr/v1/session.proto`

```proto
// proto/armadarr/v1/session.proto
service SessionService {
  rpc GetSession(GetSessionRequest) returns (GetSessionResponse) {
    option idempotency_level = NO_SIDE_EFFECTS;
  }
}

message GetSessionRequest {}

message GetSessionResponse {
  Surface surface = 1;
  string login = 2;
}

enum Surface {
  SURFACE_UNSPECIFIED = 0;
  SURFACE_PUBLIC = 1;
  SURFACE_PRIVATE = 2;
}
```

### ~~[CT-7] Client surface~~

~~Kind: invariant · Anchor: `app/frontend/src/routes/+layout.ts#load`, `app/frontend/src/components/app-shell/app-shell.svelte`~~

- ~~The root layout's `load` calls `GetSession` once. The client shows the navigation entries of the
  returned surface. On `SURFACE_PUBLIC` that is "Requests" until the requests spec adds others,
  and any other route renders the not-found page.~~
- ~~Both listeners serve the same client build. Hiding a screen is presentation only. `[CT-1]`
  decides what a caller can reach.~~

### ~~[CT-7.1] Client surface~~

~~Kind: invariant · Anchor: `app/frontend/src/routes/+layout.ts#load`, `app/frontend/src/routes/+page.ts#load`, `app/frontend/src/components/app-shell/app-shell.svelte`, `app/frontend/static/manifest.json`~~

- ~~The root layout's `load` calls `GetSession` once. The client shows the navigation entries of the
  returned surface. On `SURFACE_PUBLIC` that is "Requests" until the requests spec adds others.
  There `/` redirects to `/requests`, and any other route renders the not-found page.~~
- ~~Both listeners serve the same client build. Hiding a screen is presentation only. `[CT-1]`
  decides what a caller can reach.~~
- ~~The client is an installable web app on both surfaces. Its one manifest has `start_url` `/`,
  which opens each surface's start page. The page links the manifest with
  `crossorigin="use-credentials"`, because a manifest fetched without the Access cookie is
  redirected to Cloudflare's sign-in page.~~

### ~~[CT-7.2] Client surface~~

~~Kind: invariant · Anchor: `app/frontend/src/routes/+layout.ts#load`, `app/frontend/src/routes/+page.ts#load`, `app/frontend/src/components/app-shell/app-shell.svelte`, `app/frontend/static/manifest.json`~~

- ~~The root layout's `load` calls `GetSession` once. The client shows the navigation entries of the
  returned surface. On `SURFACE_PUBLIC` that is "Discover" and "Requests", until the requests spec
  adds others. There `/` redirects to `/requests`, and any other route renders the not-found page.~~
- ~~Both listeners serve the same client build. Hiding a screen is presentation only. `[CT-1]`
  decides what a caller can reach.~~
- ~~The client is an installable web app on both surfaces. Its one manifest has `start_url` `/`,
  which opens each surface's start page. The page links the manifest with
  `crossorigin="use-credentials"`, because a manifest fetched without the Access cookie is
  redirected to Cloudflare's sign-in page.~~

### [CT-7.3] Client surface

Kind: invariant · Anchor: `app/frontend/src/routes/+layout.ts#load`, `app/frontend/src/routes/+page.ts#load`, `app/frontend/src/components/app-shell/app-shell.svelte`, `app/frontend/static/manifest.json`

- The root layout's `load` calls `GetSession` once. The client shows the navigation entries of the
  returned surface. On `SURFACE_PUBLIC` that is "Discover" and "Requests". The public surface also
  serves `/discover/search` (`docs/global_search.spec.md` `[CT-4]`) and the title pages
  `/movie/[tmdb]` and `/tv/[tmdb]` (`docs/requests.spec.md` `[KD-7]`), but not the `/movies`
  and `/series` grids. There `/` redirects to `/requests`, and any other route renders the
  not-found page.
- Both listeners serve the same client build. Hiding a screen is presentation only. `[CT-1]`
  decides what a caller can reach.
- The client is an installable web app on both surfaces. Its one manifest has `start_url` `/`,
  which opens each surface's start page. The page links the manifest with
  `crossorigin="use-credentials"`, because a manifest fetched without the Access cookie is
  redirected to Cloudflare's sign-in page.

## Acceptance

- `[VC-1]` Given a test key set served over HTTP, an RSA key in it, and a public handler, a token
  signed by that key with valid claims and `email` `Ana@Example.com` reaches `GetSession`, which
  returns `SURFACE_PUBLIC` and `ana@example.com`. Each token below answers `401`. A token signed
  by a key added to the served set after the first fetch is accepted. — demonstrates `[SO-1]`

  | Token                                                                 |
  | --------------------------------------------------------------------- |
  | no `Cf-Access-Jwt-Assertion` header, only a `CF_Authorization` cookie |
  | signed by a key outside the set                                       |
  | `alg` `HS256`, keyed with the set's public key bytes                  |
  | `alg` `none` with an empty signature                                  |
  | `aud` naming another application                                      |
  | `iss` naming another team                                             |
  | `exp` 61 s in the past                                                |
  | `nbf` 61 s in the future                                              |
  | no `email`                                                            |

- `[VC-2]` Given `Public` built with `HealthService`, `SessionService` and a test service absent
  from `publicServices`, and a valid token, the test service answers `404` and the other two
  answer. `Private` built with the same list serves all three. — demonstrates `[SO-2]`
- `[VC-3.2]` A private handler accepts one `Tailscale-User: ana@example.com` header with the
  configured host and returns `SURFACE_PRIVATE` and `ana@example.com` from `GetSession`. The
  identity header may be sent without a forwarded address. A missing, blank, repeated or
  comma-separated identity header and a wrong host each return a generic `401`. The public
  handler refuses the same identity header without an Access token. — demonstrates `[SO-3.2]`

- `[VC-4.2]` `config.Load` fails with an error naming the variable in each case below. Other
  required settings and the private socket are valid where applicable. — demonstrates `[SO-4]`

  - `ARMADARR_DEV_LISTEN=0.0.0.0:3000`.
  - `ARMADARR_PUBLIC_LISTEN` is set without `ARMADARR_ACCESS_AUD`.
  - Neither `ARMADARR_DEV_LISTEN` nor a systemd socket is provided.
  - A systemd socket is provided, but `ARMADARR_ADMIN_HOST` is missing.

- ~~`[VC-5.2]` A test starts `armadarr` under `sh -c 'LISTEN_PID=$$ exec …'` with a Unix listener as
  file descriptor 3, `LISTEN_FDS=1`, `LISTEN_FDNAMES=private` and no login list or tailscaled
  socket. `HealthService.Check` through that socket returns `STATUS_OK` with a valid identity
  header. `nix flake check` evaluates a NixOS configuration with `admin.host` and `public.*`
  set. `armadarr.socket` has `SocketGroup=caddy` and `SocketMode=0660`. The service environment
  contains `ARMADARR_ADMIN_HOST` and `ARMADARR_ACCESS_AUD` and does not set
  `ARMADARR_DEV_LISTEN`. — demonstrates `[SO-5]`~~
- `[VC-5.3]` A test starts `armadarr` under `sh -c 'LISTEN_PID=$$ exec …'` with a Unix listener as
  file descriptor 3, `LISTEN_FDS=1`, `LISTEN_FDNAMES=private` and no login list or tailscaled
  socket. `HealthService.Check` through that socket returns `STATUS_OK` with a valid identity
  header. — demonstrates `[SO-5.1]`
- ~~`[VC-6]` The app shell's stories render over a router transport whose `GetSession` returns
  `SURFACE_PUBLIC`: the sidebar shows "Requests" and none of "Downloads", "Indexers" or
  "Settings", and `/settings` renders the not-found page. With `SURFACE_PRIVATE` the sidebar shows
  all three. — demonstrates `[SO-6]`~~
- ~~`[VC-6.1]` `app/frontend/src/components/navigation/surface-routes.test.ts`: with
  `SURFACE_PUBLIC`, `visibleNavGroups` holds only "Requests", and `isVisibleOn` refuses `/`,
  `/settings` and `/requests/42`, which the app shell renders as the not-found page. With
  `SURFACE_PRIVATE`, the groups include "Downloads", "Indexers" and "Settings", and every route is
  visible. — demonstrates `[SO-6]`~~
- ~~`[VC-6.2]` `app/frontend/src/components/navigation/surface-routes.test.ts`: with
  `SURFACE_PUBLIC`, `visibleNavGroups` holds only "Requests", and `isVisibleOn` refuses `/`,
  `/settings` and `/requests/42`, which the app shell renders as the not-found page. With
  `SURFACE_PRIVATE`, the groups include "Downloads", "Indexers" and "Settings", and every route is
  visible. `app/frontend/src/routes/page.test.ts`: `/` redirects to `/requests` with
  `SURFACE_PUBLIC` and stays put with `SURFACE_PRIVATE`. — demonstrates `[SO-6]`~~
- ~~`[VC-6.3]` `app/frontend/src/components/navigation/surface-routes.test.ts`: with
  `SURFACE_PUBLIC`, `visibleNavGroups` holds only "Discover" and "Requests", and `isVisibleOn`
  refuses `/`, `/settings` and `/requests/42`, which the app shell renders as the not-found page.
  With `SURFACE_PRIVATE`, the groups include "Downloads", "Indexers" and "Settings", and every route
  is visible. `app/frontend/src/routes/page.test.ts`: `/` redirects to `/requests` with
  `SURFACE_PUBLIC` and stays put with `SURFACE_PRIVATE`. — demonstrates `[SO-6.1]`~~
- `[VC-6.4]` `app/frontend/src/components/navigation/surface-routes.test.ts`: with
  `SURFACE_PUBLIC`, `visibleNavGroups` holds only "Discover" and "Requests", and `isVisibleOn`
  accepts `/discover/search`, `/movie/603` and `/tv/1399` but refuses `/`, `/settings`,
  `/movies`, `/series` and `/requests/42`, which the app shell renders as the not-found page.
  With `SURFACE_PRIVATE`, the groups include "Downloads", "Indexers" and "Settings", and every route
  is visible. `app/frontend/src/routes/page.test.ts`: `/` redirects to `/requests` with
  `SURFACE_PUBLIC` and stays put with `SURFACE_PRIVATE`. — demonstrates `[SO-6.2]`

## Caveats

- ~~`[C-1.1]` Code execution in the process reaches the encryption key, every credential and the
  library. Root, a process in Caddy's socket group, or a Caddy route that skips authentication
  can assert an arbitrary login. The private socket trusts Caddy to enforce admission.~~
- `[C-1.2]` Code execution in the process reaches the encryption key, every credential and the
  library. Root, a process in Caddy's socket group, or a Caddy route that skips authentication
  can assert an arbitrary login. Anyone the Caddy route admits gets full admin rights, so a
  route without an admission policy makes every authenticated tailnet user an admin.
- `[C-2]` The Access policy is the public surface's only membership list (`[KD-3]`). It must name
  emails or an email domain. A rule admitting any email with a one-time PIN admits the internet.
- ~~`[C-4.2]` The Armadarr tests exercise the socket handoff, not the deployed Caddy policy. On
  the deployment, check that the owner is admitted and that a non-owner with network access,
  a request from the server itself, and a client-supplied identity header from an unauthorized
  caller are refused.~~
- `[C-4.3]` The Armadarr tests exercise the socket handoff, not the deployed Caddy route. On the
  deployment, check that an intended caller is admitted, that a request from the server itself
  and a caller tailscaled cannot authenticate are refused, and that a client-supplied
  `Tailscale-User` header does not replace the authenticated login.
- `[C-5.1]` If tailscaled is down, Caddy refuses private traffic. Armadarr does not provide a
  bypass.
- `[C-6]` The memory test sets `ARMADARR_DEV_LISTEN` for its child processes so `[CT-10]` of
  `docs/project_foundation.spec.md` keeps measuring the server without authentication.
- `[C-7.1]` If the server's Tailscale IPs change, update the host-origin exclusions in Caddy.
- `[C-8]` No test inspects the unit the NixOS module generates. On the deployment, check that
  `/run/armadarr-private.sock` is `root:caddy` with mode `0660`.
- `[C-9]` No test installs the client. On the deployment, check that each surface offers to
  install the app and that the installed app opens on Today on the admin host and on Requests
  through Access.
