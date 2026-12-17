---
title: Byparr
status: amended
author: Antoine Bouteiller
date: 2026-12-07
module:
  - app/backend/internal/config
  - app/backend/internal/integrations/byparr
  - app/backend/internal/integrations/indexerhttp
  - app/backend/internal/core/indexers
  - app/backend/internal/services/indexers
  - proto/armadarr/v1/indexers.proto
  - app/frontend/src/features/indexers
  - app/backend/cmd/armadarr
  - flake.nix
related:
  - docs/indexers/indexers.spec.md
  - docs/project_foundation.spec.md
---

## Why

EZTV and LimeTorrents can answer direct requests with a Cloudflare challenge. Armadarr uses one
Byparr endpoint for indexers instead of configuring a proxy per source. Subtitle providers use direct HTTPS.

## Design

- ~~`[PI-1]` Challenge handling belongs to the HTTP transport. Drivers receive an `*http.Client`
  and do not choose or call a solver.~~
- `[PI-1.1]` Challenge handling belongs to the HTTP transport. A driver declares whether its
  requests may reach the solver and never calls it. Byparr receives a credential only when the
  operator opted that source in.

| Decision                       | Choice                                                                                                                                                                                                                                                                                                                                                                                             | Rationale                                                                                                                                                                                 |
| ------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| ~~`[KD-1]` Startup config~~    | ~~Armadarr reads one optional endpoint from its process configuration. Changes take effect on restart. There is no proxy table, RPC, Settings page or per-source selector.~~                                                                                                                                                                                                                       | ~~The solver belongs to the deployment, not to an indexer or provider account.~~                                                                                                          |
| `[KD-1.1]` Startup config      | Armadarr reads one optional endpoint from its process configuration. Changes take effect on restart. There is no proxy table or Settings page. Indexer drivers without credentials use the solver. Subtitle provider accounts have a separate boundary (`docs/subtitles/providers.spec.md` `[KD-7.1]`). A Torznab feed uses it only when its `use_byparr` setting is on, and YggReborn never does. | The solver belongs to the deployment. It receives full request URLs, which carry the API keys and passkeys of authenticated sources.                                                      |
| ~~`[KD-2]` Companion process~~ | ~~The NixOS module can run the upstream Byparr image as an opt-in companion. It sets Armadarr's endpoint automatically when enabled. A deployment can instead point Armadarr at an existing instance.~~                                                                                                                                                                                            | ~~Armadarr does not launch the solver. Browser crashes, restarts and upgrades remain independent.~~                                                                                       |
| `[KD-2.1]` Companion process   | The NixOS module can run the upstream Byparr image as an opt-in companion on a fixed loopback port and sets Armadarr's endpoint to it. The module offers no endpoint or port option.                                                                                                                                                                                                               | Armadarr does not launch the solver. Browser crashes, restarts and upgrades remain independent. A configurable URL or port would have to be kept in step with the companion it points at. |
| `[KD-3]` Direct first          | The transport tries the site directly. It calls Byparr only for a challenged GET. A challenged non-GET, a missing endpoint or an unsuccessful solve fails as `blocked`.                                                                                                                                                                                                                            | Unchallenged requests do not use the browser.                                                                                                                                             |

## Outcome

- `[SO-1]` One Armadarr startup config enables Byparr for both domains. Unchallenged requests
  still work without it. The NixOS companion needs no manual environment setup.
  — demonstrated by `[VC-1.1]`, `[VC-3.1]`
- `[SO-2]` A challenged GET can return Byparr's response. Later requests to the same host can
  reuse its cookies and user agent. — demonstrated by `[VC-2]`
- `[SO-3]` Byparr never receives a YggReborn request, and receives a Torznab request only after
  the operator turns on that feed's switch. — demonstrated by `[VC-4]`, `[VC-5]`

## Contracts

### [CT-1] Startup configuration

Kind: config · Anchor: `app/backend/internal/config/config.go#loadByparr`, `flake.nix#services.armadarr.byparr`

| Variable                     | Default | Meaning                                                                                                               |
| ---------------------------- | ------- | --------------------------------------------------------------------------------------------------------------------- |
| `BYPARR_API_URL`             | Unset   | Absolute HTTP or HTTPS base URL without credentials, such as `http://127.0.0.1:8191`. Unset disables calls to Byparr. |
| `BYPARR_MAX_TIMEOUT_SECONDS` | `50`    | Positive integer solve budget in seconds. The caller's deadline still applies.                                        |

