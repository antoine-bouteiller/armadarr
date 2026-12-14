---
title: Download Clients, qBittorrent Queue and Downloads Page
status: amended
author: Antoine Bouteiller
date: 2026-12-09
module:
  - app/backend/cmd/armadarr
  - app/backend/internal/core/downloadclients
  - app/backend/internal/integrations/qbittorrent
  - app/backend/internal/services/downloads
  - proto/armadarr/v1/download_clients.proto
  - app/backend/internal/database/migrations
  - app/frontend/src/features/downloads
  - app/frontend/src/features/download-clients
  - app/frontend/src/routes/downloads
  - app/frontend/src/routes/settings
  - docs/mockups/index.html
related:
  - docs/project_foundation.spec.md
  - docs/database_schema.spec.md
  - docs/authentication.spec.md
  - docs/styling.spec.md
  - docs/tasks.spec.md
---

## Why

Armadarr has to know what its download client is doing: what is queued, downloading, stalled,
finished or broken. The deployment runs qBittorrent today, but the \*arr apps support several
clients, and Armadarr should be able to move to another one without touching the code that reads
the queue. Download clients are configured at runtime, as in Sonarr and Radarr, not through the
environment. Each client's poller handles stalled downloads using Autoscan's five-strike rule
(`[CT-10]`). The host also runs qui as a web UI for qBittorrent.
Armadarr replaces it with a minimal downloads page: watch the queue, pause, resume or delete
torrents, and add one by hand.

- `[G-1]` Keep a live, normalized view of each configured download client's queue.
- ~~`[G-2]` Add, change, enable, disable and remove download clients through the API, with the
  matching poller starting or stopping without a restart.~~
- `[G-2.1]` Add, change, enable, disable and remove download clients through the API and from a
  settings screen, with the matching poller starting or stopping without a restart.
- `[G-3]` Isolate qBittorrent behind a driver interface, so another client is a new driver and
  nothing above the interface changes.
- `[G-4]` Expose the queue to the browser as a snapshot and as a stream of changes.
- `[G-5]` Let the operator pause, resume and delete selected torrents, and add a torrent from a
  magnet link or a `.torrent` file with a category, from the browser, so qui can be removed.
- `[G-6]` Remove and blocklist stalled library downloads without operator intervention.
- ~~`[NG-1]` Acting on downloads: removing, pausing, blocklisting or adding torrents.~~
- ~~`[NG-1.1]` Blocklisting a download, and any action on downloads that the operator did not ask
  for.~~
- ~~`[NG-1.2]` Automatically removing downloads for reasons other than `[CT-10]`.~~
- `[NG-1.3]` Automatically removing downloads for reasons other than `[CT-10]` and a settled import
  (`docs/importing.spec.md` `[CT-8]`).
- ~~`[NG-2]` Stall detection and cleanup. A later spec adds it on top of `[CT-5.1]`.~~
- `[NG-2.1]` Deciding whether a download's files are safe and importable belongs to the import spec.
- `[NG-3]` Drivers other than qBittorrent.
- `[NG-4]` qBittorrent API-key authentication.
- `[NG-5]` The rest of qui: torrent details (files, trackers, peers), recheck, force start, category
  and tag edits, speed limits, RSS rules and cross-seeding.

## Design

- `[PI-1]` The queue is the client's truth: Armadarr stores no download state, only client
  settings. A restart rebuilds the queue from the clients.
- `[PI-2]` Drivers translate, the domain decides: a driver turns a client's API into `[CT-3.1]`
  items. Polling cadence, backoff, diffing and publishing belong to the domain and are the same for
  every driver.
- `[PI-3]` No silent gaps: a consumer of the change stream either sees every change or is told to
  start again from a snapshot.

