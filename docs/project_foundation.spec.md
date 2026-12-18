---
title: Project Foundation
status: amended
author: Antoine Bouteiller
date: 2026-11-27
module:
  - app/backend
  - app/frontend
  - proto
  - go.mod
  - flake.nix
  - justfile
  - README.md
  - .golangci.yml
  - buf.yaml
  - buf.gen.yaml
  - package.json
  - pnpm-workspace.yaml
  - vite.config.ts
  - knip.ts
related:
  - docs/download_clients.spec.md
  - docs/database_schema.spec.md
  - docs/styling.spec.md
  - docs/authentication.spec.md
---

## Why

Armadarr replaces the \*arr stack and Autoscan with one Go server and a Svelte client. Most of its
work is long-running background work against flaky outside services: polling download clients,
syncing indexers, and scanning libraries. Before the first feature lands, the project needs a fixed
layout, one database access path, one way to run background work, and one API contract that the
server and the browser both compile against. Without these, each feature would invent its own.

- `[G-1]` Make the owner and role of every source module clear from its path.
- ~~`[G-2]` Give every domain one database access path behind interfaces it owns, so another
  database means another implementation of those interfaces and no change to their callers.~~
- `[G-2.1]` Give every domain one database access path, its store, so another database changes
  the store's internals and none of its callers.
- `[G-3]` Run recurring and per-key background work under a context owned by the process, so
  shutdown stops it.
- `[G-4]` Generate the server and browser sides of the API from one definition, so a contract
  change that one side does not follow fails to compile.
- `[G-5]` Hold the server to a memory budget measured against the real composition root, so a
  change that grows its memory fails a test before it reaches the host.
- ~~`[NG-1]` Authentication on the admin API. Deployment keeps it reachable only over Tailscale.~~
  `docs/authentication.spec.md` authenticates both surfaces.
- `[NG-2]` An ORM or query builder. Queries are SQL files.
- `[NG-3]` Supporting a second database now. Only PostgreSQL ships.
- `[NG-4]` Reusing Autoscan's TypeScript code. Each Autoscan feature is re-implemented in Go under
  its own spec.

## Design

- `[PI-1]` One owner per module: a package lives in the narrowest partition that owns its
  responsibility.
- `[PI-2]` The context owns lifetime: every goroutine, connection and server started by the
  process is tied to the root context in `app/backend/cmd/armadarr` and waited for before `run` returns.
- ~~`[PI-3]` Dialect at the edge: only `app/backend/internal/database` and the Postgres store packages know the
  driver. Everything else depends on store interfaces.~~
- `[PI-3.1]` Dialect at the edge: only `app/backend/internal/database` and the domain packages under
  `app/backend/internal/core` know the driver. Services and everything else see domain types.
- `[PI-4]` Contract first: an API change starts in `proto/`, and both sides regenerate from it.