`config.Load` rejects invalid values. Startup does not require Byparr to be reachable. The
endpoint must be trusted because it receives the full URL of a challenged request.

The NixOS module in `flake.nix` maps `services.armadarr.byparr` to the service environment:

| Option   | Default | Effect                                                                                                                                                              |
| -------- | ------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `enable` | `false` | Run the upstream Byparr OCI image, pinned by digest, as a separate service published only on `127.0.0.1:8191`, and set `BYPARR_API_URL` to `http://127.0.0.1:8191`. |

The module leaves `BYPARR_MAX_TIMEOUT_SECONDS` unset so that the application owns the 50 s
default. Starting Armadarr does not depend on Byparr being healthy.

### [CT-2] HTTP transport

Kind: api · Anchor: `app/backend/internal/integrations/byparr/transport.go#NewTransport`

```go
// app/backend/internal/integrations/byparr/transport.go
var ErrBlocked error

func NewTransport(base http.RoundTripper, baseURL string, maxTimeout time.Duration) http.RoundTripper
```

`main` passes validated startup config to `NewTransport` and installs the result in the
solving client of `[CT-4]`. A nil `base` uses `http.DefaultTransport`. The
constructor does no I/O. The returned transport is safe for concurrent requests.

`RoundTrip` tries the request through `base` first. It clones the request before adding cached
cookies or a user agent. A request without a `User-Agent` gets a fixed desktop Chrome one, because
some sites answer Go's default with a plain `403` that is not a challenge. A solved host's
Byparr user agent replaces it. It returns ordinary responses and transport errors unchanged. If it
reads the body to detect a challenge, it preserves those bytes in an ordinary response. It
closes a challenged response before calling Byparr. The solver call uses `base`, not the wrapper,
so it cannot invoke itself.

```text
RoundTrip(req):
  resp, err := base.RoundTrip(clone(req) + cached cookies, user agent or browser default)
  if err ≠ nil or ¬challenge(resp)            → resp, err unchanged
  close(resp)
  if req.Method ≠ GET or no BYPARR_API_URL     → ErrBlocked
  sol, err := POST <BYPARR_API_URL>/v1 via base ([CT-3])
  if ctx cancelled or past deadline            → ctx error
  if err ≠ nil or ¬usable(sol)                 → ErrBlocked   # [CT-3]
  keep sol.cookies, sol.userAgent in memory
  return response built from sol
```

When a challenge has no usable solver response, the transport returns an error matching
`ErrBlocked` via `errors.Is`. The error keeps the challenged response's `Retry-After`, and
drivers map it to `blocked` with that delay. Caller cancellation and
caller deadline expiry preserve the request context error.

### [CT-3] Byparr API

Kind: boundary · Anchor: `app/backend/internal/integrations/byparr/transport.go#solve`

A `403` or `503` is a challenge if it has `cf-mitigated: challenge`, or both `Server: cloudflare`
and a body whose first 64 KiB contain `<title>Just a moment...</title>`. Detection stops reading
once the title appears.

```json
{ "cmd": "request.get", "url": "<request URL>", "maxTimeout": 50000, "returnOnlyCookies": false }
```

The transport sends one JSON `POST` to `<BYPARR_API_URL>/v1` for the challenged request. It
sends the configured budget in milliseconds and uses the request context for cancellation. It
requests the page body explicitly so the result does not depend on Byparr's defaults.

The transport requires a successful HTTP status and a JSON envelope with `status: "ok"` and a usable
`solution` whose `url` has the request's scheme and host, so a browser redirect cannot pass off
another origin's page. It builds an `http.Response` from `solution.status`, `solution.headers` and
`solution.response`. It uses `solution.contentType` when present and does not copy headers that
would describe compression or framing of the original body. Non-2xx responses, invalid JSON,
`status: "error"` and missing page data fail as `ErrBlocked`.

The transport keeps `solution.cookies` and `solution.userAgent` in memory. It only replays them
to the solved host and respects cookie scope and expiry. It does not save them in the database.

### [CT-4] Source selection

