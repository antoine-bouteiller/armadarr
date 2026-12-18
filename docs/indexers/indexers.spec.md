---
title: Indexers
kind: umbrella
status: amended
author: Antoine Bouteiller
date: 2026-12-07
module:
  - app/backend/internal/core/indexers
  - app/backend/internal/services/indexers
  - proto/armadarr/v1/indexers.proto
  - app/backend/internal/database/migrations
  - app/backend/cmd/armadarr
  - app/frontend/src/features/indexers
  - app/frontend/src/routes/settings/indexers
  - app/frontend/src/features/sources
related:
  - docs/database_schema.spec.md
  - docs/grabbing.spec.md
  - docs/download_clients.spec.md
  - docs/tasks.spec.md
  - docs/release_parsing.spec.md
  - docs/project_foundation.spec.md
  - docs/authentication.spec.md
---

## Why

Prowlarr holds the indexers today, EZTV, Knaben, LimeTorrents, Nyaa.si and YggReborn, and serves
them to Sonarr and Radarr as Torznab feeds that both apps search and poll for RSS. Armadarr
replaces all three, so it queries the sites itself with drivers compiled into the binary
(`docs/database_schema.spec.md` `[KD-15]`). A site can decline an automated request. YggReborn is a
private French tracker, wanted only when the other sites have nothing to take. This umbrella owns
the indexers domain: configuration, the driver boundary, search and fetch, call records, backoff
and health.

- ~~`[G-1]` Show the built-in indexers on `/indexers`.~~
- `[G-1.1]` Show the built-in indexers on `/settings/indexers`, configured the same way as
  subtitle providers. Let the operator enable, disable and test them, configure their search
  tier and RSS, and add or remove named Torznab feeds.
- `[G-2]` Give grabbing one search call that queries every eligible indexer and returns
  normalized, deduplicated releases, and one fetch call that turns a release into a magnet link or
  a torrent file for the download client.
- `[G-3]` Query a last-resort indexer only when the other indexers returned no release that
  grabbing accepts.
- `[G-4]` Poll the indexers' recent releases and hand new ones to grabbing
  (`docs/indexers/rss.spec.md`).
- ~~`[G-5]` Use Byparr when sites challenge a direct request.~~
- `[G-5.1]` Report a challenge as `blocked` without retrying it. Other sources remain available.
- `[G-6]` Ship drivers for EZTV, Knaben, LimeTorrents, Nyaa.si, YggReborn and generic Torznab
  (`docs/indexers/drivers.spec.md`).
- `[G-7]` Show each indexer's health and Prowlarr's per-indexer statistics, back off from a
  failing indexer, and report a lasting failure as an issue.
- `[NG-1]` Choosing, rejecting and grabbing releases, and the interactive search screen.
  `docs/grabbing.spec.md` owns them.
- `[NG-2]` Cardigann definitions and extra instances of the five built-in sites. Only Torznab feeds
  can be added or removed.
- `[NG-3]` Usenet (`docs/database_schema.spec.md` `[NG-2]`).
- `[NG-4]` Serving Torznab or Newznab to other applications, and Prowlarr's application sync.
  Armadarr is the only caller.
- `[NG-5]` A seeding policy per indexer. The import deletes the download, and any share limit is
  a qBittorrent setting, so no indexer carries a ratio or seeding time.

## Design

- `[PI-1]` Drivers translate, the domain decides: a driver turns one site into `[CT-3]` releases.
  Rate limits, backoff, deduplication, call records and issues belong to the domain and are the
  same for every driver, as for download clients (`docs/download_clients.spec.md` `[PI-2]`).
- `[PI-2]` A failing indexer never fails a search: the search returns what the others found and
  names the indexers that failed or were skipped.
- `[PI-3]` Indexer credentials stay on the server. An API key, passkey or link that embeds either never reaches
  an API response, a log line or a stored row in plaintext (`[CT-3]`).

| Leaf                            | Owns                                                                                          |
| ------------------------------- | --------------------------------------------------------------------------------------------- |
| `docs/indexers/drivers.spec.md` | The v1 drivers: request mapping, parsing, settings and minimum request interval of each site. |
| `docs/indexers/rss.spec.md`     | The RSS job and batch handoff. Production registration awaits grabbing's evaluator.           |
| `docs/indexers/byparr.spec.md`  | Deferred leaf. The direct-request implementation has no solver configuration or companion.    |