| Decision                      | Choice                                                                                                                                                                                                                                                                                                                                                                                                                  | Rationale                                                                                                                                                                                                                                                      |
| ----------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `[KD-1]` Source partitions    | The tree in `[CT-1.1]`: the Go server under `app/backend/`, the client under `app/frontend/`, the contract under `proto/`. `go.mod` sits at the root.                                                                                                                                                                                                                                                                   | Each app is found under `app/`. A root `go.mod` lets `app/frontend/embed.go` embed the client build, which a module rooted at `app/backend` could not reach. `app/backend/internal/` keeps the server packages private to `app/backend`.                       |
| ~~`[KD-2]` Database access~~  | ~~A `pgxpool.Pool` from `app/backend/internal/database`. Each domain declares a `Store` interface in its own types, and its `postgres/` subpackage implements it (`[CT-2]`).~~                                                                                                                                                                                                                                          |                                                                                                                                                                                                                                                                |
| `[KD-2.1]` Database access    | A `pgxpool.Pool` from `app/backend/internal/database`. Each domain's `Store` is a concrete type over the pool. Its sqlc output sits in the domain's `internal/sqlc`, so nothing outside the domain reaches the queries or their rows (`[CT-2.1]`).                                                                                                                                                                      | Go's `internal` rule enforces `[PI-3.1]` at compile time. Only PostgreSQL ships (`[NG-3]`) and tests run real SQL (`[KD-8.1]`), so an interface would have one implementation and no fake. pgx is the most complete PostgreSQL driver for Go and needs no cgo. |
| ~~`[KD-3]` Typed queries~~    | ~~Queries are SQL in `app/backend/internal/domains/<name>/postgres/queries.sql`. sqlc generates their Go functions and row types, using the migrations as the schema.~~                                                                                                                                                                                                                                                 |                                                                                                                                                                                                                                                                |
| ~~`[KD-3.1]` Typed queries~~  | ~~Queries are SQL in `app/backend/internal/core/<domain>/queries.sql`. sqlc generates their Go functions and row types into the domain's `internal/sqlc`, using the migrations as the schema.~~                                                                                                                                                                                                                         | ~~Column drift fails code generation, not a runtime decode.~~                                                                                                                                                                                                  |
| `[KD-3.2]` Typed queries      | Queries are SQL in `app/backend/internal/core/<domain>/queries.sql`. sqlc generates their Go functions and row types into the domain's `internal/sqlc`, using the migrations as the schema. golangci-lint's `forbidigo` rejects `Query`, `QueryRow`, `Exec`, `SendBatch` and `CopyFrom` on a pgx pool, connection or transaction outside generated code, tests and `app/backend/internal/database`.                     | Column drift fails code generation, not a runtime decode. The lint keeps inline SQL from bypassing that check.                                                                                                                                                 |
| `[KD-4]` Migrations           | goose over SQL files embedded from `app/backend/internal/database/migrations/` (`[CT-4.1]`). They run at startup under a PostgreSQL advisory lock.                                                                                                                                                                                                                                                                      | The binary carries its migrations. The lock makes concurrent starts safe.                                                                                                                                                                                      |
| `[KD-5]` Background work      | `app/backend/internal/task` runs a recurring task until its context ends (`[CT-5]`). Per-key tasks run in a `task.Group` owned by the type that keys them, such as a domain's queue.                                                                                                                                                                                                                                    | One runner gives every task the same failure, panic and shutdown behavior. `testing/synctest` tests the timing without real waits.                                                                                                                             |
| ~~`[KD-6]` Feature shape~~    | ~~A feature package exports a constructor that takes its dependencies as arguments and returns its Connect handler and, when it has background work, a `Run(ctx)` method.~~                                                                                                                                                                                                                                             |                                                                                                                                                                                                                                                                |
| `[KD-6.1]` Service shape      | A service package exports a constructor that takes its dependencies as arguments and returns its Connect handlers and, when it has background work, a `Run(ctx)` method. A domain type with background work, such as a queue, has the same `Run(ctx)`.                                                                                                                                                                  | `app/backend/cmd/armadarr` wires every domain and service explicitly. There is no registry and no `init()` side effect.                                                                                                                                        |
| `[KD-7]` Configuration        | `config.Load` reads the environment once at startup into a struct passed down by value. A secret `X` is also accepted as a file path in `X_FILE`.                                                                                                                                                                                                                                                                       | Matches Autoscan's `*_FILE` convention for NixOS secret files, without global state.                                                                                                                                                                           |
| ~~`[KD-8]` Test databases~~   | ~~Each test gets a database cloned from a migrated template.~~                                                                                                                                                                                                                                                                                                                                                          |                                                                                                                                                                                                                                                                |
| `[KD-8.1]` Test databases     | `dbtest` starts a disposable PostgreSQL cluster and gives each test its own database (`[CT-12]`).                                                                                                                                                                                                                                                                                                                       | Tests run real SQL in parallel without a separate database service in CI.                                                                                                                                                                                      |
| ~~`[KD-9]` Source rules~~     | ~~golangci-lint and the `vp check` lint config enforce the rules in `[CT-9]`. Each feature gets a `depguard` rule that denies its sibling features when it is created.~~                                                                                                                                                                                                                                                |                                                                                                                                                                                                                                                                |
| `[KD-9.1]` Source rules       | golangci-lint and the `vp check` lint config enforce the rules in `[CT-9]`. Each service gets a `depguard` rule that denies its sibling services when it is created.                                                                                                                                                                                                                                                    | The rules hold without review discipline, and an editor shows a break as it is typed.                                                                                                                                                                          |
| `[KD-10]` API contract        | Connect RPC defined in `proto/`. `buf generate` writes Go handlers and clients to `app/backend/internal/gen` and a TypeScript client to `app/frontend/src/gen` (`[CT-7]`).                                                                                                                                                                                                                                              | Both sides compile against one definition. Connect works over HTTP/1.1, including server streaming, so the browser needs no gRPC-Web proxy.                                                                                                                    |
| ~~`[KD-11]` Client~~          | ~~A Svelte 5 single-page app built by Vite+ into `app/frontend/dist/client` and embedded into the binary through `app/frontend/embed.go` (`[CT-8]`).~~                                                                                                                                                                                                                                                                  | ~~One static binary serves the client and the API. Vite+ provides the build, tests, formatting and linting.~~                                                                                                                                                  |
| `[KD-11.1]` Client            | A SvelteKit single-page app: `ssr = false` in the root layout, and `@sveltejs/adapter-static` writes `app/frontend/dist/client` with an `index.html` fallback page. `app/frontend/embed.go` embeds it into the binary (`[CT-8.2]`).                                                                                                                                                                                     | SvelteKit owns routing, layouts, error pages and route-level `load` functions, which later carry auth guards, so the client keeps no router of its own. The client is static files, so one binary still serves it.                                             |
| `[KD-14]` Client tests        | A component's tests are play functions in its `*.stories.svelte`, which Vitest runs in headless Chromium through Storybook's Vitest plugin. Code without a DOM is tested in `*.test.ts` under Node. The dev shell provides Chromium from nixpkgs' `playwright-driver`.                                                                                                                                                  | Dialogs, focus, layout and themes only behave as shipped in a real browser. A story is both the visual catalogue and its test.                                                                                                                                 |
| `[KD-12]` Memory              | The server sets a 256 MiB Go memory limit unless `GOMEMLIMIT` is set. An opt-in test measures the server in fresh processes against an idle and a peak budget (`[CT-10]`).                                                                                                                                                                                                                                              | PostgreSQL runs in its own process, so the server's memory is almost all Go heap, which the limit and `runtime/metrics` both see. Peak RSS covers a process's whole life, which is why each run gets a fresh process.                                          |
| `[KD-13]` Credentials at rest | Domain stores seal every stored credential with AES-256-GCM under a key derived from `ARMADARR_ENCRYPTION_KEY`, which serves no other purpose. The associated data names the value's table, column and row (`[CT-11]`).                                                                                                                                                                                                 | A database dump or backup holds no usable credential without the key file. qui seals its credentials the same way but derives the key from its session secret, so changing that secret makes every stored credential unreadable.                               |
| `[KD-15]` Backend layers      | `app/backend/internal/core/<domain>` holds each domain of `docs/database_schema.spec.md` `[CT-2]`: its store, its types, and the logic and tasks that more than one service uses. `app/backend/internal/services/<feature>` holds what one client feature uses: its Connect handlers and the logic and tasks only it needs. It has the name of `app/frontend/src/features/<feature>`. Services never import each other. | A domain's place does not depend on how many features use it. One name leads to a feature on both sides. Logic two services need has one home, without calls between services.                                                                                 |

