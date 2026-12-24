---
title: Activity
status: review
author: Antoine Bouteiller
date: 2026-12-21
module:
  - proto/armadarr/v1/activity.proto
  - app/backend/internal/services/activity
  - app/backend/internal/core/activity
  - app/backend/internal/core/subtitles
  - app/backend/cmd/armadarr
  - app/backend/internal/server
  - .golangci.yml
  - app/frontend/.storybook
  - app/frontend/src/features/activity
  - app/frontend/src/features/library
  - app/frontend/src/routes/activity
  - app/frontend/src/lib/client
  - app/frontend/messages
  - docs/mockups/index.html
related:
  - docs/database_schema.spec.md
  - docs/grabbing.spec.md
  - docs/importing.spec.md
  - docs/subtitles/subtitles.spec.md
  - docs/authentication.spec.md
  - docs/styling.spec.md
  - docs/localization.spec.md
---

## Why

Grabs, imports, failed downloads and subtitle changes write `history` rows, and failed releases
and rejected subtitles write blocklist rows (`docs/database_schema.spec.md` `[CT-8]`, `[CT-9]`).
The operator cannot read them back: the navigation links to `/activity`, which shows a
placeholder, and a blocked release or subtitle can only be unblocked in the database. The operator cannot answer
"what happened to this title?" or undo a block that was wrong.

- `[G-1]` One private page lists every history event, newest first, across all titles, and can
  narrow the list to one kind of event.
- `[G-2]` The same page lists every blocked release and subtitle, and the operator can remove any
  of them.
- `[G-3]` A movie or series page shows that title's history and blocklist, with the same removal.
- `[NG-1]` New history events. Events the enum declares but no code writes (`[C-1]`) gain no
  writer here.
- `[NG-2]` Acting on an event: retrying, marking failed, or re-searching after an unblock.
  Downloads and the title page own those actions.
- `[NG-3]` Adding a blocklist entry by hand, bulk removal, and history retention or deletion.
- `[NG-4]` Activity on the public surface.

## Design

- `[PI-1]` Read-only over history: the page shows what the writers recorded and adds no state.
  Only a blocklist removal mutates.
- `[PI-2]` Each table stays with the domain that owns it (`docs/database_schema.spec.md` `[CT-2]`):
  `core/activity` reads `history` and reads and deletes `release_blocklist`, `core/subtitles` reads
  and deletes `subtitle_blocklist`, and `services/activity` composes them.