Kind: api · Anchor: `app/backend/internal/core/indexers/driver.go#SolverUser`, `app/backend/internal/core/indexers/call.go#open`, `app/frontend/src/features/indexers/indexer-dialog.svelte`

```go
// app/backend/internal/core/indexers/driver.go
type Clients struct {
	Direct  *http.Client
	Solving *http.Client // asks Byparr when a GET is challenged
}

// SolverUser is implemented by drivers whose requests may reach the solver.
type SolverUser interface {
	UsesSolver(settings json.RawMessage) bool
}
```

`indexers.New` and the indexer service take `Clients`. The domain opens a driver with `Solving`
only when the driver implements `SolverUser` and returns true for the row's settings, and with
`Direct` otherwise. EZTV, Knaben, LimeTorrents and Nyaa return true. Torznab returns its
`use_byparr` setting, which is off by default. YggReborn does not implement `SolverUser`.
`GetTorznabCategories` uses `Solving` only when its request sets `use_byparr`.

The Torznab dialog has a **Solve challenges with Byparr** switch, off for a new feed. Its hint
says that Byparr then receives the feed URL with its API key. The dialog saves the switch as
`use_byparr` and sends it with each category lookup.

## Acceptance

- ~~`[VC-1]` Without `BYPARR_API_URL`, an unchallenged request succeeds and a challenged GET
  returns `ErrBlocked`. With a stub Byparr URL and a 35 s budget in the startup environment,
  challenged requests from clients for both domains reach the stub with `maxTimeout: 35000`.
  — demonstrates `[SO-1]`~~
- `[VC-1.1]` Without `BYPARR_API_URL`, an unchallenged request succeeds and a challenged GET
  returns `ErrBlocked`. With a stub Byparr URL and a 35 s budget in the startup environment,
  challenged requests from the indexer clients reach the stub with `maxTimeout: 35000`. For subtitle providers, both
  clients stay direct in the server (`docs/subtitles/providers.spec.md` `[VC-6.1]`). — demonstrates `[SO-1]`
- `[VC-2]` A stub Byparr returns page P, cookie C and user agent U for a challenged GET. The
  first GET returns P. The second goes directly with C and U. A challenged POST returns
  `ErrBlocked` without invoking the stub. A stub that returns HTTP 408, invalid JSON, or
  `status: "error"` produces `ErrBlocked`. — demonstrates `[SO-2]`
- ~~`[VC-3]` Evaluating the NixOS module with neither Byparr option set creates no companion and
  leaves `BYPARR_API_URL` unset. Enabling the companion sets it to `http://127.0.0.1:8191` and
  publishes the solver only on loopback. Setting an existing URL with the companion disabled
  sets the environment variable without creating the companion. — demonstrates `[SO-1]`~~
- `[VC-3.1]` Evaluating the NixOS module without `byparr.enable` creates no companion and leaves
  `BYPARR_API_URL` unset. Enabling the companion sets it to `http://127.0.0.1:8191` and publishes
  the solver only on `127.0.0.1:8191`. — demonstrates `[SO-1]`

- `[VC-4]` The domain opens a stub driver with `Solving` only when it implements `SolverUser` and
  returns true for the row's settings. `yggreborn.Driver` does not implement `SolverUser`, and
  the Torznab driver returns its `use_byparr`. With a stub Byparr in the startup environment, a
  challenged Torznab test without `use_byparr` returns `blocked` without reaching the stub. After
  an update sets `use_byparr`, `ListIndexers` returns it and the test reaches the stub.
  `GetTorznabCategories` reaches the stub only when its request sets `use_byparr`. —
  demonstrates `[SO-3]`
- `[VC-5]` The Torznab dialog's stories show the Byparr switch off for a new feed, and switching
  it on sends `use_byparr` in the category lookup and in the saved settings. — demonstrates
  `[SO-3]`

## Caveats

- `[C-1]` Byparr's API compatibility and whether sites accept its cookies from Go's TLS
  fingerprint need live qualification. A host that challenges again triggers another solve.
- `[C-2]` A challenged torrent-file download is unsupported because Byparr returns the body as
  text.
- `[C-3]` No test evaluates the NixOS module, so `[VC-3.1]` is checked by hand. On the deployment,
  check that `BYPARR_API_URL` is set only when Byparr is enabled, and that the companion listens
  only on `127.0.0.1:8191`.