## Outcome

- ~~`[SO-1]` Domains read and write PostgreSQL through store interfaces, with query results typed by
  sqlc and driver errors translated into domain errors. — demonstrated by `[VC-1.1]`~~
- `[SO-1.1]` Domains read and write PostgreSQL through their stores, with query results typed by
  sqlc and driver errors translated into domain errors. — demonstrated by `[VC-1.1]`
- `[SO-2]` A store method that fails halfway leaves no partial write. — demonstrated by `[VC-2.1]`
- ~~`[SO-3]` Startup applies pending migrations once before the HTTP server listens, even when two
  processes start together. — demonstrated by `[VC-3]`~~
- `[SO-3.1]` Startup connects to PostgreSQL over a Unix socket before serving HTTP. It starts with
  no migrations and applies any pending migrations once, even when two processes start together.
  — demonstrated by `[VC-3.1]`, `[VC-11]`
- `[SO-4]` A recurring task survives a failed or panicking run and stops when its context ends. —
  demonstrated by `[VC-4]`
- ~~`[SO-5]` The NixOS module passes PostgreSQL settings and a password file to the service. —
  demonstrated by `[VC-5]`~~
- ~~`[SO-5.1]` The NixOS module passes PostgreSQL settings, a password file and an encryption key
  file to the service. — demonstrated by `[VC-5.1]`~~
- `[SO-6]` The browser and the server reach each other only through clients generated from
  `proto/`. — demonstrated by `[VC-6.1]`
- ~~`[SO-7]` One binary serves the client and the API, and exposes no directory listing. —
  demonstrated by `[VC-7]`~~
- `[SO-7.1]` One binary serves the client and the API. Loading any client route serves the client
  page, and no directory is listed. — demonstrated by `[VC-7.1]`
- `[SO-8]` A source file that breaks a rule in `[CT-9]` fails `just check` with its path and the
  rule. — demonstrated by `[VC-8]`
- `[SO-9]` The server keeps its Go memory under a limit the operator can override, and `just memory`
  fails when it exceeds its budget. — demonstrated by `[VC-9]`
- `[SO-10]` Stored credentials are sealed. A sealed value opens only under the key and in the cell
  it was sealed for. — demonstrated by `[VC-10]`, `[VC-12]`
- `[SO-11]` Under systemd, the service becomes active only once it can serve, so a startup that
  fails fails `systemctl start` and the deployment. — demonstrated by `[VC-13]`

## Contracts

### [CT-1.1] Source layout and import rules

Kind: boundary · Anchor: `.golangci.yml`

~~`[CT-1]` split the backend into `domains/<name>`, with a `postgres/` subpackage implementing
each domain's `Store` interface, and `features/<name>`.~~

```text
app/
├── backend/
│   ├── cmd/armadarr/            composition root: config, database, migrations, domains, services, HTTP server
│   └── internal/
│       ├── auth/                caller identity for the public and private listeners
│       ├── config/              environment and secret files
│       ├── core/<domain>/       one domain: its types, its store, and the logic and tasks several services share
│       │   ├── queries.sql      the domain's SQL
│       │   └── internal/sqlc/   sqlc output, importable only by the domain
│       ├── database/            pgx pool, migrator, migrations/*.sql, dbtest/ for tests
│       ├── integrations/<vendor>/ vendor HTTP clients and their response types
│       ├── secrets/             credential encryption for the domain stores
│       ├── server/              HTTP composition: /api and the client
│       ├── services/<feature>/  Connect handlers, logic and tasks of one client feature
│       ├── task/                background task runner
│       └── gen/                 written by buf generate
└── frontend/                    pnpm workspace package: package.json, vite.config.ts (build and tests), tsconfig.json
    ├── .storybook/              Storybook configuration and story helpers
    ├── static/                  files served as they are, such as the favicon
    ├── src/
    │   ├── app.html             document shell
    │   ├── routes/              SvelteKit routes: screens compose components, no styling
    │   ├── components/          app shell, navigation, components several features share, and ui/<category>/<component>/ (the design system)
    │   ├── features/<feature>/  one feature's components, API calls and state
    │   ├── lib/                 browser services in client/, and code without a DOM that several features share
    │   ├── styles/              tokens, global CSS, fonts
    │   └── gen/                 written by buf generate
    └── embed.go                 embeds dist/client
proto/armadarr/v1/               API contract
vendor/                          Go modules written by go mod vendor
go.mod                           one Go module for app/backend and app/frontend/embed.go
package.json                     pnpm workspace root, with pnpm-workspace.yaml, pnpm-lock.yaml and knip.ts
vite.config.ts                   format, lint and staged-file rules for the whole repository
```