| Decision               | Choice                                                                                                                                                                                                                                                                                                                                                                                                                                     | Rationale                                                                                                                                                                                                                                                                                  |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `[KD-1]` Pages         | `/activity` shows History, `/activity/blocklist` shows Blocklist, with a two-link switch between them. Private surface only. The heading reads Activity (`nav_activity`).                                                                                                                                                                                                                                                                  | A route per list keeps each one linkable and its scroll position in browser history.                                                                                                                                                                                                       |
| `[KD-2]` Entry         | Rows with the same `event`, a non-null `download_id` and the same `occurred_at` form one entry, listing their episodes. Every other row is its own entry.                                                                                                                                                                                                                                                                                  | A season-pack grab writes one row per episode in one statement, so they share `now()` (`app/backend/internal/core/activity/queries.sql` `AddHistory`). One grab reads as one line. An import writes one row per file in its own transaction, so an imported pack shows one entry per file. |
| `[KD-3]` Paging        | History pages hold 50 entries, newest first by `(occurred_at, id)`, with a keyset cursor and a Load more button. Blocklists are not paged.                                                                                                                                                                                                                                                                                                 | History grows with every grab and import. A blocklist grows only with failures and rejections.                                                                                                                                                                                             |
| `[KD-4]` Event details | An entry carries the `data` JSON's top-level fields as strings, and the client words them per event (`[CT-1]`), as issues do with `params` (`proto/armadarr/v1/issues.proto`).                                                                                                                                                                                                                                                             | `data` is shaped by each writer and already holds the names that outlive indexers and clients. A typed message per event would duplicate every writer's shape.                                                                                                                             |
| `[KD-5]` Title label   | An entry or block names its title through `titlelabel.Format` (`app/backend/internal/core/titlelabel/titlelabel.go`) and links to `/movie/{tmdb}` or `/tv/{tmdb}`.                                                                                                                                                                                                                                                                         | Issues already render `Title (Year) S01E02–E03` this way.                                                                                                                                                                                                                                  |
| `[KD-6]` Title page    | On the private surface, a movie or series page has a History action beside Refresh metadata. It opens a dialog with a History and a Blocklist switch, each showing its count and filtered to that title, History paged as on `/activity`. The History count is `title_entries` (`[CT-1]`), not the number of loaded entries. A series includes every episode's rows. The page reads nothing from `ActivityService` until the dialog opens. | Removing a block is usually decided while looking at the title it blocks. The history is secondary, so it stays out of the page, as in Radarr and Sonarr.                                                                                                                                  |
| `[KD-7]` Removal       | Remove opens a confirmation naming the release or subtitle. Removing a release removes every block of that title for the same torrent (`[CT-3]`), so the client reads the blocklist again afterwards. Removing an entry already gone succeeds. Removal writes no history and triggers no search.                                                                                                                                           | A block cannot be re-added by hand (`[NG-3]`). Idempotence makes a stale list harmless. Grabbing a blocked release anyway and deleting it again writes a second row, and any remaining row would keep the release blocked.                                                                 |
| `[KD-8]` Mockup first  | `docs/mockups/index.html` gains the Activity page and the title-page dialog before the client builds them.                                                                                                                                                                                                                                                                                                                                 | The mockup fixes how a screen looks before it is built (`docs/styling.spec.md`).                                                                                                                                                                                                           |
| `[KD-9]` Filter        | `/activity` History has a pill group: All, Grabs (`grabbed`), Imports (`imported`, `file_renamed`, `file_deleted`), Failures (`download_failed`, `import_failed`), Subtitles (every `subtitle_*` event). The client sends the group's events in `ListHistoryRequest.events` and restarts from the first page. Pills show no counts. The title-page dialog has no filter.                                                                   | Filtering on the server keeps a rare group, such as Failures, from needing many Load more presses. A count would need a scan of all history on every open.                                                                                                                                 |

## Outcome

- `[SO-1]` `/activity` lists every history entry newest first, one line per grab even for a
  season pack, loads older entries on demand, and narrows to grabs, imports, failures or
  subtitles. — demonstrated by `[VC-1]`, `[VC-6]`
- `[SO-2]` Each entry names its event, title and episodes, release or subtitle name, time, and
  the details its writer recorded. — demonstrated by `[VC-2]`, `[VC-6]`
- `[SO-3]` `/activity/blocklist` lists blocked releases and subtitles together, newest first. —
  demonstrated by `[VC-3]`
- `[SO-4]` Removing a block lets the next grab or subtitle search pick that release or subtitle
  again, however many times it was blocked. — demonstrated by `[VC-4]`
- `[SO-5]` A movie or series page on the private surface opens that title's history and blocks
  in a dialog, with the same removal. — demonstrated by `[VC-2]`, `[VC-3]`, `[VC-7]`
- `[SO-6]` The public surface serves none of it. — demonstrated by `[VC-5]`, `[VC-7]`

## Contracts

### [CT-1] ActivityService

Kind: api · Anchor: null