| Decision                              | Choice                                                                                                                                                                                                                       | Rationale                                                                                                                                                                                                                                                        |
| ------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `[KD-1]` Driver interface             | A driver opens a session from stored settings, and `Session.Poll` returns the client's complete queue (`[CT-2]`).                                                                                                            | Incremental protocols such as qBittorrent's `rid` stay inside the driver. A client without one returns a full list each time.                                                                                                                                    |
| `[KD-2]` qBittorrent sync             | Poll `/api/v2/sync/maindata` with the last `rid` and merge the delta into the session's torrent map. Any failure resets `rid` to 0.                                                                                          | One request returns only what changed. Resetting after a failure forces a full update, so a missed delta cannot leave stale torrents.                                                                                                                            |
| `[KD-3]` Status mapping               | qBittorrent states map to a closed status set with `UNKNOWN` as fallback (`[CT-4.1]`).                                                                                                                                       | Consumers such as the cleanup branch on Armadarr statuses, never on client strings. A new qBittorrent state decodes instead of failing the poll.                                                                                                                 |
| `[KD-4]` Cadence                      | One poller per enabled client, as a `task.Task` with `Every: 2s` and a backoff doubling from 2 s, capped at 60 s.                                                                                                            | 2 s keeps the UI live. On localhost the cost is one small request per client.                                                                                                                                                                                    |
| `[KD-5]` Poller lifetime              | `Queue` owns a `task.Group` keyed by client id. Create and update restart that client's poller; disable and delete stop it.                                                                                                  | Settings changes take effect at once, and cancelling the root context stops every poller (`docs/project_foundation.spec.md` `[KD-5]`).                                                                                                                           |
| `[KD-6]` Change delivery              | Each subscriber has a buffered channel of 256 events. A subscriber whose buffer is full receives `Resync` and is dropped. It subscribes before reading the snapshot.                                                         | Publishing never blocks on a slow reader, memory stays bounded, and the reader knows to start again.                                                                                                                                                             |
| `[KD-7]` Browser transport            | `DownloadQueueService.WatchQueue`, a Connect server stream whose first message is a snapshot.                                                                                                                                | The browser gets the same generated, typed client as other RPCs. A reconnect starts from a snapshot.                                                                                                                                                             |
| `[KD-8]` Settings storage             | One `download_clients` row per client. Driver settings are a JSON document in a `text` column, decoded by the driver.                                                                                                        | Each driver owns its settings shape without a table per driver.                                                                                                                                                                                                  |
| `[KD-9]` Typed settings in the API    | Each driver's settings are their own message in a `oneof` (`[CT-6.1]`). The driver kind is the `oneof` case and cannot change on update.                                                                                     | The browser edits typed fields, not free-form JSON.                                                                                                                                                                                                              |
| `[KD-10]` Write-only password         | Responses carry `has_password`, never the password. An update without a password keeps the stored one.                                                                                                                       | The UI can edit a client without reading its secret back.                                                                                                                                                                                                        |
| ~~`[KD-11]` Forward compatibility~~   | ~~Item ids are stable across polls and restarts (the torrent info-hash). `Session` is where removal will be added when cleanup lands.~~                                                                                      | ~~The cleanup needs to track each item over time and then remove it through the same driver.~~                                                                                                                                                                   |
| ~~`[KD-11.1]` Forward compatibility~~ | ~~Item ids are stable across polls and restarts (the torrent info-hash). The future cleanup removes items through `Session.Delete`.~~                                                                                        | ~~The cleanup needs to track each item over time and then remove it through the same driver.~~                                                                                                                                                                   |
| `[KD-11.2]` Item ids and removal      | Item ids are stable across polls and restarts (the torrent info-hash). The cleanup removes items through `Session.Delete` (`[CT-10]`).                                                                                       | The cleanup tracks each item over time and removes it through the same driver.                                                                                                                                                                                   |
| `[KD-12]` Actions                     | `Session` gains `Pause`, `Resume`, `Delete`, `Add` and `Categories` (`[CT-2]`). `Queue` sends each call to the session of the client's running poller. An action publishes nothing; the next poll shows its effect.          | One login and cookie per client. The poll stays the only source of items (`[PI-1]`), so the page cannot show a state the client does not have.                                                                                                                   |
| `[KD-13]` Item id validation          | The qBittorrent driver accepts only ids of 40 lowercase hex characters and sends no request otherwise.                                                                                                                       | qBittorrent's `hashes` parameter is `\|`-separated and treats `all` as every torrent, so an unchecked id could pause or delete every torrent.                                                                                                                    |
| `[KD-14]` Add sources                 | A single-line magnet link with an `xt=urn:btih:` or `xt=urn:btmh:` parameter, or a `.torrent` file of at most 8 MiB. No HTTP URLs.                                                                                           | qBittorrent downloads an HTTP URL itself, so accepting one would let any API caller make the client fetch any address. The size bound keeps a request within the server's memory budget (`docs/project_foundation.spec.md` `[CT-10]`).                           |
| ~~`[KD-15]` Delete confirmation~~     | ~~The page asks before deleting. "Also delete files" starts unchecked.~~                                                                                                                                                     | ~~It is qBittorrent's default. Deleting data cannot be undone, so it takes an explicit choice.~~                                                                                                                                                                 |
| `[KD-15.1]` Removal deletes data      | Manual removal deletes the torrent and its files. The dialog warns without offering an opt-out. `DeleteDownloads` requires `delete_files: true`.                                                                             | Older clients that asked to keep data must never silently delete it.                                                                                                                                                                                             |
| `[KD-16]` Credentials at rest         | A driver's credentials are a second JSON document, sealed into the `secrets` column with aad `download_clients.secrets:<id>` (`docs/project_foundation.spec.md` `[CT-11]`). `settings` stays plain.                          | A client whose credentials no longer open still lists its URL and username, so the operator re-enters only the password.                                                                                                                                         |
| `[KD-17]` Session torrent state       | The qBittorrent session decodes each `maindata` torrent into a struct holding only the fields `Item` needs plus `state`, and decodes a partial torrent over the stored struct.                                               | The session keeps the client's whole list, seeding torrents included (`[PI-1]`). The full object as `map[string]any` is about ten times larger, and its peak would exceed the `docs/project_foundation.spec.md` `[CT-10]` budget near 2,000 torrents (`[C-10]`). |
| `[KD-18]` Settings screen             | `/settings` has a section menu with one entry and one route per settings area, and redirects to its first area. This spec adds the first, `/settings/download-clients` (`[CT-8]`). A client is added and edited in a dialog. | Each area gets its own URL, and the sidebar stays flat, so it still fits when it shrinks to icons. `isCurrentPath` already marks Settings on `/settings/*`.                                                                                                      |
| `[KD-19]` Connection check            | No test RPC. After a save, the client's row moves from Connecting to Connected or Unreachable within one poll.                                                                                                               | The poller's first poll is the check, and `WatchQueue` already carries its result.                                                                                                                                                                               |
| `[KD-20]` Delete session precondition | `DeleteDownloads` requires the session ID shown in the queue. A replacement session cannot satisfy an older confirmation.                                                                                                    | A settings change in another tab must not redirect an already confirmed deletion to another qBittorrent instance.                                                                                                                                                |
| `[KD-21]` Stall cleanup               | It runs inside each client's existing poller: no scheduled job, no UI toggle, no setting. Strikes follow `[CT-10]`, with Autoscan's five-strike threshold.                                                                   | Only the poller has a fresh queue and reconciled library links.                                                                                                                                                                                                  |
| `[KD-22]` Cleanup blocklists          | A removal the client acknowledged blocklists the release for its linked movie or series, with `download_failed` origin `stall_cleanup`. A refused removal blocklists nothing.                                                | Future automatic searches must skip that release, not the whole title (`docs/grabbing.spec.md` `[CT-5]`).                                                                                                                                                        |

## Outcome

- ~~`[SO-1]` A client added through the API is polled within one interval, and its queue appears
  in `GetQueue`. — demonstrated by `[VC-5]`~~
- ~~`[SO-1.1]` A client added, updated or deleted through the API starts, moves or stops its
  polling without restarting Armadarr, and its queue appears in `GetQueue` within one interval. —
  demonstrated by `[VC-5]`~~
- `[SO-1.2]` The operator adds, edits, enables, disables and deletes clients from the settings
  screen or the API. Each change starts, moves or stops polling without restarting Armadarr, and
  the client's queue appears in `GetQueue` within one interval. — demonstrated by `[VC-5]`,
  `[VC-16.1]`
- ~~`[SO-2]` The qBittorrent driver keeps a correct queue from incremental updates and recovers with
  a full update after any failure. — demonstrated by `[VC-1]`, `[VC-3]`~~
- `[SO-2.1]` The qBittorrent driver keeps a correct queue from incremental updates, recovers with
  a full update after any failure, and holds a 2,000-torrent queue within the server's memory
  budget. — demonstrated by `[VC-1]`, `[VC-3]`, `[VC-15]`
- `[SO-3]` Every qBittorrent state maps to one Armadarr status, and unknown states map to
  `UNKNOWN`. — demonstrated by `[VC-2]`
- ~~`[SO-4]` An unreachable client shows as unreachable with the error, is retried with capped
  backoff, and returns to connected by itself. — demonstrated by `[VC-6]`~~
- ~~`[SO-4.1]` An unreachable client still shows its error on Downloads and retries with capped
  backoff. An outage reported by the poller appears on Issues and clears on recovery, disable
  or delete. — demonstrated by `[VC-6]`, `[VC-18]`~~
- `[SO-4.2]` An unreachable client shows as Unreachable and retries with capped backoff. Two
  consecutive failed polls or a session that cannot open create an issue, shown on Issues,
  Downloads and the client's settings row. It clears on recovery, disable or delete. —
  demonstrated by `[VC-6]`, `[VC-16.1]`, `[VC-18]`, `[VC-19]`
- `[SO-5]` `WatchQueue` starts with a snapshot, then carries item deltas, client events and two-second speed totals. It never
  skips changes silently. — demonstrated by `[VC-7]`, `[VC-8]`
- ~~`[SO-6]` Updating or deleting a client restarts or stops its poller without restarting
  Armadarr. — demonstrated by `[VC-5]`~~
- ~~`[SO-7]` Client passwords never appear in API responses. — demonstrated by `[VC-4]`~~
- `[SO-7.1]` Client passwords never appear in API responses or in clear in the database. —
  demonstrated by `[VC-4]`, `[VC-14]`