| Code                                                                              | May not import                                                                              |
| --------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------- |
| `app/backend/internal/integrations`                                               | `app/backend/internal/core`, `app/backend/internal/services`, `app/backend/internal/server` |
| `app/backend/internal/core`                                                       | `app/backend/internal/services`, `app/backend/internal/server`                              |
| `app/backend/internal/services/X`                                                 | `app/backend/internal/services/Y`                                                           |
| everything except `app/backend/internal/database` and `app/backend/internal/core` | `github.com/jackc/pgx`                                                                      |
| `app/frontend/src`                                                                | a path two or more directories up; use `@/`                                                 |

Go packages are single lowercase words, and Go files are snake_case. The client's files and
folders are kebab-case, except SvelteKit's route files (`+page.svelte`, `+layout.ts`,
`+error.svelte`) and the code `buf generate` writes to `app/frontend/src/gen`.
Tests sit beside the code they test: `_test.go` for Go, and for the client `*.test.ts` and the
play functions of `*.stories.svelte` (`[KD-14]`).

### [CT-2.1] Database pool and stores

Kind: api · Anchor: `app/backend/internal/database/database.go#Open`

~~`[CT-2]` declared each domain's `Store` as an interface, implemented by
`domains/<name>/postgres.New`.~~

```go
// app/backend/internal/database/database.go
func Open(ctx context.Context, cfg config.Postgres) (*pgxpool.Pool, error)

// app/backend/internal/core/<domain>/store.go
type Store struct{ /* pool and sqlc queries */ }

func NewStore(pool *pgxpool.Pool) *Store
```

- Store methods take and return the domain's types, never sqlc rows. sqlc writes
  `app/backend/internal/core/<domain>/internal/sqlc` from the domain's `queries.sql`, and Go rejects
  an import of it from outside `core/<domain>`.
- A store method is atomic. A method with several writes runs them in one `pgx.BeginFunc`
  transaction.
- The Postgres store translates SQLSTATE `23505` into the domain's conflict error and no rows into
  its not-found error. Callers never inspect pgx errors.
- `app/backend/cmd/armadarr` closes the pool after the HTTP server and every task have stopped.

### [CT-3.1] Database configuration

Kind: config · Anchor: `app/backend/internal/config/config.go#loadPostgres`, `flake.nix`

~~`[CT-3]` allowed a host name or Unix socket directory as `POSTGRES_HOST`.~~

| Variable            | Required | Meaning                                                                       |
| ------------------- | -------- | ----------------------------------------------------------------------------- |
| `POSTGRES_HOST`     | yes      | Absolute path to the directory containing the PostgreSQL Unix socket.         |
| `POSTGRES_PORT`     | no       | The port number in the socket filename `.s.PGSQL.<port>`. Defaults to `5432`. |
| `POSTGRES_DATABASE` | yes      | Database name.                                                                |
| `POSTGRES_USERNAME` | yes      | Database role.                                                                |
| `POSTGRES_PASSWORD` | no       | Read from the file named by `POSTGRES_PASSWORD_FILE` when that is set.        |

`config.Load` requires `POSTGRES_HOST` to start with `/` and contain no commas. `database.Open`
uses only that Unix socket, without a TCP fallback, and verifies the connection before returning
success, even if there are no migrations. `PG*` environment variables do not override these
settings. A value read from a `*_FILE` file loses its trailing CR and LF bytes.

`services.armadarr` in `flake.nix` gains `postgres.{host,port,database,user}` and
`secrets.postgresPasswordFile`, mapped onto these variables. The deployment provisions the
database and grants the service account socket access and a database role that can run migrations.
The unit starts after `postgresql.service` and `postgresql-setup.service` when they exist.

### [CT-4.1] Migrations

Kind: api · Anchor: `app/backend/internal/database/migrate.go#Migrate`

~~`[CT-4]` embedded `migrations/*.sql` directly.~~

```go
// app/backend/internal/database/migrate.go
//go:embed all:migrations
var migrations embed.FS

// Migrate applies pending migrations while holding a session advisory lock.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error

// MigrateFS applies the migrations in fsys as Migrate does. Tests pass fixture migrations.
func MigrateFS(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS) error
```

Migrations run on dedicated connections that close afterwards, so session state a migration sets
never reaches the application pool. `app/backend/cmd/armadarr` calls `Migrate` through a
package variable that its startup tests replace with fixture migrations.