| Decision                   | Choice                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            | Rationale                                                                                                                                                                                     |
| -------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `[KD-1]` Driver interface  | A driver opens a session from stored settings, opened secrets and an `*http.Client` supplied by the application. The session searches, lists recent releases and fetches a release (`[CT-2.1]`).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  | Challenge handling stays outside drivers. Every v1 site can list recent releases without terms, so `Recent` is part of every driver.                                                          |
| `[KD-2]` Query             | A query carries title identifiers, ordered titles, year, season and episode. Each driver uses what its site accepts.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              | Grabbing knows the alternate titles. The indexers domain does not read the library.                                                                                                           |
| `[KD-3]` Last resort       | The operator can change the search tier and RSS for each indexer. Last resort requires RSS off. Automatic search uses the requested tier. Grabbing asks the last-resort tier only after regular search returned no accepted release. Interactive search queries both tiers.                                                                                                                                                                                                                                                                                                                                                                                                                                       | RSS would bypass the tier order. YggReborn defaults to last resort because grabs count against its ratio rule (`[NG-5]`).                                                                     |
| `[KD-4]` Fan-out           | Search and RSS poll sources concurrently, with at most five calls in flight per batch. Calls to one indexer run one at a time, at least its `MinInterval` apart, across searches, RSS and fetches. An indexer call has a 60 s deadline.                                                                                                                                                                                                                                                                                                                                                                                                                                                                           | Optional Torznab feeds do not increase concurrent response buffering in a batch. Nyaa.si and YggReborn require spacing.                                                                       |
| `[KD-5]` Deduplication     | Releases with the same info-hash are one release, kept from the indexer with the lowest `priority`, then the lowest id. A release without an info-hash is never merged.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           | Knaben aggregates other public sites, so the same torrent comes back from several indexers. Priority already breaks ties between equal releases (`docs/database_schema.spec.md` `[CT-7]`).    |
| `[KD-6]` Backoff           | After a failed call, automatic searches and RSS skip the indexer for 5 min, doubling up to 6 h, or until `Retry-After` when that is later. A successful call resets it. Interactive searches and tests call the indexer anyway. Backoff is kept in memory.                                                                                                                                                                                                                                                                                                                                                                                                                                                        | A blocked or broken site stops costing every search a deadline. The operator can still see what the site answers. `docs/database_schema.spec.md` `[KD-12]` keeps backoff out of the database. |
| `[KD-7]` Fetch             | A release that carries a magnet link becomes the magnet without a request. Otherwise the session resolves the release through its HTTP client to a magnet or a torrent file of at most 8 MiB.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     | `docs/download_clients.spec.md` `[KD-14]` accepts no HTTP URL and no file over 8 MiB, and only the session holds the cookie or passkey a private site needs.                                  |
| `[KD-8]` Response bound    | A driver reads at most 2 MiB of a search or recent-list response. A larger body is an `invalid_response` failure.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 | Five parallel calls stay within the server's peak budget (`docs/project_foundation.spec.md` `[CT-10]`). The largest v1 page, 100 Knaben hits, is a few hundred KB.                            |
| `[KD-10]` Issues           | The second consecutive failed call, or a session that cannot open, is an issue of the source `indexers.calls` (`[CT-5]`). A successful call, disabling or removing the indexer clears it.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         | One failure is often transient.                                                                                                                                                               |
| `[KD-11]` Settings and API | One durable row per built-in kind and one row per added Torznab feed. Settings can change without changing the row ID. API keys and passkeys are sealed with aad `indexers.secrets:<id>`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         | Disabling an indexer preserves its settings, identity and statistics.                                                                                                                         |
| ~~`[KD-12]` Screen~~       | ~~`/indexers` is a top-level page.~~                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |                                                                                                                                                                                               |
| `[KD-12.1]` Screen         | `/settings/indexers` lists built-ins and saved feeds with an Enable switch, Test with its elapsed time, status and statistics for a selected 1-, 7-, 30- or 90-day period. Those controls live in `app/frontend/src/features/sources` and are shared with `docs/subtitles/providers.spec.md` `[KD-8.1]`. Every row has an Advanced button for Last resort, RSS and supported settings. On YggReborn it opens even before a passkey is saved. Switching Last resort on clears and locks RSS. Switching it off unlocks RSS without turning it on. A dedicated Add Torznab indexer action appears below the list. Only Torznab entries can be removed. `/indexers` redirects to `/settings/indexers` with its query. | The five built-ins stay visible without a setup step. Indexers, subtitle providers and download clients are configured from Settings.                                                         |