- `[SO-8]` The operator pauses, resumes, deletes and adds torrents from the downloads page. Each
  request reaches the client for exactly the named torrents, never for `all` or a URL to fetch, and
  the next poll shows its effect. A stale Delete confirmation never reaches a replacement session. —
  demonstrated by `[VC-9]`, `[VC-10]`, `[VC-11]`, `[VC-12]`, `[VC-13]`, `[VC-17]`
- `[SO-9]` Every manual removal deletes the torrent and its data, and the confirmation says so.
  A library-linked download that earns five strikes is removed and blocklisted, and nothing else
  is removed automatically. — demonstrated by `[VC-13]`, `[VC-20]`, `[VC-21]`

## Contracts

~~`[CT-1.1]` used a UUIDv7 assigned by Armadarr as the client id.~~

### [CT-1.2] Client settings

Kind: schema · Anchor: `app/backend/internal/database/migrations/00001_download_clients.sql`, `app/backend/internal/core/downloadclients/store.go#Store`, `app/backend/internal/core/downloadclients/qbittorrent/settings.go#Settings`

~~`[CT-1]` stored `kind` as `text`.~~ `00001` created it as `text`, and the `download_client_kind`
migration converts it (`docs/database_schema.spec.md` `[KD-4]`).

```sql
-- app/backend/internal/database/migrations/00001_download_clients.sql, then download_client_kind
CREATE TYPE download_client_kind AS ENUM ('qbittorrent');

CREATE TABLE download_clients (
  id       integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name     text    NOT NULL UNIQUE,
  kind     download_client_kind NOT NULL,
  enabled  boolean NOT NULL,
  settings text    NOT NULL,     -- JSON, decoded by the driver
  secrets  text    CHECK (secrets ~ '^v[0-9]+:')  -- sealed JSON, decoded by the driver; NULL without credentials
);
```

```go
// app/backend/internal/core/downloadclients/qbittorrent/settings.go
type Settings struct {
	URL      string `json:"url"`                // WebUI base URL
	Username string `json:"username,omitempty"`
}

type Secrets struct {
	Password string `json:"password"`
}
```

Without a username, the session sends no login, which matches qBittorrent's `LocalHostAuth =
false` on the current server.

- Settings writes trim leading and trailing whitespace from movie and series categories.
- `Open` rejects a `URL` that is not an absolute `http` or `https` URL with a host.
- `Store.Create` inserts the row with `secrets` `NULL` and reads back the assigned id. In the same
  transaction, it seals any credentials with aad `download_clients.secrets:<id>` using the
  decimal id and updates `secrets`. Without credentials, `secrets` stays `NULL`.
  `has_password` is `secrets IS NOT NULL`, so listing clients opens nothing.
- A client whose `secrets` fails to open starts no poller. Its state is `Unreachable` with the
  error `stored credentials cannot be decrypted, enter them again`. An `UpdateClient` with a
  password replaces them.

### [CT-2] Driver interface

Kind: api · Anchor: `app/backend/internal/core/downloadclients/driver.go#Driver`, `app/backend/internal/core/downloadclients/driver.go#Session`

```go
// app/backend/internal/core/downloadclients/driver.go
type Kind string

const KindQbittorrent Kind = "qbittorrent"

type Driver interface {
	Kind() Kind
	// Open validates the stored settings and the opened secrets, nil when there are none, and
	// returns a session. It does no I/O.
	Open(settings, secrets json.RawMessage) (Session, error)
}

// Session holds one client's connection state, such as a login cookie or a sync cursor.
type Session interface {
	// Poll returns the client's complete current queue. Calls never overlap.
	Poll(ctx context.Context) ([]Item, error)

	// The methods below may run during Poll and alongside each other.
	Pause(ctx context.Context, ids []string) error
	Resume(ctx context.Context, ids []string) error
	Delete(ctx context.Context, ids []string, deleteFiles bool) error
	Add(ctx context.Context, a Addition) error
	// Categories returns the client's category names, sorted.
	Categories(ctx context.Context) ([]string, error)
	// Files lists a completed item's files. It reads the save path before and after the file list
	// and fails unless both reads return the item completed at the same path. It opens no file.
	Files(ctx context.Context, id string) (Manifest, error)
}

type ManifestFile struct {
	Name     string // relative to SavePath, including any torrent folder
	Size     int64
	Priority int
	Progress float64 // 0..1
}

type Manifest struct {
	SavePath string
	Files    []ManifestFile // empty while the client has no metadata for the item
}

// Addition is one torrent to add. Exactly one of Magnet and TorrentFile is set.
type Addition struct {
	Magnet      string
	TorrentFile []byte
	Category    string // "" for none
}

// ErrInvalidItemID is returned, before any request, for an id the driver cannot address.
var ErrInvalidItemID = errors.New("invalid item id")

type ErrorReason int

const (
	Unreachable ErrorReason = iota + 1
	Unauthorized
	InvalidResponse
	Rejected // the client refused the request, such as an invalid or duplicate torrent
)

type Error struct {
	Reason ErrorReason
	Err    error
}
```

Every method returns `*Error` for every client failure. The vendor HTTP client lives in
`app/backend/internal/integrations/qbittorrent` and returns qBittorrent's own types. The driver in
`app/backend/internal/core/downloadclients/qbittorrent` maps them to `Item`.

~~`[CT-3]` had no upload speed or peer counts.~~

### [CT-3.1] Download item

Kind: type · Anchor: `app/backend/internal/core/downloadclients/item.go#Item`, `proto/armadarr/v1/download_clients.proto#DownloadItem`

```go
// app/backend/internal/core/downloadclients/item.go
type Status int // Queued, Downloading, Stalled, Paused, Checking, Completed, Failed, Unknown

type Item struct {
	ID                string // stable per client: the torrent info-hash for qBittorrent
	Name              string
	Category          string // "" when none
	Status            Status
	Message           string  // client-reported error, "" when none
	Progress          float64 // 0..1
	SizeBytes         int64
	RemainingBytes    int64
	DownloadSpeed     int64         // bytes per second
	UploadSpeed       int64         // bytes per second
	ETA               time.Duration // 0 when the client reports none or infinity
	Seeders           int64         // in the swarm
	ConnectedSeeders  int64
	Leechers          int64 // in the swarm
	ConnectedLeechers int64
	ContentPath       string
	AddedAt           time.Time
}
```

`proto/armadarr/v1/download_clients.proto` mirrors it as `DownloadItem` with a
`DownloadStatus` enum whose values are prefixed `DOWNLOAD_STATUS_`.

~~`[CT-4]` read no upload speed or peer counts.~~

### [CT-4.1] qBittorrent mapping

Kind: invariant · Anchor: `app/backend/internal/core/downloadclients/qbittorrent/driver.go#toItem`, `app/backend/internal/integrations/qbittorrent/sync.go#Sync`, `app/backend/internal/integrations/qbittorrent/actions.go`

| qBittorrent `state`                                                       | Status        |
| ------------------------------------------------------------------------- | ------------- |
| `downloading`, `forcedDL`, `metaDL`, `forcedMetaDL`                       | `Downloading` |
| `stalledDL`                                                               | `Stalled`     |
| `queuedDL`                                                                | `Queued`      |
| `pausedDL`, `stoppedDL`                                                   | `Paused`      |
| `checkingDL`, `checkingUP`, `checkingResumeData`, `allocating`, `moving`  | `Checking`    |
| `uploading`, `forcedUP`, `stalledUP`, `queuedUP`, `pausedUP`, `stoppedUP` | `Completed`   |
| `error`, `missingFiles`                                                   | `Failed`      |
| anything else                                                             | `Unknown`     |