The directory contains a tracked `.gitkeep` so the binary builds before the first production
migration lands. With no SQL files, `Migrate` succeeds without changing the database. A migration
is one file `app/backend/internal/database/migrations/<NNNNN>_<name>.sql` with goose `Up`
annotations. Migrations are append-only and have no `Down` section. sqlc reads the same production
SQL as its schema.

The Nix build includes the entire `migrations/` directory in its Go sources. Migration fixtures
are test-only and are not embedded in the shipped binary.

### [CT-5] Background tasks

Kind: api · Anchor: `app/backend/internal/task/task.go#Run`, `app/backend/internal/task/group.go#Group`

```go
// app/backend/internal/task/task.go
type Task struct {
	Name    string
	Every   time.Duration                 // wait after a successful run
	Backoff func(failures int) time.Duration // wait after the nth consecutive failure; nil means Every
	Run     func(ctx context.Context) error
}

// Run runs t until ctx is done.
func Run(ctx context.Context, t Task)

// Group runs at most one task per key.
type Group[K comparable] struct{ /* … */ }
func NewGroup[K comparable](ctx context.Context) *Group[K]
func (g *Group[K]) Start(key K, t Task) // stops the task already running under key first
func (g *Group[K]) Stop(key K)
func (g *Group[K]) Wait()               // returns once ctx is done and every task has returned
```

- `Run` calls `t.Run` once at once, then again each time the wait after the previous call ends.
  Calls never overlap.
- An error or a panic in one call is logged with `Name` and counted as a failure. The next call is
  still scheduled.
- When `ctx` ends, the call in progress sees its context cancelled, and nothing more is scheduled.
  `Run` returns after that call returns, without logging or counting an error it returned.
- `Run` panics when a wait, `Every` or the result of `Backoff`, is not positive.
- A task must not call `Start` or `Stop` on its own group: both wait for the replaced task to
  return while holding the group's lock.

### [CT-6.3] Startup order

Kind: invariant · Anchor: `app/backend/cmd/armadarr/main.go#run`, `app/backend/cmd/armadarr/notify.go#notifyReady`, `flake.nix#nixosModules.default`

~~`[CT-6.2]` started serving without telling systemd, so the unit was active before migrations ran.~~

~~`app/backend/cmd/armadarr` applies the memory limit (`[CT-10]`), loads the configuration, opens the pool, runs `Migrate`, builds domains and
features, starts their tasks, then starts the HTTP server. A migration failure exits the process
before the server listens. On `SIGINT` or `SIGTERM`, the server shuts down within 30 s, the tasks
stop, and then the pool closes.~~

~~`[CT-6.1]` A migration failure exits the process before any server listens.~~

`app/backend/cmd/armadarr` applies the memory limit (`[CT-10]`), loads the configuration, opens the
pool, runs `Migrate`, builds domains and services, and starts their tasks before serving HTTP on
either listener (`docs/authentication.spec.md` `[CT-1]`). A database connection or migration error
exits the process without serving HTTP. Systemd may already have bound the private socket.
On `SIGINT` or `SIGTERM`, the servers shut down within 30 s, the tasks stop, and then the pool
closes.

When `NOTIFY_SOCKET` is set, `run` sends `READY=1` to it after the listeners are open and the
download queue is ready, and before serving HTTP. A failed send exits like a migration error. The
NixOS unit is `Type=notify` with `Restart=on-failure` and `RestartSec=5s`, so a process that exits
before `READY=1` fails its start instead of showing as active.

### [CT-7] API contract

Kind: boundary · Anchor: `proto/armadarr/v1/health.proto`, `buf.gen.yaml`

- Services live in `proto/armadarr/v1/` and pass `buf lint` with the `STANDARD` rules.
- `buf generate` writes Go messages and Connect handlers to `app/backend/internal/gen` and a TypeScript client
  to `app/frontend/src/gen`. Generated code is committed, and CI fails when regenerating changes it.
- The server mounts every Connect handler under `/api`. The browser's transport uses the base URL
  `/api`.
- Handlers report failures with Connect codes: `InvalidArgument`, `NotFound`, `AlreadyExists`,
  `Unavailable` and `Internal`.

### [CT-8.2] Client build and serving

Kind: api · Anchor: `app/backend/internal/server/server.go#Public`, `app/backend/internal/server/server.go#Private`, `app/frontend/embed.go#Client`

```go
// app/backend/internal/server/server.go
func Public(client fs.FS, v auth.Verifier, services []Service) http.Handler
func Private(client fs.FS, v auth.Verifier, services []Service) http.Handler
```

- ~~`/api/` routes to the Connect handlers. A feature's handler is added here when the feature lands
  (`[KD-6]`).~~
- `/api/` routes to the Connect handlers mounted on that listener. A service package's handlers
  join the service list that `app/backend/cmd/armadarr` passes to both when the service lands
  (`[KD-6.1]`).
  `docs/authentication.spec.md` `[CT-1]` and `[CT-2.1]` decide which listener mounts it and how each
  authenticates.