## Outcome

- `[SO-1]` The operator manages the built-in indexers and adds or removes Torznab feeds from
  `/settings/indexers`. Search tier and RSS are configurable. YggReborn requires a passkey. Credentials
  are write-only. — demonstrated by `[VC-5]`, `[VC-7]`, `[VC-8]`, `[VC-9]`
- `[SO-2]` One search queries every eligible indexer of the requested tier in parallel and returns
  deduplicated releases. A failing indexer only loses its own results. — demonstrated by `[VC-1]`
- `[SO-3]` A failing indexer backs off and a lasting failure is an issue that clears on recovery.
  No site is called faster than its minimum interval. — demonstrated by `[VC-2]`, `[VC-3]`
- `[SO-4]` A release becomes a magnet link or a torrent file of at most 8 MiB, and its grab is
  counted. — demonstrated by `[VC-4]`
- `[SO-5]` `/settings/indexers` shows Prowlarr's per-indexer queries, grabs, failures and response time over
  the last 90 days at most. — demonstrated by `[VC-6]`
- ~~`[SO-6]` Every v1 site returns releases with Byparr handling challenges and RSS forwarding new releases.~~
- `[SO-6.1]` Site drivers return releases from direct responses. A challenge yields a source failure, not another request. The RSS job offers one deduplicated batch to its evaluator. — demonstrated by `docs/indexers/drivers.spec.md` `[VC-1]`, `[VC-3]` and `docs/indexers/rss.spec.md` `[VC-1]`, `[VC-2]`

## Contracts

### [CT-1] Schema

Kind: schema · Anchor: `app/backend/internal/database/migrations/00009_indexers.sql`

The `indexers` migration creates and seeds the tables of `docs/database_schema.spec.md` `[CT-7]`.
Each built-in kind has one disabled row. Driver policy provides priority and the initial RSS
and search tier for each kind (`docs/indexers/drivers.spec.md`). Torznab rows are not seeded. The migration adds `indexers.prune` to `task_name`
and `issue_source`, `indexers.calls` to `issue_source`, and the reasons of `[CT-5]` to `issue_reason`.

### [CT-2.1] Driver interface

~~`[CT-2]` Fetch returned only file bytes.~~

Kind: api · Anchor: `app/backend/internal/core/indexers/driver.go#Session`

```go
// app/backend/internal/core/indexers/driver.go
type Driver interface {
	Kind() Kind
	// MinInterval is the shortest time the site allows between two requests.
	MinInterval() time.Duration
	// MediaKinds lists the kinds the site carries. A search for another kind skips the indexer.
	MediaKinds() []MediaKind
	// Open validates the settings and the opened secrets, nil when there are none. It does no I/O.
	Open(settings, secrets json.RawMessage, client *http.Client) (Session, error)
}

type Session interface {
	Search(ctx context.Context, q Query) ([]Release, error)
	// Recent returns the site's latest releases for movies and series, without terms.
	Recent(ctx context.Context) ([]Release, error)
	// Fetch resolves a release without a known magnet to a magnet or file.
	Fetch(ctx context.Context, r Release) (Torrent, error)
}

type Query struct {
	MediaKind MediaKind
	Titles    []string // most specific first
	Year      int
	TMDBID    int32
	TVDBID    int32  // 0 for a movie
	IMDbID    string // "" when unknown
	Season    int    // 0 when the query names none
	Episode   int    // 0 for a season or a movie
}

type Failure string // an indexer_call_failure value

type Error struct {
	Failure    Failure
	RetryAfter time.Duration // from Retry-After, 0 when absent
	Err        error
}
```

Every session method returns `*Error` for every site failure. The domain spaces and times out calls
(`[KD-4]`). A session never retries by itself.

### [CT-3] Release

Kind: type · Anchor: `app/backend/internal/core/indexers/release.go#Release`