```proto
// proto/armadarr/v1/activity.proto
service ActivityService {
  rpc ListHistory(ListHistoryRequest) returns (ListHistoryResponse) {
    option idempotency_level = NO_SIDE_EFFECTS;
  }
  rpc ListBlocklist(ListBlocklistRequest) returns (ListBlocklistResponse) {
    option idempotency_level = NO_SIDE_EFFECTS;
  }
  rpc RemoveBlocklistEntry(RemoveBlocklistEntryRequest) returns (RemoveBlocklistEntryResponse);
}

message TitleRef {
  LibraryMediaKind kind = 1;
  int32 id = 2;       // movies.id or series.id
  int32 tmdb_id = 3;  // response only
  string label = 4;   // response only: `Title (Year) S01E02–E03`
}

message ListHistoryRequest {
  optional TitleRef title = 1; // kind and id only; unset lists every title
  string cursor = 2;           // empty for the newest page
  repeated HistoryEvent events = 3; // empty lists every event
}

message ListHistoryResponse {
  repeated HistoryEntry entries = 1; // at most 50
  string next_cursor = 2;            // empty when no older entry exists
  int32 title_entries = 3;           // all entries of `title`; set only with `title` and an empty cursor
}

enum HistoryEvent {
  HISTORY_EVENT_UNSPECIFIED = 0;
  HISTORY_EVENT_GRABBED = 1;
  HISTORY_EVENT_IMPORTED = 2;
  HISTORY_EVENT_DOWNLOAD_FAILED = 3;
  HISTORY_EVENT_IMPORT_FAILED = 4;
  HISTORY_EVENT_FILE_DELETED = 5;
  HISTORY_EVENT_FILE_RENAMED = 6;
  HISTORY_EVENT_SUBTITLE_DOWNLOADED = 7;
  HISTORY_EVENT_SUBTITLE_UPGRADED = 8;
  HISTORY_EVENT_SUBTITLE_TRANSLATED = 9;
  HISTORY_EVENT_SUBTITLE_REPAIRED = 10;
  HISTORY_EVENT_SUBTITLE_DELETED = 11;
  HISTORY_EVENT_SUBTITLE_BLOCKLISTED = 12;
}

message HistoryEntry {
  HistoryEvent event = 1;
  google.protobuf.Timestamp occurred_at = 2;
  TitleRef title = 3;
  string source_title = 4;
  // The `data` JSON's top-level fields, numbers and booleans in their JSON text.
  map<string, string> params = 5;
}

message ListBlocklistRequest {
  optional TitleRef title = 1; // kind and id only; unset lists every title
}

message ListBlocklistResponse {
  repeated BlocklistEntry entries = 1; // newest blocked_at first
}

message SubtitleBlockKey {
  SubtitleProviderKind provider = 1;
  string provider_subtitle_id = 2;
}

message BlocklistEntry {
  oneof key {
    int32 release_id = 1;           // release_blocklist.id
    SubtitleBlockKey subtitle = 2;
  }
  TitleRef title = 3;
  string source_title = 4;          // release name, or subtitle title
  google.protobuf.Timestamp blocked_at = 5;
  string quality = 6;               // release only
  string indexer_name = 7;          // release only; empty when the indexer was deleted
  string reason = 8;                // release only: `operator` or `stall_cleanup`
  string language = 9;              // subtitle only
}

message RemoveBlocklistEntryRequest {
  oneof key {
    int32 release_id = 1;
    SubtitleBlockKey subtitle = 2;
  }
}

message RemoveBlocklistEntryResponse {}
```

`HistoryEvent` mirrors `history_event` one to one; a value added to the database enum is added
here in the same change.

| Request                                                                                                                                                  | Error                                       |
| -------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------- |
| A `TitleRef` naming no library title                                                                                                                     | `NotFound`, reason `library_item_not_found` |
| A `TitleRef` without a kind or a positive `id`, an unspecified or unknown event, a cursor the server did not issue, no `key`, or an unspecified provider | `InvalidArgument`                           |

Both carry an `ErrorDetail` (`docs/localization.spec.md` `[CT-4]`). `reason` on a release block is
a code because the stored `message` is an English sentence, which the client may not show
(`docs/localization.spec.md` `[PI-1]`): `Removed stalled download` becomes `stall_cleanup` and
`Removed by operator` becomes `operator`.

The writers record these `params`, all scalars. The client words the closed values and shows an
unknown one as written. IDs (`client_id`, `indexer_id`, `media_file_id` and
`provider_subtitle_id`) are not shown, so an `imported` entry shows no `params`.