- ~~Any other path serves the file of that name from `client`, `/` serves `index.html`, and a
  directory or a missing file answers 404.~~
- Any other path serves the file of that name from `client`. `/`, and a path without an extension
  that names no file, serve `index.html`, so the client's router renders the route. A directory, or
  a missing path with an extension, answers 404, so a stale asset does not receive HTML.
- `pnpm build`, run in `app/frontend`, writes the client to `app/frontend/dist/client`. A binary built before it serves no client
  and logs a warning at startup.
- In development, `pnpm dev` serves the client with hot reload and proxies `/api` to the Go server's
  development listener on port 3000 (`docs/authentication.spec.md` `[KD-6]`).

### [CT-9] Source rules

Kind: invariant · Anchor: `.golangci.yml`, `vite.config.ts`

| Rule                                                                                               | Go                           | Client                  |
| -------------------------------------------------------------------------------------------------- | ---------------------------- | ----------------------- |
| The import rules in `[CT-1.1]`                                                                     | `depguard`                   | `no-restricted-imports` |
| ~~File names are snake_case~~                                                                      | ~~revive `filename-format`~~ | ~~`filename-case`~~     |
| Go file names are snake_case                                                                       | revive `filename-format`     |                         |
| Client file names are kebab-case                                                                   |                              | `filename-case`         |
| A file has at most 800 lines                                                                       | revive `file-length-limit`   | `max-lines`             |
| A package name is one lowercase word, not `util`, `utils`, `common`, `shared`, `helpers` or `misc` | revive `package-naming`      |                         |

revive keeps its default rules next to these (`enable-default-rules`).

### [CT-10] Memory limit and budget

Kind: config · Anchor: `app/backend/cmd/armadarr/main.go#applyMemoryLimit`,
`app/backend/cmd/armadarr/memory_test.go#TestMemoryBudget`

| Variable          | Meaning                                                                                  |
| ----------------- | ---------------------------------------------------------------------------------------- |
| `GOMEMLIMIT`      | Go memory limit. When unset, the server sets 256 MiB and logs which limit applies.       |
| `ARMADARR_MEMORY` | set to `1` to run `TestMemoryBudget`, which `just memory` does; the test skips otherwise |

`TestMemoryBudget` runs `TestMemoryChild` in 3 fresh processes. Each sets `ARMADARR_DEV_LISTEN` to a
free loopback address and port and starts `run` against its own disposable database (`[CT-12]`).
It waits for the health check, sends 200 health checks and 200 client page requests, idles 10 s,
then collects garbage, returns free memory to the OS with `debug.FreeOSMemory` and measures.
The test fails when the median of the 3 runs exceeds a budget:

| Measure                                                                               | Budget |
| ------------------------------------------------------------------------------------- | ------ |
| Go memory held at idle: `/memory/classes/total` minus `/memory/classes/heap/released` | 32 MiB |
| Peak RSS of the process, from `getrusage`                                             | 64 MiB |

A feature that adds state, caches or background work extends the child's load so the measurement
exercises it. A feature that needs more memory raises a budget in the same change.

### [CT-11] Credential encryption

Kind: api · Anchor: `app/backend/internal/secrets/cipher.go#New`

```go
// app/backend/internal/secrets/cipher.go
type Cipher struct{ /* … */ }

// New derives an AES-256-GCM key from key with HKDF-SHA256 and the info "armadarr credentials v1".
// It fails when key is shorter than 32 bytes.
func New(key []byte) (*Cipher, error)

// Seal returns "v1:" and the standard base64 of a random nonce followed by the ciphertext.
func (c *Cipher) Seal(plaintext []byte, aad string) string

// Open fails with ErrUndecryptable for a wrong key, a wrong aad or a malformed value.
func (c *Cipher) Open(sealed, aad string) ([]byte, error)

var ErrUndecryptable = errors.New("stored credential cannot be decrypted")
```

| Variable                  | Required | Meaning                                                                                        |
| ------------------------- | -------- | ---------------------------------------------------------------------------------------------- |
| `ARMADARR_ENCRYPTION_KEY` | yes      | at least 32 bytes, read from the file named by `ARMADARR_ENCRYPTION_KEY_FILE` when that is set |

- `aad` is `<table>.<column>:<row key>`, such as `download_clients.secrets:<id>`, so a value
  copied to another row or column fails to open.
- Only the domain stores call the cipher. A store holding credentials takes the `*Cipher` as a
  second argument to `NewStore` (`[CT-2.1]`). Its callers see plaintext.
- `config.Load` fails when the key is missing or shorter than 32 bytes. `just dev` and the test
  helpers set a fixed development key.
- `services.armadarr` in `flake.nix` gains `secrets.encryptionKeyFile`, mapped onto
  `ARMADARR_ENCRYPTION_KEY_FILE`.

### [CT-12] Development and test databases

Kind: boundary · Anchor: `app/backend/internal/database/dbtest/dbtest.go#Main`

- The developer provisions a local development database and supplies the connection settings from
  `[CT-3.1]` before running `just dev`. The command does not provision PostgreSQL. It keeps
  `ARMADARR_DEV_LISTEN=127.0.0.1:3000` and uses the fixed development key only with the development
  database. `README.md` documents the prerequisites.