```go
// app/backend/internal/core/indexers/release.go
type Release struct {
	IndexerID   int32
	Title       string    // as the site publishes it
	InfoHash    string    // 40 lowercase hex characters, "" when the site gives none
	Magnet      string    // "" when none
	TorrentURL  string    // "" when none; may embed a credential
	DetailsURL  string
	SizeBytes   int64     // 0 when unknown
	Seeders     int       // -1 when unknown
	Leechers    int       // -1 when unknown
	PublishedAt time.Time // zero when unknown
}
```

- A release has a magnet link, a torrent URL or a details URL that its session can resolve.
- `TorrentURL` leaves the domain only inside a `Release`. The domain never logs it, never writes it
  to `indexer_calls`, and the API never sends it to the browser. A caller that stores or shows a
  release keeps the other fields (`[PI-3]`).

### [CT-4.1] Indexers domain

~~`[CT-4]` Search could return an error only for cancellation or an empty eligible set.~~

Kind: api · Anchor: `app/backend/internal/core/indexers/indexers.go#Indexers`

```go
// app/backend/internal/core/indexers/indexers.go
func New(store *Store, drivers []Driver, client *http.Client, issues *tasks.Reporter, m *tasks.Manager) *Indexers

type Tier int // Regular, LastResort

type SearchKind int // Automatic, Interactive

type Outcome struct {
	IndexerID int32
	Failure   Failure       // "" when the call succeeded
	Skipped   bool          // in backoff, not called
	Elapsed   time.Duration
}

type SearchResult struct {
	Releases []Release // deduplicated (`[KD-5]`)
	Outcomes []Outcome // one per eligible indexer
}

// Search queries enabled indexers that carry q.MediaKind.
// Automatic uses only the requested tier. Interactive ignores tier.
func (x *Indexers) Search(ctx context.Context, kind SearchKind, tier Tier, q Query) (SearchResult, error)

type RSSSource struct {
	ID       int32
	Priority int32
}

// RSSSources returns enabled RSS indexers. It does not filter out indexers in backoff.
func (x *Indexers) RSSSources(ctx context.Context) ([]RSSSource, error)

// Recent polls one RSS indexer's recent releases.
func (x *Indexers) Recent(ctx context.Context, indexerID int32) ([]Release, error)

type Torrent struct {
	Magnet string // set when the release has one
	File   []byte // set otherwise
}

func (x *Indexers) Fetch(ctx context.Context, r Release) (Torrent, error)
func (x *Indexers) Test(ctx context.Context, indexerID int32) (Outcome, error)
func (x *Indexers) Stats(ctx context.Context, since time.Time) ([]Stats, error)
```

- `Search` returns an error when the store cannot read configuration or credentials, no eligible indexer exists, or `ctx` ends. A local read failure is not an indexer failure. Site failures are outcomes (`[PI-2]`).

| `SearchKind`  | Indexers queried (enabled, carrying `q.MediaKind`) | In backoff (`[KD-6]`)         |
| ------------- | -------------------------------------------------- | ----------------------------- |
| `Automatic`   | The requested tier only (`[KD-3]`)                 | Not called, outcome `Skipped` |
| `Interactive` | Both tiers                                         | Called anyway                 |

- `Recent` skips an indexer that is no longer RSS-eligible or is in backoff (`[KD-6]`). It returns
  a non-nil error for a skip, without opening a session or recording a call. Actual polls write an
  `rss` row. A successful response with no releases is not a skip.
- `Fetch` writes one `grab` row, with `elapsed_ms` `NULL` for a magnet link.
- `Test` calls the session's `Recent` directly. It bypasses enabled state, RSS eligibility and
  backoff, but requires a configured passkey for YggReborn. It writes one `test` row for a call
  it makes. A test of a disabled indexer does not create an active issue or backoff.
- A create or update seals or clears credentials in the same transaction as the row settings. A row
  whose stored secrets fail to open has no session.

### [CT-5] Issues

Kind: boundary · Anchor: `app/backend/internal/core/indexers/call.go#reconcile`

| Event                                                       | Reconcile in the scope named by the decimal indexer id                                                |
| ----------------------------------------------------------- | ----------------------------------------------------------------------------------------------------- |
| Second or later consecutive failed call                     | One issue with reason `indexer_failing`, the indexer id as subject, and a message naming the failure. |
| Session that cannot open: secrets that fail to open, `Open` | One issue with reason `indexer_misconfigured`, without waiting for a second failure.                  |
| Successful call, disable or removal                         | An empty set.                                                                                         |