| Item field          | qBittorrent field                                                                                 |
| ------------------- | ------------------------------------------------------------------------------------------------- |
| `ID`                | key of `torrents` in `maindata`                                                                   |
| `Message`           | `error` when non-empty (WebAPI 2.17.0 and later)                                                  |
| `SizeBytes`         | `size`                                                                                            |
| `RemainingBytes`    | `amount_left`                                                                                     |
| `DownloadSpeed`     | `dlspeed`                                                                                         |
| `UploadSpeed`       | `upspeed`                                                                                         |
| `ETA`               | `eta` seconds, with `8640000` as 0                                                                |
| `Seeders`           | `num_complete`: the tracker's count, or the seeds qBittorrent knows when no tracker gave one      |
| `ConnectedSeeders`  | `num_seeds`                                                                                       |
| `Leechers`          | `num_incomplete`: the tracker's count, or the leechers qBittorrent knows when no tracker gave one |
| `ConnectedLeechers` | `num_leechs`                                                                                      |
| `ContentPath`       | `content_path`                                                                                    |
| `AddedAt`           | `added_on` (Unix seconds)                                                                         |

Session protocol:

- Each session has its own `http.Client` with a cookie jar and a 10 s timeout.
- With a username, the session logs in at `POST /api/v2/auth/login` with `Referer` set to the base
  URL. Login succeeds when the response sets a cookie. The jar keeps it under the name the server
  chose, which is `SID` or `QBT_SID_<port>` depending on the version.
- Logins run one at a time. A `403` after login triggers one new login and one retry. A second
  `403`, or a `403` with no configured username, fails the call with `Unauthorized`.
- `full_update: true` replaces the torrent map. Otherwise the session merges each partial torrent
  into the map field by field, by decoding it over the stored struct (`[KD-17]`), and deletes
  `torrents_removed`. A new truncated v2 key with matching hybrid hash metadata removes its
  old v1 key even if the delta omits that removal.

| Method       | Request                                                                                                                   |
| ------------ | ------------------------------------------------------------------------------------------------------------------------- |
| `Pause`      | `POST /api/v2/torrents/stop` from WebAPI 2.11.0 (qBittorrent 5.0), `/torrents/pause` before, with `hashes` joined by `\|` |
| `Resume`     | `POST /api/v2/torrents/start` from WebAPI 2.11.0, `/torrents/resume` before                                               |
| `Delete`     | `GET /api/v2/torrents/info?hashes=…`, then `POST /api/v2/torrents/delete` with live `hashes` and `deleteFiles=true`       |
| `Add`        | `POST /api/v2/torrents/add`, multipart: the magnet as `urls` or the file as one `torrents` part, and `category` when set  |
| `Categories` | `GET /api/v2/torrents/categories`, whose object keys are the names                                                        |
| `Files`      | `GET /api/v2/torrents/info?hashes=…`, then `GET /api/v2/torrents/files?hash=…`, then `info` again                         |

- The session reads `GET /api/v2/app/webapiVersion` at its first `Pause` or `Resume` and keeps
  the result.
- `Pause`, `Resume` and `Delete` return `ErrInvalidItemID` for an empty list or for any id not
  matching `^[0-9a-f]{40}$` (`[KD-13]`). qBittorrent answers `200` for unknown hashes, so acting
  on a torrent already gone succeeds and changes nothing.
- `Files` returns `ErrInvalidItemID`, before any request, for an id not matching `^[0-9a-f]{40}$`. It
  takes `SavePath` from the first `info` read and fails with `InvalidResponse` unless both `info`
  reads return exactly one torrent that is the requested one, whose state maps to `Completed` and
  whose `save_path` is non-empty and identical. The returned `hash` must equal the requested id or
  be the other key of a hybrid whose `infohash_v1` and `infohash_v2` prove it, so a `moving` torrent or a move between the reads is retried by the
  caller. A `404` from the file list is an `InvalidResponse`; `[]` is an empty `Files`. It takes no
  lock shared with `Poll`, so it runs during one.
- `Add` fails with `Rejected` on `415`, on `409` (WebAPI 2.14.0 and later), and on a `200` whose
  body is `Fails.` (before 2.14.0). Any other `200` or `202` succeeds.

~~`[CT-5]` used UUIDs for client ids in `Queue` and its events.~~

### [CT-5.1] Queue service and events

Kind: api · Anchor: `app/backend/internal/core/downloadclients/queue.go#Queue`, `app/backend/internal/core/downloadclients/queue_events.go#Subscribe`

```go
// app/backend/internal/core/downloadclients/queue.go
type Queue struct{ /* … */ }

func NewQueue(store *Store, drivers []Driver, issues *tasks.Reporter) *Queue

// Run starts a poller for every enabled client and returns when ctx is done and every poller has stopped.
func (q *Queue) Run(ctx context.Context) error
func (q *Queue) Snapshot() []ClientQueue
// Subscribe returns client queues and speed history at the same boundary as the event stream.
func (q *Queue) Subscribe(ctx context.Context) (QueueSnapshot, <-chan Event)
func (q *Queue) Start(client Client) // restarts a running poller
func (q *Queue) Stop(id int32)

func (q *Queue) Pause(ctx context.Context, clientID int32, ids []string) error
func (q *Queue) Resume(ctx context.Context, clientID int32, ids []string) error
func (q *Queue) Delete(ctx context.Context, clientID int32, sessionID uuid.UUID, ids []string) error
func (q *Queue) Add(ctx context.Context, clientID int32, a Addition) error
func (q *Queue) Categories(ctx context.Context, clientID int32) ([]string, error)
// Files reads a manifest from the session sessionID names. It does not take the activity gate.
func (q *Queue) Files(ctx context.Context, clientID int32, sessionID uuid.UUID, itemID string) (Manifest, error)

var (
	ErrClientNotFound = errors.New("download client not found")
	ErrClientDisabled = errors.New("download client disabled")
	ErrInvalidAddition = errors.New("invalid addition")
	ErrSessionChanged = errors.New("download client session changed")
)

type ClientState struct {
	Status    ConnectionStatus // Connecting, Connected, Unreachable
	Error     string
	SessionID uuid.UUID // zero without an open session
}

type ClientQueue struct {
	ClientID int32
	State    ClientState
	Items    []Item
}

type QueueSnapshot struct {
	Queues       []ClientQueue
	SpeedHistory []int64 // bytes per second, oldest first, at most 60
}

// Event is one of ItemsChanged, ClientStateChanged, ClientRemoved, SpeedSampled or Resync.
type Event interface{ isEvent() }

type ItemsChanged struct {
	ClientID int32
	Upserted []Item
	Removed  []string
}
type ClientStateChanged struct {
	ClientID int32
	State    ClientState
}
type ClientRemoved struct{ ClientID int32 }
type SpeedSampled struct{ BytesPerSecond int64 }
type Resync struct{}
```