- The Nix dev shell provides `sqlc`, `initdb` and `pg_ctl`. A `TestMain` helper in
  `app/backend/internal/database/dbtest` starts a disposable PostgreSQL cluster with TCP disabled
  and a private Unix socket directory. The default test database is a clone of a migrated
  template. Migration and startup tests can request an unmigrated database. The cluster stops and
  its directory is removed when the test binary exits, even when it is killed or times out.
- Each domain's store tests own `[VC-1.1]` and `[VC-2.1]`. Startup and memory
  tests run the real composition root with disposable database settings, a test key and the
  listener configuration each case requires. Missing tooling fails the database tests rather than
  skipping them. The Nix build includes the PostgreSQL tools and fixtures its Go check phase uses.

## Acceptance

- ~~`[VC-1]` Given the test cluster and a domain with a unique name column, its Postgres store
  inserts a value and reads back the same value. Inserting the name a second time returns the
  domain's conflict error, and `errors.As` finds no pgx error in it. — demonstrates `[SO-1]`~~
- `[VC-1.1]` Given the test cluster, the store of the first domain with a unique column
  inserts a value and reads back the same value. Inserting a duplicate returns the domain's
  conflict error, and `errors.As` finds no pgx error in it. — demonstrates `[SO-1.1]`
- ~~`[VC-2]` Given a store method that writes two rows and fails on the second, neither row exists
  afterwards. — demonstrates `[SO-2]`~~
- `[VC-2.1]` Given the first domain store method that writes two rows, when the second write
  fails, neither row exists afterwards. — demonstrates `[SO-2]`
- ~~`[VC-3]` Given an empty database, two `Migrate` calls started together record each migration
  once. Given the application started on an empty database, the health check answers only after
  every migration is recorded. — demonstrates `[SO-3]`~~
- `[VC-3.1]` With a fresh disposable database and no production migrations, the application
  answers the health check. With an unavailable socket, it exits with an error naming the socket.
  With a
  test-only migration, start a second migrator while the first is applying the fixture. Both calls
  succeed, and the fixture's change is applied and recorded once. In the startup test, hold a
  fixture migration open after it starts. Neither listener serves HTTP while it is pending. After
  releasing it, the health check succeeds and the test reads the fixture's committed change.
  A failing fixture makes it exit with the migration error. — demonstrates `[SO-3.1]`
- `[VC-4]` Under `testing/synctest`, a task with `Every: 10s` whose first call returns an error,
  whose second call panics and whose later calls succeed is called at 0 s, 10 s and 20 s.
  Cancelling its context at 25 s makes `Run` return with three calls recorded. — demonstrates
  `[SO-4]`
- ~~`[VC-5]` `nix flake check` evaluates a NixOS configuration with `services.armadarr.postgres`
  and `secrets.postgresPasswordFile` set, and the unit's environment contains `POSTGRES_HOST` and
  `POSTGRES_PASSWORD_FILE`. — demonstrates `[SO-5]`~~
- ~~`[VC-5.1]` `nix flake check` evaluates a NixOS configuration with `services.armadarr.postgres`,
  `secrets.postgresPasswordFile` and `secrets.encryptionKeyFile` set, and the unit's environment
  contains `POSTGRES_HOST`, `POSTGRES_PASSWORD_FILE` and `ARMADARR_ENCRYPTION_KEY_FILE`. —
  demonstrates `[SO-5.1]`~~
- ~~`[VC-6]` A Go test calls `HealthService.Check` through the generated Go client over HTTP and
  gets `STATUS_OK`. A client test renders the app over a router transport built from the generated
  `HealthService` and shows the returned status, and shows the server as unreachable when the call
  fails. — demonstrates `[SO-6]`~~
- `[VC-6.1]` A Go test calls `HealthService.Check` through the generated Go client over HTTP and
  gets `STATUS_OK`. The app shell's stories render it over a router transport built from the
  generated `HealthService`: the sidebar shows "Server connected" when the call returns `STATUS_OK`
  and "Server unreachable" when it fails. — demonstrates `[SO-6]`
- ~~`[VC-7]` Given an in-memory client with `index.html` and `assets/`, the server answers `/` with
  the client page and `/assets/` with 404. — demonstrates `[SO-7]`~~
- `[VC-7.1]` Given an in-memory client with `index.html` and `assets/`, the server answers `/`,
  `/downloads` and `/settings/indexers` with the client page, and `/assets/` and
  `/assets/missing.js` with 404. — demonstrates `[SO-7.1]`
- `[VC-8]` Given temporary files that break each rule in `[CT-9]`, `just check` reports each file
  and rule. Given the repository as committed, it passes. — demonstrates `[SO-8]`
- `[VC-9]` With `GOMEMLIMIT` set, `applyMemoryLimit` leaves the Go memory limit untouched. Without
  it, the limit becomes 256 MiB. `just memory` passes on the server as committed and fails when the
  idle budget is lowered below the measured value. — demonstrates `[SO-9]`