| Event                                   | Shown `params`                                                                        | Closed values                                                                                                     |
| --------------------------------------- | ------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------- |
| `grabbed`                               | `indexer_name`, `client_name`, `quality`, `origin`, optional `size_bytes` and `score` | `origin`: `manual`, `automatic`                                                                                   |
| `download_failed`                       | `origin`, `blocklisted`                                                               | `origin`: `armadarr` (deleted in Armadarr), `stall_cleanup`, `operator` (resolved a missing download), `external` |
| `subtitle_downloaded`                   | `language`, `provider`                                                                | `provider`: `opensubtitlescom` (OpenSubtitles.com), `gestdown` (Subvault)                                         |
| `subtitle_translated`                   | `language`, `source_path`                                                             |                                                                                                                   |
| `subtitle_repaired`, `subtitle_deleted` | `language`                                                                            |                                                                                                                   |
| `subtitle_blocklisted`                  | `language`, `provider`, `reason`                                                      | `reason`: `forced_shape`, `full_shape`, `truncated`, `rejected`                                                   |

### [CT-2] History paging

Kind: invariant · Anchor: null

Entries are ordered by `occurred_at` descending, then by the entry's smallest row `id`
descending. `next_cursor` encodes the last entry's `(occurred_at, id)` to the microsecond, as
PostgreSQL stores it. The next page holds entries strictly after it in that order. An entry's rows
are never split across pages, and no entry appears twice in one walk. A row newer than the cursor
appears only after reloading the first page. `events` filters rows before they form entries and
before paging, so a cursor walks only matching entries. The global query uses the `history (occurred_at)` index and a title query
the `(movie_id, occurred_at)` or `(series_id, occurred_at)` index; no migration is needed.

### [CT-3] Blocklist ownership

Kind: boundary · Anchor: null

```go
// app/backend/internal/core/activity; movieID and seriesID both 0 lists every title
func (s *Store) ListBlocklist(ctx context.Context, movieID, seriesID int32) ([]ReleaseBlock, error)
func (s *Store) Unblock(ctx context.Context, id int32) error

// app/backend/internal/core/subtitles
func (s *Service) ListBlocklist(ctx context.Context, movieID, seriesID int32) ([]SubtitleBlock, error)
func (s *Service) Unblock(ctx context.Context, provider, providerSubtitleID string) error
```

`services/activity` merges both lists by `blocked_at` and dispatches removal on the key's kind.
Neither core package reads the other's table. `services/activity` imports no sibling service, and
its `depguard` rule in `.golangci.yml` enforces that.

`activity.Store.Unblock` deletes the row and, in the same statement, every `release_blocklist` row
of the same title whose `info_hash` or `alternate_hash` equals either hash of that row. Blocks of
other torrents, and of the same torrent for another title, stay. `subtitles.Service.Unblock`
deletes the one row its primary key names.

## Acceptance

- `[VC-1]` Seed, oldest first: a grab of _Show_ S01E02 and S01E03 under `download_id` `abc`; a
  grab of S01E02, S01E03 and S01E04 under `def` with the same `occurred_at` as `abc`, which has
  non-zero microseconds; an import of S01E02 from `abc`; then 48 `subtitle_downloaded` rows for
  _Oppenheimer (2023)_. `ListHistory` returns 50 entries, the last being the `def` grab labelled
  `S01E02–E04`, and a cursor. After one more `subtitle_downloaded` row is inserted, the cursor page
  returns exactly the `abc` grab labelled `S01E02–E03`, and an empty cursor. With `events`
  `[IMPORTED]` and no cursor, `ListHistory` returns only the import and an empty cursor. —
  demonstrates `[SO-1]`
- `[VC-2]` An _Oppenheimer_ `grabbed` row with `data` `{"indexer_name":"Nyaa","size_bytes":4200000000,"score":-5}`
  returns `params` `indexer_name=Nyaa`, `size_bytes=4200000000`, `score=-5`, and an _Oppenheimer_
  `download_failed` row with `{"origin":"external","blocklisted":false}` returns
  `blocklisted=false`. `ListHistory` filtered to series _Show_ returns its episode rows and none of
  _Other_'s or _Oppenheimer_'s. With a two-episode grab and one import for _Show_, its
  `title_entries` is 2; without `title` it is 0. A filter naming a deleted series returns
  `NotFound`, and the cursor `x` returns `InvalidArgument`. — demonstrates `[SO-2]`, `[SO-5]`