- `ItemsChanged` is published only when a poll differs from the previous one. `Upserted` holds
  only items with at least one changed field.
- When a client becomes unreachable, its last items stay in the snapshot until it is reachable
  again, disabled or deleted.
- An action uses the session of the client's running poller. `Start` replaces that session and
  gives the replacement a fresh ID. An action already running finishes on the session it selected.
- `Delete` checks the nonzero session ID while selecting the session. A mismatch returns
  `ErrSessionChanged` without calling a session. Under the activity gate, only keys still live
  on a fresh query are dispatched or recorded as removed. A successful poll publishes item changes
  before it reports the session Connected.
- `Files` selects the session as `Delete` does: a zero or different `sessionID` returns
  `ErrSessionChanged` without calling a session. It also returns `ErrSessionChanged`, discarding the
  manifest, when `Start` replaced the session while the read ran.
- `Add` returns `ErrInvalidAddition`, before calling the session, unless exactly one source is set
  and that source matches `[KD-14]`.

~~`[CT-6]` encoded client row ids and references as strings.~~

### [CT-6.1] API

Kind: api · Anchor: `proto/armadarr/v1/download_clients.proto`, `app/backend/internal/services/downloads/service.go#Service`

```proto
// proto/armadarr/v1/download_clients.proto
service DownloadClientService {
  rpc ListClients(ListClientsRequest) returns (ListClientsResponse); // NO_SIDE_EFFECTS
  rpc CreateClient(CreateClientRequest) returns (CreateClientResponse);
  rpc UpdateClient(UpdateClientRequest) returns (UpdateClientResponse);
  rpc DeleteClient(DeleteClientRequest) returns (DeleteClientResponse);
}

service DownloadQueueService {
  rpc GetQueue(GetQueueRequest) returns (GetQueueResponse); // NO_SIDE_EFFECTS
  rpc WatchQueue(WatchQueueRequest) returns (stream WatchQueueResponse);
  rpc ListCategories(ListCategoriesRequest) returns (ListCategoriesResponse); // NO_SIDE_EFFECTS
  rpc PauseDownloads(PauseDownloadsRequest) returns (PauseDownloadsResponse);
  rpc ResumeDownloads(ResumeDownloadsRequest) returns (ResumeDownloadsResponse);
  rpc DeleteDownloads(DeleteDownloadsRequest) returns (DeleteDownloadsResponse);
  rpc AddDownload(AddDownloadRequest) returns (AddDownloadResponse);
}

message DownloadClient {
  int32 id = 1;
  string name = 2;
  bool enabled = 3;
  oneof settings {
    QbittorrentSettings qbittorrent = 10;
  }
}

message QbittorrentSettings {
  string url = 1;
  string username = 2;
  optional string password = 3; // write-only: never set in responses
  bool has_password = 4;        // read-only: ignored in requests
}

message WatchQueueResponse {
  oneof event {
    QueueSnapshot snapshot = 1;
    ItemsChanged items_changed = 2;
    ClientStateChanged client_state_changed = 3;
    ClientRemoved client_removed = 4;
    Resync resync = 5;
    SpeedSampled speed_sampled = 6;
  }
}

message ListCategoriesRequest {
  int32 client_id = 1;
}

message ListCategoriesResponse {
  repeated string categories = 1;
}

// ResumeDownloadsRequest has the same fields.
message PauseDownloadsRequest {
  int32 client_id = 1;
  repeated string item_ids = 2;
}

message DeleteDownloadsRequest {
  int32 client_id = 1;
  repeated string item_ids = 2;
  bool delete_files = 3; // must be true: a mandatory acknowledgement (`[KD-15.1]`)
  string session_id = 4; // required; the session shown at confirmation
}

message AddDownloadRequest {
  int32 client_id = 1;
  oneof source {
    string magnet_uri = 2;
    bytes torrent_file = 3;
  }
  string category = 4; // "" for none
}
```

| RPC                                                                                     | Connect errors                                                                                                                              |
| --------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| `CreateClient`                                                                          | `InvalidArgument` for settings the driver rejects, `AlreadyExists` for a used name                                                          |
| `UpdateClient`                                                                          | the same, plus `NotFound` for id 0 or an unknown id, and `InvalidArgument` when the `oneof` case changes                                    |
| `DeleteClient`                                                                          | `NotFound` for id 0 or an unknown id                                                                                                        |
| `ListCategories`, `PauseDownloads`, `ResumeDownloads`, `DeleteDownloads`, `AddDownload` | `NotFound` for client id 0 or an unknown id. `Unavailable` for a disabled client, and for a client that is unreachable or refuses the login |
| `PauseDownloads`, `ResumeDownloads`, `DeleteDownloads`                                  | also `InvalidArgument` for an empty or invalid item id list                                                                                 |
| `DeleteDownloads`                                                                       | also `InvalidArgument` when `delete_files` is false or absent, before any session call                                                      |
| `AddDownload`                                                                           | also `InvalidArgument` for an invalid source and for a torrent the client rejects                                                           |

`WatchQueue` sends a `snapshot` first and ends after `resync`. The queue's `ClientState` includes
`session_id` when a session is open, in snapshots and state changes. `DeleteDownloads` returns
`InvalidArgument` for a missing or invalid session ID and `FailedPrecondition` when it no longer
matches the running session. `app/backend/internal/services/downloads` implements both services.
`ListClients` returns clients sorted by name.

Both services are admin only: neither is in `server.publicServices`, so only the private listener
mounts them (`docs/authentication.spec.md` `[CT-1]`, `[C-4.1]`). On the public surface the client
renders `/downloads` and every route under `/settings` as not found (`docs/authentication.spec.md` `[CT-7]`).

~~`[CT-7]` showed each unreachable client's error from `WatchQueue` in a banner.~~

~~`[CT-7.1]` showed the linked coverage under the name and an added-date column.~~

~~`[CT-7.2]` showed the tracked title in its own column, one download speed column and no peer counts.~~

### [CT-7.3] Downloads page

Kind: boundary · Anchor: `app/frontend/src/routes/downloads/+page.svelte`, `app/frontend/src/features/downloads/downloads.svelte`

The page is `app/frontend/src/routes/downloads/+page.svelte`, composed from components in
`app/frontend/src/features/downloads/`. It reads the queue only through `WatchQueue`, client
names and `enabled` through `ListClients`, and client problems through `ListIssues` with
`include_dismissed`, every 5 s and when a client's state changes (`docs/tasks.spec.md` `[KD-16]`).