A skipped call is neither a failure nor a success. Tests of disabled indexers do not open issues.
The fix link opens `/settings/indexers?focus=<indexer id>` (`docs/tasks.spec.md` `[CT-5]`).

### [CT-6.1] API

~~`[CT-6]` An update retained an omitted Torznab API key even when replacing the feed URL.~~

Kind: api · Anchor: `proto/armadarr/v1/indexers.proto#IndexerService`, `app/backend/internal/services/indexers/service.go#Register`

```proto
// proto/armadarr/v1/indexers.proto
service IndexerService {
  rpc ListIndexers(ListIndexersRequest) returns (ListIndexersResponse); // NO_SIDE_EFFECTS
  rpc CreateTorznabIndexer(CreateTorznabIndexerRequest) returns (CreateTorznabIndexerResponse);
  rpc GetTorznabCategories(GetTorznabCategoriesRequest) returns (GetTorznabCategoriesResponse); // NO_SIDE_EFFECTS
  rpc UpdateIndexer(UpdateIndexerRequest) returns (UpdateIndexerResponse);
  rpc DeleteTorznabIndexer(DeleteTorznabIndexerRequest) returns (DeleteTorznabIndexerResponse);
  rpc TestIndexer(TestIndexerRequest) returns (TestIndexerResponse);
  rpc GetIndexerStats(GetIndexerStatsRequest) returns (GetIndexerStatsResponse); // NO_SIDE_EFFECTS
}

message Indexer {
  int32 id = 1;
  IndexerKind kind = 2;
  string name = 3;
  bool enabled = 4;
  reserved 5;
  reserved "priority";
  bool last_resort = 6;
  bool rss = 7;
  bool has_passkey = 8;
  google.protobuf.Timestamp backoff_until = 9;
  IndexerSettings settings = 10;
  bool has_api_key = 11;
}

message CreateTorznabIndexerRequest {
  string name = 1;
  TorznabSettings settings = 2;
  optional string api_key = 3;
  optional bool last_resort = 4;
  optional bool rss = 5;
}

message GetTorznabCategoriesRequest {
  string url = 1;
  oneof credential {
    string api_key = 2;
    int32 saved_indexer_id = 3;
  }
  bool use_byparr = 4; // docs/indexers/byparr.spec.md [CT-4]
}

message TorznabCategory {
  int32 id = 1;
  string label = 2;
}

message GetTorznabCategoriesResponse {
  repeated TorznabCategory movies = 1;
  repeated TorznabCategory series = 2;
}

message DeleteTorznabIndexerRequest {
  int32 id = 1;
}

message UpdateIndexerRequest {
  int32 id = 1;
  optional bool enabled = 2;
  IndexerSettings settings = 3;
  oneof credential_change {
    string passkey = 4;
    google.protobuf.Empty clear_passkey = 5;
    string api_key = 6;
    google.protobuf.Empty clear_api_key = 7;
  }
  optional bool last_resort = 8;
  optional bool rss = 9;
  optional string name = 10; // Torznab only
}
```

`IndexerSettings` contains one settings case for each driver with editable settings
(`docs/indexers/drivers.spec.md` `[CT-1]`). A supplied case must match the row's driver and
replaces its settings. Kind and built-in names are read-only. Names are unique.
Creating a Torznab feed requires a name and feed URL. It creates a disabled row. Deletion
accepts only Torznab IDs and removes their call history.

The Torznab dialog loads category labels from the draft feed URL and saves selected IDs.
It loads on reopen for an existing feed and offers **Load categories** for a new or changed
URL. The movie and series dropdowns stay visible and disabled until categories load for the
current URL. Each allows multiple selections and shows a checkmark next to each selected option.
No selection means all categories.
Changing the URL clears selections for the old feed. A lookup error does not clear saved filters
for the same URL. Saved IDs missing from a successful lookup appear as unavailable until deselected.

`GetTorznabCategories` is private and uses the same URL validation, deadline and response-size
limit as the driver. It does not change settings or statistics. It can use a saved API key
only if the requested URL matches that Torznab row's saved URL. It never returns credentials.

Changing the Torznab feed URL clears its saved API key in the same transaction unless the update supplies a replacement. Editing category filters at the same URL preserves the key.