- `[VC-3]` Through the private listener of the server that `app/backend/cmd/armadarr` starts: with
  a release block for _Show_ at 10:00, written by the stalled cleanup, whose indexer was then
  deleted, a subtitle block for _Show_ at 11:00, and a release block for _Oppenheimer_ at 12:00,
  `ListBlocklist` returns them in the order _Oppenheimer_, subtitle, release, the release with
  `reason` `stall_cleanup` and an empty `indexer_name`. Filtered to _Show_, it returns the subtitle
  then the release. — demonstrates `[SO-3]`, `[SO-5]`
- `[VC-4]` _Show_ has three release blocks: one on `h1` with alternate hash `h1b`, one on `h1b`
  alone, and one on `h2`. _Oppenheimer_ has one on `h1`. Removing _Show_'s first entry through
  `RemoveBlocklistEntry` makes `activity.Store.Blocked` false for _Show_ on `h1` and on `h1b`, and
  leaves it true for _Show_ on `h2` and for _Oppenheimer_ on `h1`. Removing it again succeeds. With
  `opensubtitlescom` subtitles `1` and `2` and `gestdown` subtitle `1` blocked, removing
  `opensubtitlescom` `1` makes the subtitle search offer it again and still exclude the other two.
  — demonstrates `[SO-4]`
- `[VC-5]` `TestSurfacesMountSelectedServices` in `app/backend/internal/server/server_test.go`
  lists the three `ActivityService` procedures: served on the private surface, not found on the
  public one. — demonstrates `[SO-6]`
- `[VC-6]` A Storybook story of `/activity` with a stubbed client shows a season-pack grab as one
  row reading `Show (2020) S01E02–E03`, its indexer name and size, linking to `/tv/{tmdb}`.
  Load more requests the returned cursor and appends the older entries. Pressing Failures sends
  `events` `[DOWNLOAD_FAILED, IMPORT_FAILED]` with an empty cursor and replaces the list. Every
  `HistoryEvent` value and every closed value in `[CT-1]` has an `en` and a `fr` label. —
  demonstrates `[SO-1]`, `[SO-2]`
- `[VC-7]` A title-page story on the private surface sends no `ActivityService` request until
  History is pressed. The stub answers with 50 entries, `title_entries` 63 and two blocks of one
  torrent. The dialog then shows only that title's rows, and its switches read `History 63` and
  `Blocklist 2`. Confirming Remove on one block sends `RemoveBlocklistEntry` with its key, the
  stub's blocklist is now empty, both rows disappear and the switch reads `Blocklist 0`. On the
  public surface the page shows no History action and sends no `ActivityService` request. —
  demonstrates `[SO-5]`, `[SO-6]`

## Caveats

- `[C-1]` No code writes `import_failed`, `file_deleted`, `file_renamed` or `subtitle_upgraded`
  today. The page labels them, but they appear only once a writer exists.
- `[C-2]` `history` and both blocklists cascade on title deletion (`[CT-8]`, `[CT-9]` in
  `docs/database_schema.spec.md`), so a deleted title's activity disappears from `/activity`.
  `history` also cascades on episode deletion, so a pack's entry stops listing a deleted episode.
- `[C-3]` `imported` and `download_failed` rows carry `client_id` but no client name, so their
  entries cannot name a client that was renamed or deleted.
- `[C-4]` No index serves `events`. On PostgreSQL 18.7 with 1,000,000 synthetic rows, a grouped
  page read about 250 rows through the `[CT-2]` indexes in under 1 ms, and a filter matching 20
  rows scanned the whole table in 14 ms. Add an `(event, occurred_at)` index only if a real history makes a
  filter slow.
- `[C-5]` Unblocking a subtitle does not overrule the checker. If the search downloads it again and
  the check still finds it invalid, it is blocked again (`docs/subtitles/subtitles.spec.md`
  `[KD-4]`).