| Element   | Behavior                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| --------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Table     | One row per item across all clients. The name cell shows the tracked title linking to its page, with its episode codes on a second line, or the torrent name when the item is untracked, then the category and an Imported tag on the same line. A tracked item adds an info button whose tooltip, shown on hover or press, holds the torrent name. Then the client name when there are several clients, progress, status, size, peers, speed and ETA. Peers reads `↑ connected (swarm)` for seeders and `↓ connected (swarm)` for leechers, as qBittorrent counts them. Speed reads `↓` download and `↑` upload. The hash and the added date are not shown. |
| Stream    | Applies the snapshot, then each event. Reconnects after the stream ends, fails or sends `resync`, and starts again from the new snapshot.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| Selection | A checkbox per row and a select-all checkbox. Pause, Resume and Delete act on the selection, with one request per client.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| Delete    | The confirmation names the torrent count and warns of permanent file deletion (`[KD-15.1]`). It sends `delete_files: true` with each client's displayed session ID. A changed session or unavailable selection requires reselection.                                                                                                                                                                                                                                                                                                                                                                                                                         |
| Add       | A dialog with a magnet field or a file picker, an enabled client, and a category from `ListCategories` or none. A file over 8 MiB is refused before upload.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| Failure   | A failed request shows the Connect error message. The selection stays.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| Narrow    | The table's stacked layout (`docs/styling.spec.md` `[CT-4]`): name and progress `full`; client, status, size, peers, speed and ETA `inline`, peers and ETA with their label. Episode codes follow the tracked title on its line. A seeder or leecher count whose connected and swarm values are both zero, a zero speed and a zero ETA render nothing, and an empty cell takes no room. The selection bar's dismiss is Clear.                                                                                                                                                                                                                                |
| No client | Without an enabled client, an empty state replaces the table and links to `/settings/download-clients`, and Add is disabled.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| Issues    | Each enabled client's `downloads.poller` issue shows above the table (`docs/tasks.spec.md` `[KD-14]`), adding that its last known downloads stay dimmed until it is back.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |

~~`[CT-8]` showed an unreachable client's error from `WatchQueue` and had no link to a client's dialog.~~

### [CT-8.1] Download clients settings

Kind: boundary · Anchor: `app/frontend/src/routes/settings/+layout.svelte`, `app/frontend/src/routes/settings/download-clients/+page.svelte`

`app/frontend/src/routes/settings/+layout.svelte` renders the section menu next to the current
area, and `app/frontend/src/routes/settings/+page.ts` redirects to `/settings/download-clients`
(`[KD-18]`). `app/frontend/src/routes/settings/download-clients/+page.svelte` renders the panel from
`app/frontend/src/features/download-clients/`. The panel takes the width beside the menu. It lists
clients through `ListClients`, reads each enabled client's state through `WatchQueue`, and reads
client problems through `ListIssues` as `[CT-7.3]` does.

| Element  | Behavior                                                                                                                                                                                                               |
| -------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Menu     | One link per settings area, with the current area marked. On narrow screens the menu sits above the panel.                                                                                                             |
| List     | One row per client: name, kind, URL, the username or "no login", "password stored" when `has_password`, and the state. The state is Disabled when `enabled` is false, otherwise Connecting, Connected, or Unreachable. |
| Issue    | A client's `downloads.poller` issue shows under its row (`docs/tasks.spec.md` `[KD-14]`).                                                                                                                              |
| Link     | `/settings/download-clients?edit=<client id>` opens that client's dialog and drops the parameter. A value that does not parse with `Number` to a positive integer, or matches no client, opens nothing.                |
| Empty    | Without clients, the panel says so and offers Add client.                                                                                                                                                              |
| Dialog   | Add client and each row's Edit open one dialog with name, URL, username, password and Enabled, which starts checked. Save stays disabled until the name is set and the URL starts with `http://` or `https://`.        |
| Password | The field starts empty. On edit with `has_password`, its placeholder says a password is stored, and leaving it empty omits `password` from `UpdateClient` (`[KD-10]`).                                                 |
| Save     | Sends `CreateClient` or `UpdateClient`, then closes the dialog and lists the client again. A failure keeps the dialog open with its fields and shows the Connect error message.                                        |
| Delete   | The edit dialog offers Delete, which asks for confirmation and states that torrents and files on the client stay. Confirming sends `DeleteClient`.                                                                     |

~~`[CT-9]` reported only failed polls, so a session that could not open created no issue.~~

~~`[CT-9.1]` used a client UUID as the scope and subject.~~

### [CT-9.2] Poller issues

Kind: boundary · Anchor: `app/backend/internal/core/downloadclients/queue.go#Queue`, `app/backend/internal/database/migrations/00003_download_client_issues.sql`

The `download_client_issues` migration follows `tasks`. It adds `downloads.poller` to
`issue_source`, and `client_unreachable` and `client_misconfigured` to `issue_reason` (`docs/database_schema.spec.md`
`[CT-12.1]`). `main` gives `Queue` a reporter bound to `downloads.poller` (`docs/tasks.spec.md`
`[CT-3.1]`). The queue keeps its existing pollers and does not register a scheduled job.

| Poller event                                                                | Reconcile in the scope named by the decimal client id                                                                                                             |
| --------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Second or later consecutive failed poll                                     | One issue with reason `client_unreachable`, the decimal client id as subject, and a message naming the client and its error.                                      |
| First failed poll or a cancelled poll                                       | No reconcile.                                                                                                                                                     |
| Successful poll                                                             | An empty issue set.                                                                                                                                               |
| Session that cannot open: `secrets` that fail to decrypt, or `Open` failing | One issue with reason `client_misconfigured`, the decimal client id as subject, and a message naming the client and its error, without waiting for the threshold. |
| Session opened                                                              | An empty issue set. The count of consecutive failures starts at zero.                                                                                             |

A successful poll resets the count of consecutive failures. Polls use the current result on each
reconcile, so the next eligible poll retries a failed write. A write error is logged and does not
change the queue's state or backoff. Disabling or deleting a client reconciles its scope empty
after stopping and waiting for its poller, even if there is no poller left to stop. Shutdown alone
does not clear issues.

### [CT-10] Stall cleanup

Kind: invariant · Anchor: `app/backend/internal/core/downloadclients/queue_cleanup.go`

Each client samples its first successful, reconciled poll, then at most once every ten minutes.
A failed poll is not an observation. Missed samples do not count retroactively.

| Observation                                                                        | Effect                                                                                     |
| ---------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------ |
| Sample: linked, named, not fully imported; `Stalled` or (`Downloading` and no ETA) | Add one strike. At five, check the client again before deleting the torrent and its files. |
| Other state, including paused, completed, failed or unknown                        | Keep prior strikes. Do not add a strike or delete.                                         |
| Any reconciled poll: item absent, unlinked, fully imported or replaced             | Forget the item's strikes.                                                                 |
| Session replacement or process restart                                             | Forget the session's strikes.                                                              |

A release must still have the same name, category and add time, and still be stalled, at the live
check. Only an acknowledged deletion blocklists the release for its movie or series and records
`download_failed` for outstanding coverage with origin `stall_cleanup`. A refused deletion leaves
coverage intact and may be retried at the next qualifying sample. Cleanup does not inspect files.

## Acceptance

- `[VC-1]` Given a stub qBittorrent that answers `rid=0` with a full update of torrents A and B,
  then `rid=1` with A's state changed to `stalledDL` and B in `torrents_removed`: the second `Poll`
  returns only A, with status `Stalled` and A's other fields unchanged, and the stub received
  `rid=0` then `rid=1`. — demonstrates `[SO-2.1]`
- `[VC-2]` For each row of the `[CT-4.1]` state table, plus `"someFutureState"`, a single-torrent
  full update produces the listed status. A torrent with `eta: 8640000` and `category: ""` yields
  `ETA` 0 and `Category` "". — demonstrates `[SO-3]`