Other omitted update fields keep their saved values, except that setting Last resort turns RSS off
when RSS is omitted. A request explicitly enabling RSS in the last-resort tier returns
`InvalidArgument`. Switching to regular does not turn RSS back on. On create, omitted RSS
uses the Torznab default unless the feed is last resort.

API key changes apply only to Torznab, and passkey changes only to YggReborn. New secrets must
be nonblank. Saving credentials does not enable a disabled source without an explicit enable.
Clearing the YggReborn passkey disables it atomically. Enabling or testing it without a
passkey returns `FailedPrecondition`. `ListIndexers` serves only the private surface
(`docs/authentication.spec.md`) and returns all five built-ins plus saved Torznab feeds.

## Acceptance

Criteria use stub drivers registered by the test unless they name a v1 driver.

- `[VC-1]` Given indexers A (priority 10) and B (priority 20) that both return info-hash H, C
  that fails with `unreachable`, and last-resort D: an automatic regular search returns H once
  with A's id, reports C's failure, never calls D, and writes one `automatic_search` row each for
  A, B and C, C's with its failure. An automatic last-resort search calls only D. An interactive
  search calls all four. — demonstrates `[SO-2]`
- `[VC-2]` After C fails, an automatic search within 5 minutes skips C and an interactive one calls
  it. A second consecutive failure stores `indexer_failing` for C. A failure carrying
  `Retry-After: 900` skips C for 15 minutes. A success clears the issue and the backoff. —
  demonstrates `[SO-3]`
- `[VC-3]` With a driver whose `MinInterval` is 2 s, a search, a `Recent` and a `Fetch` of a
  release without a magnet link, started together, reach the stub at least 2 s apart on a fake
  clock. — demonstrates `[SO-3]`
- `[VC-4]` `Fetch` of a release with a magnet link returns it without a request and writes a
  `grab` row with `elapsed_ms` `NULL`. A release with only a torrent URL returns the stub's file
  and a row with `elapsed_ms` set. A 9 MiB file fails with `invalid_response`. — demonstrates
  `[SO-4]`
- `[VC-5]` An empty installation lists the five disabled built-ins. Enabling Knaben, testing it
  with a stub, and disabling it keep the same indexer ID and statistics. `TestIndexer` reports the
  stub's failure and writes one `test` row. — demonstrates `[SO-1]`
- `[VC-6]` Given call rows 1, 10 and 91 days old, `indexers.prune` deletes only the last. The
  `/settings/indexers` story, fed those rows, shows the queries, grabs, failures and mean response time of
  the 7-day and 30-day periods. — demonstrates `[SO-5]`
- `[VC-7]` YggReborn's Advanced dialog opens without a passkey. The API rejects enable and
  Test until a passkey is saved. Saving `k-secret` keeps it off
  and its response exposes only `has_passkey`. A later enable succeeds. Clearing the key switches
  it off and neither storage, call rows nor logs contain `k-secret` in plaintext, even if the
  stub returns a torrent URL containing it. — demonstrates `[SO-1]`
- `[VC-8]` Switching an enabled RSS source to Last resort clears RSS. It appears only in the
  last-resort tier for automatic search and is omitted by `RSSSources`. A request that explicitly
  sets both flags fails. Moving back to regular keeps RSS off until the operator turns it on.
  — demonstrates `[SO-1]`
- `[VC-9]` Add two named Torznab feeds with different URLs. Both appear disabled with distinct
  IDs. An optional API key is reported only as set. Editing or deleting one leaves the other
  and all five built-ins intact. The API refuses deletion of a built-in. Loading categories
  from a stub feed exposes its labels, not editable numeric IDs. Saving a selected label
  stores the matching ID. A failed refresh of the same feed preserves that selection.
  — demonstrates `[SO-1]`

## Caveats

- `[C-1]` Grabbing, not `Indexers.Search`, applies `[KD-3]` per uncovered target
  (`docs/grabbing.spec.md` `[CT-1]`).
- `[C-2]` Grabbing keeps interactive results server-side behind handles so the browser never
  holds the torrent URL (`[CT-3]`, `docs/grabbing.spec.md` `[CT-4]`).
- `[C-3]` All six drivers replay sanitized recordings of real listings. These tests check request mapping and release parsing offline, not live site availability.