- `[VC-10]` Given a cipher from a 32-byte key, `Open(Seal(p, "t.c:1"), "t.c:1")` returns `p`, and
  two seals of `p` differ. Opening that value with aad `t.c:2`, under a cipher from another key,
  or after changing one of its bytes fails with `ErrUndecryptable`. `New` with a 31-byte key
  fails, and `config.Load` without `ARMADARR_ENCRYPTION_KEY` fails with an error naming it. —
  demonstrates `[SO-10]`
- `[VC-11]` With other required settings valid, `config.Load` rejects `POSTGRES_HOST` values
  `127.0.0.1`, `db.example.org`, `relative/socket` and a comma-separated list of socket directories.
  The error names `POSTGRES_HOST`. A valid socket directory and non-default `POSTGRES_PORT` connect
  to the real disposable database. — demonstrates `[SO-3.1]`
- `[VC-12]` A value sealed under a fixed 32-byte key and committed in the tests opens to its
  plaintext, so a change to the key derivation or the sealed format fails. — demonstrates
  `[SO-10]`
- `[VC-13]` With `NOTIFY_SOCKET` naming a test datagram socket, the application started on a
  fresh database sends `READY=1`, and a health check sent right after it succeeds. With a failing
  fixture migration, it exits and sends nothing. — demonstrates `[SO-11]`

## Caveats

- `[C-1]` The generated TypeScript client has no compile-time list of the errors each RPC can
  return. Callers branch on the Connect code.
- ~~`[C-2]` A second database needs a store implementation per domain and migrations in its own
  dialect. `[G-2]` keeps callers unchanged, not the SQL.~~
- `[C-2.1]` A second database needs a second set of queries in each domain store, chosen when the
  store is built, and migrations in its own dialect. `[G-2.1]` keeps callers unchanged, not the
  SQL.
- ~~`[C-3]` The dev shell does not provide `postgresql` yet. `[KD-8]` needs it for `initdb` and
  `pg_ctl`.~~
- ~~`[C-4]` `flake.nix` pins no dependency hash. Go modules are committed in `vendor/`, which
  `go mod vendor` writes and Renovate updates. `nix/pnpm-lock.nix` fetches each client tarball with
  the integrity hash from `app/frontend/pnpm-lock.yaml`. Its YAML parser only reads the subset pnpm
  writes, so a lockfile format change can break evaluation.~~
- `[C-4.1]` `flake.nix` pins no dependency hash. Go modules are committed in `vendor/`, which
  `go mod vendor` writes and Renovate updates. `nix/pnpm-lock.nix` fetches each client tarball with
  the integrity hash from the workspace's `pnpm-lock.yaml`. Its YAML parser only reads the subset
  pnpm writes, so a lockfile format change can break evaluation.
- `[C-5]` Autoscan's speech detection uses onnxruntime, which needs cgo in Go. Porting it would end
  the `CGO_ENABLED=0` static build. Its spec decides.
- ~~`[C-6]` The tests in `app/backend/internal/server/server_test.go`, `app/backend/internal/config/config_test.go` and
  `app/frontend/src/app.test.ts` cover the current health check and client serving, and stay as they are.~~
- ~~`[C-6.1]` The existing health check and client-serving tests stay as they are.~~
- `[C-6.2]` The existing health check and client-serving tests remain in place. Tests that call
  `config.Load` supply the new required settings except when exercising missing configuration.
- `[C-7]` Before PostgreSQL was wired in, `[CT-10]` measured about 10 MiB of Go memory and 26 MiB
  peak RSS on darwin/arm64. The budgets leave room for noise and small additions, not for the
  full service.
- `[C-8]` Peak RSS includes the test binary's own memory, which the server binary does not carry.
- `[C-9]` The encryption key cannot be rotated. A lost or changed key makes every sealed value
  fail to open, and each credential has to be entered again. The `v1:` prefix leaves room for a
  later rotation that also reads an old key. The key file has to be backed up apart from the
  database.
- `[C-10]` `app/frontend/package.json` pins `playwright` to the version of nixpkgs'
  `playwright-driver`, whose Chromium the dev shell exports as `PLAYWRIGHT_BROWSERS_PATH`. A
  nixpkgs update that changes that version breaks the story tests until the pin follows.
- `[C-11]` SvelteKit 3 reads its configuration from the `sveltekit()` plugin in
  `app/frontend/vite.config.ts` and rejects a `svelte.config.js`. `svelte-kit sync`, run on
  install, writes the `$app/tsconfig` that `app/frontend/tsconfig.json` extends.
- `[C-12]` sqlc has no configuration until the first domain adds `queries.sql`. No domain store
  exists yet, so `[VC-1.1]` and `[VC-2.1]` first run with that domain.
- `[C-13]` Trimming trailing newlines from `ARMADARR_ENCRYPTION_KEY_FILE` changes the derived key
  for a key file that ends in those bytes. Changing that rule after credentials are sealed makes
  them unreadable.
- `[C-14]` When shutdown exceeds 30 s, the servers close their connections without waiting for
  running handlers. `pool.Close` then waits for the connections those handlers hold.
- `[C-15]` No test runs the NixOS unit. On the deployment, check that a startup failure, such as
  an unreachable database, leaves `armadarr.service` failed and retrying every 5 s.