- `[VC-3]` Given a stub that issues the cookie `QBT_SID_9999` at login and answers one `maindata`
  call with `403`: the session logs in again, retries with `QBT_SID_9999`, and the poll succeeds.
  When `403` repeats, the poll fails with `Unauthorized`. After any failed poll, the next request
  carries `rid=0`. — demonstrates `[SO-2.1]`
- `[VC-4]` Given a client created with a password, `ListClients` returns `has_password: true` and
  no password. An `UpdateClient` without a password followed by a forced login sends the original
  password to the stub. — demonstrates `[SO-7.1]`
- `[VC-5]` Through the generated Go client against the test database and a stub qBittorrent:
  `CreateClient`, and within 5 s `GetQueue` lists the stub's torrents. An `UpdateClient` with
  another URL moves polling to a second stub. A `DeleteClient` stops all requests to it and removes
  the client from `GetQueue`. A duplicate name returns `AlreadyExists`. — demonstrates `[SO-1.2]`
- `[VC-6]` Under `testing/synctest`, with `Queue` over a test-registered driver whose `Poll` fails
  three times with the message `stub down` and then returns one item named `fake-item`: the client
  state is unreachable with `stub down`, retries happen at 2 s, 4 s and 8 s, and the state then
  becomes connected with `fake-item` in the snapshot. — demonstrates `[SO-4.2]`
- `[VC-7]` A `WatchQueue` stream receives `snapshot` first. When one of two items changes its
  progress, the next item event is `items_changed` with exactly that item. A poll with no change
  publishes no item event. — demonstrates `[SO-5]`
- `[VC-8]` A `Subscribe` caller that reads nothing while 257 events are published receives `Resync`
  and then a closed channel. — demonstrates `[SO-5]`
- `[VC-9]` Given stub qBittorrents reporting WebAPI `2.11.0` and `2.10.4`, with ids A and B: the
  session sends each request below, and the stub records the listed form values. `Categories`
  returns the stub's `{"tv": …, "movies": …}` keys as `["movies", "tv"]`. A `403` on `Delete`
  makes the session log in once and retry. — demonstrates `[SO-8]`

  | Call                                      | WebAPI 2.11.0                                                      | WebAPI 2.10.4      |
  | ----------------------------------------- | ------------------------------------------------------------------ | ------------------ |
  | `Pause([A, B])`                           | `/torrents/stop`, `hashes=A\|B`                                    | `/torrents/pause`  |
  | `Resume([A])`                             | `/torrents/start`, `hashes=A`                                      | `/torrents/resume` |
  | `Delete([A], true)`                       | `/torrents/delete`, `deleteFiles=true`                             | same               |
  | `Add` with a magnet and category `movies` | `/torrents/add`, `urls`=the magnet, `category=movies`              | same               |
  | `Add` with a file and no category         | `/torrents/add`, one `torrents` part with the bytes, no `category` | same               |

- `[VC-10]` Through the generated Go client, each request below returns `InvalidArgument` and the
  stub receives no request: `PauseDownloads` with ids `all`, `A|B`, an uppercase hash, or none;
  `AddDownload` with `https://example.org/x.torrent`, with a magnet followed by a newline and a
  second magnet, with a magnet without `xt`, or with a file of 8 MiB plus one byte. — demonstrates
  `[SO-8]`
- `[VC-11]` `Add` against a stub answering `415`, `409`, or `200` with body `Fails.` fails with
  `Rejected`, and `AddDownload` returns `InvalidArgument`. A stub answering `200` with `Ok.` or
  `202` succeeds. — demonstrates `[SO-8]`
- `[VC-12]` Through the generated Go client against the test database: `PauseDownloads` returns
  `NotFound` for an unknown client id, and `Unavailable` for a disabled client and for a client
  whose stub is down. Against a stub that switches A to `stoppedDL` when stopped, `PauseDownloads`
  for A is followed on an open `WatchQueue` by `items_changed` with A as `DOWNLOAD_STATUS_PAUSED`.
  — demonstrates `[SO-8]`
- `[VC-13]` A client test renders the page over a router transport built from the generated
  `DownloadQueueService`, with a snapshot of items A1 and A2 on client A and B1 on client B.
  Selecting all three and pressing Pause sends `PauseDownloads` for A with A1 and A2, and for B
  with B1. The Delete dialog shows the data-deletion warning and no checkbox, and confirming on A1
  sends `delete_files: true`. Adding a magnet with category `tv` sends `AddDownload` with both. A call failing
  with the message `client down` shows `client down`. — demonstrates `[SO-8]`
- `[VC-14]` Through the generated Go client against the test database and a stub qBittorrent:
  after `CreateClient` with URL `U` and password `hunter2`, the row's `settings` contains `U`, and
  its `secrets` starts with `v1:` and does not contain `hunter2`. After a restart with another
  encryption key, `ListClients` still returns `U` and `has_password: true`, the client state is
  unreachable with `stored credentials cannot be decrypted, enter them again`, and the stub
  receives no request. An `UpdateClient` with a new password makes the client connect. —
  demonstrates `[SO-7.1]`
- `[VC-15]` `TestMemoryChild` (`docs/project_foundation.spec.md` `[CT-10]`) also starts a stub
  qBittorrent with 2,000 torrents. Each torrent carries every field qBittorrent 5.0 sends, with an
  80-character `name` and `content_path` and a 300-character `magnet_uri`. The child creates a
  client for the stub, waits until `GetQueue` lists 2,000 items, and holds a `WatchQueue` stream
  open through the idle period. During that period the stub changes the progress of 50 torrents on
  every poll. `TestMemoryBudget` passes within the unchanged budgets of 32 MiB idle and 64 MiB
  peak RSS. — demonstrates `[SO-2.1]`
- `[VC-20]` Through the generated Go client, `DeleteDownloads` with `delete_files` false or absent
  returns `InvalidArgument` and the stub receives no request. With `true`, the stub receives
  `deleteFiles=true`. — demonstrates `[SO-8]`, `[SO-9]`
- `[VC-21]` A linked, unimported, `Stalled` item earns one strike per ten-minute sample, not per
  queue poll. At the fifth strike it is deleted with `deleteFiles=true` and blocklisted with
  `download_failed` origin `stall_cleanup`. A torrent that has recovered at the live check is not deleted.
  An item that turns healthy between strikes keeps its count and is not deleted. Disappearance,
  a lost link and a session replacement each forget the count. An unlinked, `Completed`, `Failed`,
  `Unknown`, empty-name or ambiguously linked item earns none. A refused removal writes no
  blocklist and no history. — demonstrates `[SO-9]`
- ~~`[VC-16]` A client test renders `/settings` over a router transport built from the generated
  services. It lands on `/settings/download-clients`, with Download clients marked current in the
  section menu and Settings in the sidebar. `ListClients` returns `Seedbox` with username `admin` and
  `has_password: true`, and `NAS` disabled. The `WatchQueue` snapshot has `Seedbox` unreachable
  with `stored credentials cannot be decrypted, enter them again`. The list shows that error on
  `Seedbox` and Disabled on `NAS`. Saving `Seedbox`'s dialog untouched sends `UpdateClient`
  without `password`, and typing `hunter2` first sends `password: "hunter2"`. Adding a client
  named `NAS`, answered with `AlreadyExists` and the message `name taken`, keeps the dialog open
  and shows `name taken`. Confirming Delete on `NAS` sends `DeleteClient` with its id. With
  `ListClients` empty, the settings panel offers Add client, and the downloads page shows a link to
  `/settings/download-clients` with Add disabled. — demonstrates `[SO-1.2]`~~
- `[VC-16.1]` A client test renders `/settings` over a router transport built from the generated
  services. It lands on `/settings/download-clients`, with Download clients marked current in the
  section menu and Settings in the sidebar. `ListClients` returns `Seedbox` with username `admin` and
  `has_password: true`, and `NAS` disabled. The `WatchQueue` snapshot has `Seedbox` unreachable, and
  `ListIssues` returns a `client_misconfigured` issue for `Seedbox` with the message
  `Seedbox: stored credentials cannot be decrypted, enter them again`. The list shows `Seedbox`
  Unreachable with that message and View issue to `/issues#<id>`, and Disabled on `NAS`. Opening
  `/settings/download-clients?edit=<Seedbox id>` opens `Seedbox`'s dialog. Saving it untouched
  sends `UpdateClient` without `password`, and typing `hunter2` first sends `password: "hunter2"`.
  Adding a client named `NAS`, answered with `AlreadyExists` and the message `name taken`, keeps
  the dialog open and shows `name taken`. Confirming Delete on `NAS` sends `DeleteClient` with its
  id. The downloads page shows `Seedbox`'s issue above the table, with Edit client. With
  `ListClients` empty, the settings panel offers Add client, and the downloads page shows a link to
  `/settings/download-clients` with Add disabled. — demonstrates `[SO-1.2]`, `[SO-4.2]`
- `[VC-17]` Two qBittorrent stubs have the same torrent hash. After the client moves to the second
  stub, `DeleteDownloads` with the first session ID returns `FailedPrecondition` and sends no
  delete request. The current ID deletes only the named torrent on the second stub. A missing
  session ID returns `InvalidArgument`. The browser refuses to submit a confirmation if its stream
  has shown a replacement session. — demonstrates `[SO-8]`
- `[VC-18]` On a migrated test database, two enabled clients fail one poll each and `ListIssues`
  returns no issues. After their second consecutive failures, it returns one `client_unreachable`
  issue per client, each naming its own client and error. A successful poll for one client removes
  only its issue. With an issue present again, disabling or deleting that client while a poll is
  in flight leaves no issue for it once the operation completes. The other client's issue remains. — demonstrates `[SO-4.2]`
- `[VC-19]` On a migrated test database, after a restart with another encryption key, a client has
  one `client_misconfigured` issue naming it and `stored credentials cannot be decrypted, enter them
  again`, before any poll. An `UpdateClient` with a new password removes that issue. —
  demonstrates `[SO-4.2]`

## Caveats

- `[C-1]` qBittorrent before 5.0 reports `pausedDL` and `pausedUP`; 5.0 and later report
  `stoppedDL` and `stoppedUP`. `[CT-4.1]` maps both.
- ~~`[C-2]` The future cleanup cannot reuse Autoscan's "five passes" threshold: passes here are 2 s
  apart, not 10 minutes. It has to count elapsed time per item id.~~
- `[C-2.1]` Autoscan's five passes are 10 minutes apart; polls here are 2 s apart. `[CT-10]` earns
  at most one strike per item per 10 min, so the fifth strike is at least 40 min after the first. Counts are in memory and a restart restarts them, as in Autoscan.
- `[C-3]` Polling never stops while a client is enabled, even with no browser connected, because
  in-process consumers read the same state.
- ~~`[C-4]` The admin API has no authentication (`docs/project_foundation.spec.md` `[NG-1]`), so
  anyone who reaches it can change client URLs and credentials.~~
- ~~`[C-4.1]` `DownloadClientService` and `DownloadQueueService` are not public services, so only
  the private listener serves them, to the owner Caddy admits over Tailscale
  (`docs/authentication.spec.md` `[G-2.2]`). Adding either to `publicServices` would let anyone
  Cloudflare Access admits change client credentials and delete downloaded files.~~
- `[C-4.2]` `DownloadClientService` and `DownloadQueueService` are not public services, so only
  the private listener serves them, to whoever Caddy admits over Tailscale
  (`docs/authentication.spec.md` `[G-2.3]`). Adding either to `publicServices` would let anyone
  Cloudflare Access admits change client credentials and delete downloaded files.
- `[C-5]` `WatchQueue` sends a speed total every two seconds even when no items change
  (`docs/home.spec.md` `[CT-3]`). After a disconnect, the client receives a new snapshot.
- `[C-6]` An action takes effect on the client at once, but the page shows it only after the next
  poll, up to 2 s later (`[KD-4]`).
- ~~`[C-7]` The standalone queue writes no history or blocklist on delete. Once grabbing tracks
  library downloads, deleting a tracked grab through Armadarr will blocklist that release.
  Removing it directly in qBittorrent will not (`docs/grabbing.spec.md` `[CT-5]`). An untracked
  torrent still has no library title to blocklist.~~
- `[C-7.1]` Deleting a tracked grab through Armadarr, manually or by `[CT-10]`, blocklists that
  release. Removing it directly in qBittorrent does not (`docs/grabbing.spec.md` `[CT-5]`). An
  untracked torrent has no library title to blocklist and is never removed by the cleanup.
- `[C-8]` The endpoint names and response codes in `[CT-4.1]` come from the qBittorrent 5.0 WebAPI
  wiki and `WebAPI_Changelog.md`, read, not checked against the host's qBittorrent.
- ~~`[C-9]` Removing qui is a plex-nix change: drop `services.qui`, its secret and its exposure.
  qui sat behind Authelia. Armadarr's API has no authentication (`[C-4]`) and can now delete
  downloaded files, so it must stay behind Tailscale or Authelia.~~
- `[C-9.1]` Removing qui is a plex-nix change: drop `services.qui`, its secret and its exposure.
  The downloads page replaces it on the admin surface (`[C-4.1]`).
- `[C-10]` Memory grows with the client's whole torrent list, seeding torrents included. By
  estimate from struct and JSON sizes, not measurement, each torrent costs about 0.6 KB between
  the session and `Queue` under `[KD-17]`, against 5 to 10 KB as `map[string]any`. A full update
  (`rid=0`, after every failure) briefly adds about 6 KB per torrent while the response decodes.
  `[VC-15]` measures 2,000 torrents with 50 changes per poll. It does not measure the memory retained
  when a slow subscriber fills its buffer with large deltas.
- ~~`[C-11]` Failures that prevent a session from opening still appear on Downloads. They do not
  create a poller issue because no poll ran.~~
- `[C-12]` After a single failed poll, the client shows Unreachable without an error.
  `ClientState.error` stays in `WatchQueue`, but no screen shows it (`docs/tasks.spec.md`
  `[KD-16]`).
- `[C-13]` Saving a client clears its issue, as its new session opens. An outage that persists
  shows again after two consecutive failed polls.
