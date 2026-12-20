---
title: Plex
status: implementing
author: Antoine Bouteiller
date: 2026-12-19
module:
  - app/backend/internal/core/plex
  - app/backend/internal/integrations/plex
  - app/backend/internal/services/plex
  - app/backend/internal/core/library
  - app/backend/internal/core/settings
  - app/backend/internal/core/tasks
  - app/backend/internal/database/migrations
  - app/backend/cmd/armadarr
  - proto/armadarr/v1/plex.proto
  - app/frontend/src/features/plex
  - app/frontend/src/features/issues
  - app/frontend/src/features/tasks
  - app/frontend/src/lib/client/api.ts
  - app/frontend/messages
  - app/frontend/src/routes/settings
related:
  - docs/library/catalog.spec.md
  - docs/library/metadata.spec.md
  - docs/database_schema.spec.md
  - docs/tasks.spec.md
  - docs/transcoding.spec.md
  - docs/authentication.spec.md
---

## Why

Autoscan kept Plex in step with the library: a Telegram `/plex` command linked the account, every
import refreshed the Plex section holding the new file, and a job selected each item's preferred
audio stream. Armadarr replaces Autoscan, so it takes over the three jobs, from its settings
instead of Telegram. It also describes each title in its metadata language: the native language
for a native title, the foreign language otherwise (`docs/library/catalog.spec.md` `[KD-9.1]`,
`[CT-10]`). Plex fetches its own metadata in the section's language, so a French film shows its
English title and summary. Plex's per-item `languageOverride` preference fixes that for the titles
that need it.

- `[G-1]` Link Plex from the settings through Plex sign-in, choosing the server and the Plex Home
  user Armadarr acts for, with no environment variable and no restart.
- `[G-2]` Link every catalogued title to its Plex item, and scan the title's folder into Plex when
  Armadarr adds a file or Plex lacks the title.
- `[G-3]` Fetch each native title's Plex metadata in the native language, and leave every other
  title on the section's default.
- `[G-4]` Select, for the chosen user, each file's original-language audio, and for a native title
  its forced native subtitle or none.
- `[G-5]` Call Plex only for work whose wanted state changed, and recover from a failed call, a
  restart and an override changed in Plex by hand.
- `[NG-1]` Sidecar metadata files such as NFO. Plex reads them only in a section set to its NFO
  agents, whose guids the lookup does not match (`[C-3]`).
- `[NG-2]` Plex fields other than the metadata language and the selected streams, such as titles,
  posters or collections.
- `[NG-3]` A per-title language setting beyond the original-language override
  (`docs/library/catalog.spec.md` `[KD-9.1]`).
- `[NG-4]` Several servers or users, and shared users outside the account's Plex Home.
- `[NG-5]` Telling Plex about removed files or titles. Plex's own scan and trash settings handle
  removals.
- `[NG-6]` Signing in to Armadarr with Plex (`docs/authentication.spec.md`).

## Design

- `[PI-1]` Armadarr stores what it applied, and a sync touches only the titles and files whose
  stored state differs from what the rules give now. Events only shorten the wait: a missed event
  costs latency, not correctness.
- `[PI-2]` Plex is read to find drift, never as the record of what to apply.
- `[PI-3]` The library stays unaware of Plex. It lists titles and files and signals a publication.
  The plex domain owns every Plex call.
- `[PI-4]` Plex tokens never leave the backend.

| Decision                 | Choice                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           | Rationale                                                                                                                                                                                                                                                                                                                                   |
| ------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `[KD-1]` Sign-in         | `/settings/plex` has a Connect button. It opens a tab, calls `StartPlexLink`, which creates a strong PIN on plex.tv, and points the tab at Plex's auth page for that PIN. The page then calls `CheckPlexLink` every 2 s until the PIN carries a token or expires, and Armadarr stores the account token. One attempt is pending at a time, kept in memory. The client identifier is random at the first sign-in and reused by every later one.                                                                                                                                                                                                                   | Plex's PIN flow, as in Autoscan. Plex asks clients to reuse their identifier, so the account lists one Armadarr device. The tab opens on the click, so popup blockers allow it. The settings page survives the sign-in, and no redirect URL needs registering.                                                                              |
| `[KD-2]` Server and user | After sign-in, the page lists the servers the account owns and the account's Plex Home users. The operator picks one of each and, for a protected user, may enter its PIN, sent only when entered. Armadarr stores the first of the server's non-relay connections, local first, whose `/identity` answers with the server's machine identifier, the server's `accessToken` read with the account token, and, for a user other than the owner, the server's `accessToken` read with the switched user's token.                                                                                                                                                   | Only an owned server accepts metadata edits. Plex.tv and the server take different tokens. The connection check rejects a stale address before anything is stored. The PIN is not stored: the switched token does not need it again (`[C-5]`).                                                                                              |
| `[KD-3]` Tokens per call | The account token authorizes plex.tv calls only. The server token authorizes section reads, listings, item reads, preference writes, refreshes and scans. The user token, or the server token for the owner, authorizes stream reads and stream writes.                                                                                                                                                                                                                                                                                                                                                                                                          | Plex keeps stream selection per user (`[C-6]`), while only the owner edits items.                                                                                                                                                                                                                                                           |
| `[KD-4]` Selection reset | Saving another server deletes every `plex_items` and `plex_parts` row. Saving another user on the same server deletes every `plex_parts` row. Unlinking deletes the setting and every row. Unlinking and saving another server also clear every `plex.sync` issue scope. Each reset and its setting write share one transaction, which locks the `plex.link` row. A run writes each row in a transaction that holds a share lock on that row and finds the server and user it started with still stored. A new sign-in keeps the server and user until the operator saves a selection.                                                                           | Rating keys and part ids belong to a server, and stream choices to a user (`[PI-1]`). A run in flight during a selection change cannot write rows for the old selection.                                                                                                                                                                    |
| `[KD-5]` Metadata rule   | A native title's `languageOverride` is the TMDB code of the native language (`docs/library/catalog.spec.md` `[CT-10]`), such as `fr-FR`. Every other title's is empty, meaning the section's default.                                                                                                                                                                                                                                                                                                                                                                                                                                                            | Only native titles need Plex to differ from the section. An empty override keeps the section setting in charge of the rest, so a section language change in Plex still applies to them.                                                                                                                                                     |
| `[KD-6]` Applied state   | `plex_items` holds one row per title Armadarr scanned or looked up: the title folder and when it requested its scan, when it last looked the title up, the Plex `rating_key`, the applied override, and whether a refresh is still owed. `plex_parts` holds one row per file of a matched title: the file's path, size and modification time when it synced, the Plex part id, the applied audio language, the native language whose subtitle rule it applied, and when it checked (`[CT-3]`).                                                                                                                                                                   | Without stored state, finding the work means reading every Plex item (`[PI-1]`).                                                                                                                                                                                                                                                            |
| `[KD-7]` Pending work    | The plex domain computes the work in Go from the library's title list (`[CT-4]`) and its own rows, in one read of each. A title without a file has none. A title whose scan is under a minute old, or whose covering section reports `refreshing`, waits for the next run. Otherwise the run does, per title, the first pending step of scan and lookup. After a lookup, or when neither is pending, it does the stream step of each pending file. The steps are in the table below the flowchart.                                                                                                                                                               | One database read per run decides the work, with no Plex call when nothing is pending. A scan request returns before Plex indexes the folder, and the section reports `refreshing` only once the scan starts, so the minute covers that gap (`[C-8]`). The hour spaces out titles and files Plex has not picked up.                         |
| `[KD-8]` Folder scan     | `GET /library/sections/{id}/refresh?path=<title folder>` on the section of the title's kind with a location that is the title folder's parent or an ancestor of it, compared by whole path segments. The scan stores the title folder and `scanned_at`. When the stored folder differed, it also clears the key, override and lookup, and deletes the title's `plex_parts` rows. It deletes the `plex_parts` row of each file whose recorded path, size or modification time differs. Without a covering section, the title gets `plex_item_missing` naming its root folder, and a row without key whose scan and lookup are now, so the hourly rule retries it. | Autoscan refreshed every section of the kind with the file's directory. The covering section is enough, and the title folder holds every file and sidecar of the title. A moved title can keep a valid key in its old section, and a changed file can keep its part at the same path, so neither is trusted after the change.               |
| `[KD-9]` Item lookup     | A title with a stored key reads that item. One without, or whose key Plex no longer knows, is looked up by the `tmdb://` guid of a movie or the `tvdb://` guid of a show, in the listing of the section that covers its folder (`[KD-8]`). A run lists each section at most once, page by page, decoding each page as a stream. Storing a key other than the row's deletes the title's `plex_parts` rows.                                                                                                                                                                                                                                                        | Rating keys survive a metadata refresh but not a re-match or re-add, and part ids belong to the item. Another section can hold the same title, such as a 4K copy. Plex may force pagination, and the listing is a few MB for 2,000 titles, so the stream keeps it out of the memory budget (`docs/project_foundation.spec.md` `[CT-10]`).   |
| `[KD-10]` Metadata apply | For a found title, read the item's override. When it differs from `[KD-5]`, write it, then store the key, the override and a refresh owed. Refresh the item when a refresh is owed. Then store the key, the override and `checked_at`, and clear the refresh owed. A failed read or write leaves the row unchanged. A failed refresh leaves the refresh owed.                                                                                                                                                                                                                                                                                                    | The first sync after linking reads every item once and writes and refreshes only the native titles. A failure stays pending, so the next run retries it. Plex already holds the written override after a failed refresh, so only the stored flag keeps the refresh pending.                                                                 |
| `[KD-11]` Stream apply   | For a pending file, find its part by path among the item's parts, read the part's streams with the user token, and write only the selections that differ from `[CT-6]`, for that part alone. Then store the file's path, size and modification time, the part id, the rule applied and `checked_at`. A part not found stores a row without a part id or rule. A failed read or write leaves the row unchanged.                                                                                                                                                                                                                                                   | A file plays in the right language without the operator touching it, and a second run makes no call.                                                                                                                                                                                                                                        |
| `[KD-12]` Schedule       | `plex.sync` runs on the schedule `*/15 * * * *`, every quarter hour, with a backoff of 5 min doubling up to 1 h. The library calls its `Published` hook once per publication, after its catalog commit, and `app/backend/cmd/armadarr` wires the hook to request a `plex.sync` run.                                                                                                                                                                                                                                                                                                                                                                              | An import reaches Plex within seconds, as Autoscan's webhook did, without the library knowing Plex (`[PI-3]`). The period catches what no hook signals, such as a scan finding a file or a subtitle download.                                                                                                                               |
| `[KD-13]` Drift backstop | `plex.verify` runs on the schedule `0 2 * * *`, daily at 02:00. It reads every Plex item that has a keyed row, and clears `checked_at` on the row of an item that Plex no longer knows or whose override differs from `[KD-5]`. It never writes to Plex. The next `plex.sync` run looks those titles up again without a scan. A stream the user picks in Plex stays.                                                                                                                                                                                                                                                                                             | Catches overrides edited in Plex and re-matched items (`[G-5]`). Clearing the lookup reuses the sync path instead of a second writer, and keeps the key for `[KD-9]` to compare. A daily slot is the longest period a schedule expresses (`docs/tasks.spec.md` `[KD-2.1]`). A stream choice in Plex is the viewer's decision for that file. |
| `[KD-14]` Unlinked Plex  | Without a selected server and user in `plex.link`, both jobs succeed without a Plex call or a row change.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        | Plex is optional, and an unlinked server is not a fault.                                                                                                                                                                                                                                                                                    |

```mermaid
flowchart TD
  T["Title with a file, server selected"] --> S{"Scan under 1 min old, or section refreshing?"}
  S -- yes --> W["Wait for the next run"]
  S -- no --> P{"First pending step"}
  P -- scan --> SC["Scan the title folder, store scanned_at"]
  P -- none --> F
  P -- lookup --> K{"Stored key?"}
  K -- yes --> I["Read the item"]
  K -- no --> G["Look up by guid in the section listing"]
  I -- "key unknown to Plex" --> G
  G -- "not found" --> NK["Store checked_at without key"]
  G -- found --> I
  I --> D{"Override differs from KD-5?"}
  D -- yes --> O["Write override, store key, override, refresh owed"]
  O --> R["Refresh item"]
  D -- "no, refresh owed" --> R
  D -- no --> U["Store key, override, checked_at, clear refresh owed"]
  R -- ok --> U
  R -- fails --> B["Refresh still owed"]
  U --> F["Stream step for each pending file"]
  I -- "read fails" --> X["Row unchanged"]
  O -- "write fails" --> X
```

| Step   | Pending when                                                                                                                                                                                                                                                                                                                                                  |
| ------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| scan   | no row; the row records another title folder; a file or sidecar added after `scanned_at`; a file whose `plex_parts` row records another path, size or modification time; the row has no key and its lookup is at least as recent as `scanned_at` but over an hour old; or a file's row has no part id, was checked after `scanned_at` and is over an hour old |
| lookup | the row has no lookup since `scanned_at`, a refresh owed, or a key and an override other than `[KD-5]`                                                                                                                                                                                                                                                        |
| stream | for each file of a keyed title: no `plex_parts` row; a row with a part id whose rule differs from `[CT-6]`; a sidecar added after `checked_at`; or a row without part id checked over an hour ago                                                                                                                                                             |

A subtitle download rescans the folder and rechecks the file's streams. A transcode keeps the file's
row and `added_at` but changes its path or content. The scan step catches it through the recorded
path, size and modification time, and deletes the row, so the stream step reads the new part.

## Outcome

- `[SO-1]` The operator links Plex from `/settings/plex` with Plex's sign-in page, then picks an
  owned server and a Plex Home user. Nothing is configured by environment, and no token reaches
  the browser. — demonstrated by `[VC-1]`
- `[SO-2]` A file Armadarr publishes gets a scan of its title folder requested from Plex once the
  task slot is free, usually within seconds. A title or file Plex lacks is rescanned hourly and
  becomes an issue after 24 h. A transcoded or moved file is rescanned too. — demonstrated by `[VC-2]`, `[VC-4]`
- `[SO-3]` A native title shows its native title and summary in Plex, and every other title keeps
  the section's language, within two scheduled `plex.sync` runs of its first file's publication
  once Plex has indexed the folder, and by the first run after a setting change. Plex is
  called only for titles whose wanted override changed. — demonstrated by `[VC-3]`
- `[SO-4]` For the chosen user, each file plays its original-language audio, and a native title
  shows only its forced native subtitle. A file with several audio streams and none in the
  original language is an issue. —
  demonstrated by `[VC-4]`
- `[SO-5]` A failed call and an override edited in Plex converge without operator action. —
  demonstrated by `[VC-3]`, `[VC-5]`

## Contracts

### [CT-1] Plex link

Kind: config · Anchor: `app/backend/internal/core/settings/plex.go#PlexLink`, `app/backend/internal/core/plex/store.go#save`

```json
{
  "client_identifier": "5f0c…",
  "account_token": "…",
  "linked_at": "2026-12-19T10:00:00Z",
  "server": {
    "machine_identifier": "a1b2…",
    "name": "nas",
    "url": "http://192.168.1.10:32400",
    "token": "…"
  },
  "user": { "uuid": "c3d4…", "title": "Antoine", "token": "" }
}
```

This is the sealed `plex.link` setting (`docs/database_schema.spec.md` `[CT-3]`). `CheckPlexLink`
writes `account_token` and `linked_at`, and `client_identifier` on the first link. `StartPlexLink`
uses the stored `client_identifier`, or a new one kept with the attempt. `SelectPlexTarget` adds
`server` and `user`, both or neither. `user.token` is empty for the owner, whose stream calls use
`server.token`. Every Plex call sends `Accept: application/json`, `X-Plex-Product: Armadarr` and
the client identifier.

```mermaid
stateDiagram-v2
  [*] --> Unlinked
  Unlinked --> Account: CheckPlexLink returns a token
  Account --> Linked: SelectPlexTarget
  Linked --> Linked: SelectPlexTarget, rows reset per KD-4
  Linked --> Linked: new sign-in replaces account_token
  Account --> Unlinked: UnlinkPlex
  Linked --> Unlinked: UnlinkPlex
```

### [CT-2] Plex settings service

Kind: api · Anchor: `proto/armadarr/v1/plex.proto#PlexService`, `app/backend/internal/services/plex/plex.go#Register`

```proto
// proto/armadarr/v1/plex.proto
service PlexService {
  rpc GetPlex(GetPlexRequest) returns (GetPlexResponse) {
    option idempotency_level = NO_SIDE_EFFECTS;
  }
  rpc StartPlexLink(StartPlexLinkRequest) returns (StartPlexLinkResponse);
  rpc CheckPlexLink(CheckPlexLinkRequest) returns (CheckPlexLinkResponse);
  rpc ListPlexTargets(ListPlexTargetsRequest) returns (ListPlexTargetsResponse) {
    option idempotency_level = NO_SIDE_EFFECTS;
  }
  rpc SelectPlexTarget(SelectPlexTargetRequest) returns (SelectPlexTargetResponse);
  rpc UnlinkPlex(UnlinkPlexRequest) returns (UnlinkPlexResponse);
}

message PlexLink {
  bool account_linked = 1;
  string server_name = 2; // empty until a target is selected
  string user_title = 3;
  google.protobuf.Timestamp linked_at = 4;
}

message PlexServer {
  string machine_identifier = 1;
  string name = 2;
}

message PlexUser {
  string uuid = 1;
  string title = 2;
  bool owner = 3;
  bool protected = 4; // SelectPlexTarget may include a PIN
}

message GetPlexRequest {}
message GetPlexResponse { PlexLink link = 1; }
message StartPlexLinkRequest {}
message StartPlexLinkResponse {
  string auth_url = 1;
  int64 pin_id = 2;
  google.protobuf.Timestamp expires_at = 3;
}
message CheckPlexLinkRequest { int64 pin_id = 1; }
message CheckPlexLinkResponse {
  bool linked = 1; // false while the PIN has no token
  PlexLink link = 2;
}
message ListPlexTargetsRequest {}
message ListPlexTargetsResponse {
  repeated PlexServer servers = 1; // owned servers only
  repeated PlexUser users = 2;     // the account's Plex Home, owner first
  string selected_server = 3;
  string selected_user = 4;
}
message SelectPlexTargetRequest {
  string machine_identifier = 1;
  string user_uuid = 2;
  string pin = 3; // used once, never stored
}
message SelectPlexTargetResponse { PlexLink link = 1; }
message UnlinkPlexRequest {}
message UnlinkPlexResponse {}
```

| RPC                | Errors; nothing is stored on error                                                                                                                                                                                                               |
| ------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `StartPlexLink`    | `Unavailable` when plex.tv fails. A new call replaces the pending attempt.                                                                                                                                                                       |
| `CheckPlexLink`    | `NotFound` for a PIN other than the pending attempt. `FailedPrecondition` once the PIN expired, which ends the attempt.                                                                                                                          |
| `ListPlexTargets`  | `FailedPrecondition` without an account token, or when plex.tv refuses it. `Unavailable` on any other plex.tv failure.                                                                                                                           |
| `SelectPlexTarget` | `InvalidArgument` for a server the account does not own, an unknown user or a wrong PIN. `FailedPrecondition` when the switched user's resources lack the server. `Unavailable` when no connection answers with the server's machine identifier. |

`app/backend/internal/services/plex` serves the RPCs on the admin surface only. `auth_url` is
`https://app.plex.tv/auth#?clientID=…&code=…&context[device][product]=Armadarr`.

### [CT-3] Applied state

Kind: schema · Anchor: `app/backend/internal/database/migrations/00029_plex.sql`

The `plex` migration creates `plex_items` and `plex_parts` (`docs/database_schema.spec.md`
`[CT-15.1]`), and adds `plex.sync` and `plex.verify` to `task_name` and `issue_source`, and the
reasons of `[CT-7]` to `issue_reason`.

| `plex_items` row                                    | Meaning                                                              |
| --------------------------------------------------- | -------------------------------------------------------------------- |
| `checked_at` `NULL`, `rating_key` `NULL`            | folder scanned at `scanned_at`, not looked up since                  |
| `checked_at` `NULL`, `rating_key` set               | lookup invalidated by `plex.verify`; the key is the item last synced |
| `rating_key` `NULL`, `checked_at` set               | no section covered `path`, or no Plex item matched, at `checked_at`  |
| `refresh_pending`                                   | `language_override` written to the item, its refresh not yet done    |
| `rating_key` set, `language_override` `NULL` or set | the item Armadarr last synced, and the override refreshed on it      |
| no row                                              | never scanned, or reset by a server change or unlink                 |

| `plex_parts` row | Meaning                                                                      |
| ---------------- | ---------------------------------------------------------------------------- |
| `part_id` set    | the part Armadarr last synced, the file state and the stream rule it applied |
| `part_id` `NULL` | the title's item had no part with the file's path at `checked_at`            |
| no row           | never synced, or reset by a file, folder, key, user or server change         |

Only the plex domain writes the tables. Deleting a title or file deletes its rows.

### [CT-4] Library title list and publication hook

Kind: api · Anchor: `app/backend/internal/core/library/catalog.go#ListTitleFiles`, `app/backend/internal/core/library/publication_install.go#finish`

```go
// app/backend/internal/core/library
type TitleFiles struct {
	Kind             MediaKind
	ID               int32
	TMDBID           int32
	TVDBID           int32  // 0 for a movie
	OriginalLanguage string // effective (docs/library/catalog.spec.md [KD-9.1])
	Path             string // title folder
	Files            []TitleFile
}

type TitleFile struct {
	ID             int32
	Path           string
	SizeBytes      int64
	ModifiedAt     time.Time // media_files.modified_at
	AddedAt        time.Time // media_files.added_at
	SidecarAddedAt time.Time // latest subtitle_files.added_at; zero without a sidecar
}

func (l *Library) ListTitleFiles(ctx context.Context) ([]TitleFiles, error)

type Dependencies struct {
	// …
	Published func() // called once per publication after its catalog commit; nil means none
}
```

`Publication.Finish` calls `Published` after its catalog commit, even when it then returns a
recovery error, and not after a rollback. `Publication.FinishTranscode` goes through `Finish`, so
it calls the hook once. The call is outside the library lock and must not block. The plex domain computes the wanted rules with
`Library.Languages` (`docs/library/catalog.spec.md` `[CT-10]`). It never reads the library tables
directly (`docs/database_schema.spec.md` `[PI-1]`).

### [CT-5] Plex calls

Kind: boundary · Anchor: `app/backend/internal/integrations/plex/plex.go#Client`, `app/backend/internal/integrations/plex/server.go#ReadItem`, `app/backend/internal/integrations/plex/listing.go#ListItems`

| Call                                                              | Host    | Token                  | Used by                                    |
| ----------------------------------------------------------------- | ------- | ---------------------- | ------------------------------------------ |
| `POST /api/v2/pins?strong=true`                                   | plex.tv | none                   | `StartPlexLink`                            |
| `GET /api/v2/pins/{id}`                                           | plex.tv | none                   | `CheckPlexLink`                            |
| `GET /api/v2/resources?includeHttps=1`                            | plex.tv | account, switched user | servers, connections, server tokens        |
| `GET /api/v2/home/users`                                          | plex.tv | account                | Plex Home users                            |
| `POST /api/v2/home/users/{uuid}/switch[?pin=…]`                   | plex.tv | account                | switched user token (`[KD-2]`)             |
| `GET /identity`                                                   | server  | none                   | connection check (`[KD-2]`)                |
| `GET /library/sections`                                           | server  | server                 | section kind and locations (`[KD-8]`)      |
| `GET /library/sections/{id}/refresh?path=…`                       | server  | server                 | folder scan (`[KD-8]`)                     |
| `GET /library/sections/{id}/all?includeGuids=1`                   | server  | server                 | lookup by guid, paged (`[KD-9]`)           |
| `GET /library/metadata/{rating_key}?includePreferences=1`         | server  | server                 | current override (`[KD-10]`, `[KD-13]`)    |
| `PUT /library/metadata/{rating_key}/prefs?languageOverride=…`     | server  | server                 | write the override (`[KD-10]`)             |
| `PUT /library/metadata/{rating_key}/refresh`                      | server  | server                 | refetch metadata (`[KD-10]`)               |
| `GET /library/metadata/{rating_key}/allLeaves`                    | server  | server                 | a show's episode parts (`[KD-11]`)         |
| `GET /library/metadata/{rating_key}`                              | server  | user                   | a part's streams and selection (`[KD-11]`) |
| `PUT /library/parts/{part_id}?audioStreamID=…&subtitleStreamID=…` | server  | user                   | select streams (`[KD-11]`)                 |

The override is the `value` of the `languageOverride` setting under `Preferences`. `allLeaves`
may omit streams, so streams are read per item. A stream write omits `allParts`, which would copy
the choice to the other parts of the item's media. `subtitleStreamID=0` selects no subtitle.
`app/backend/internal/integrations/plex` returns Plex's own types, and tests point it at HTTP
stubs for plex.tv and the server.

### [CT-6] Stream rule

Kind: invariant · Anchor: `app/backend/internal/core/plex/streams.go#selections`

| Title                                  | Audio                                           | Subtitles                                                 |
| -------------------------------------- | ----------------------------------------------- | --------------------------------------------------------- |
| native (effective original = `native`) | first stream in the effective original language | the first forced stream in `native`, otherwise none (`0`) |
| foreign                                | first stream in the effective original language | untouched                                                 |

A stream's language is its `languageCode`, normalized as in `docs/transcoding.spec.md` `[CT-2]`.
An absent `forced` or `selected` reads as false. A part without an
audio stream in the original language keeps its selection, and gets `plex_audio_missing` when it
has more than one audio stream. The stored rule is the audio language and, for a native title,
the native language, so a setting change makes the file pending again. Autoscan's language sync
selected the preferred audio and cleared subtitles for French. The forced native subtitle is
kept here because Armadarr wants it for a native title (`docs/library/catalog.spec.md` `[CT-10]`).

### [CT-7] Issues

Kind: boundary · Anchor: `app/backend/internal/core/plex/sync.go#reconcile`, `app/backend/internal/core/plex/streams.go#syncFile`

| Reason               | Source                     | Scope                       | Subject   | Raised when                                                                                                         |
| -------------------- | -------------------------- | --------------------------- | --------- | ------------------------------------------------------------------------------------------------------------------- |
| `plex_unreachable`   | `plex.sync`, `plex.verify` | `run`                       | `plex`    | Plex fails or refuses the token on the section list, and the run fails                                              |
| `plex_item_missing`  | `plex.sync`                | `movie/<id>`, `series/<id>` | `plex`    | no section covers the title folder, or the title's latest file was added over 24 h ago and the lookup finds no item |
| `plex_item_missing`  | `plex.sync`                | `file/<media_file_id>`      | file path | the file was added over 24 h ago and its title's item has no part with its path                                     |
| `plex_write_failed`  | `plex.sync`                | `movie/<id>`, `series/<id>` | `plex`    | the scan, or reading, writing or refreshing the item fails, with Plex's error as message                            |
| `plex_write_failed`  | `plex.sync`                | `file/<media_file_id>`      | file path | reading or writing the part's streams fails                                                                         |
| `plex_audio_missing` | `plex.sync`                | `file/<media_file_id>`      | file path | `[CT-6]`, naming the wanted language                                                                                |

A lookup reconciles its title's scope, and a stream step its file's. A step that fails reconciles
its scope to that failure. A scan that succeeds leaves the scope untouched, since it does not show
the title is in Plex. At the end of a run, `plex.sync` clears each of its scopes whose title or
file no longer exists or whose title has no file, as `transcoding.library` does
(`docs/transcoding.spec.md` `[CT-3.1]`), since the library cannot clear a plex scope (`[PI-3]`).

## Acceptance

- `[VC-1]` With a plex.tv stub and the service: `StartPlexLink` returns an `auth_url` carrying
  the PIN code and client identifier. `CheckPlexLink` returns `linked=false` until the stub's PIN
  has a token, then stores it. `ListPlexTargets` returns the owned server but not the shared one,
  and the Home users. `SelectPlexTarget` for a protected user with PIN `1234` sends that PIN to
  the switch call, skips a connection that refuses and one whose `/identity` names another
  machine, and stores the third with the server token `S` from the account's resources and the
  user token `U` from the switched user's. Selecting the owner stores no user token. A second
  sign-in sends the stored client identifier. `GetPlex` and every response carry no token. Before
  the selection, `plex.sync` succeeds with no server call. Selecting another user deletes the
  `plex_parts` rows and keeps `plex_items`. Selecting another server deletes both and clears every
  `plex.sync` issue. A `plex.sync` run held in a stub call while that selection commits writes no
  row once released, and a selection requested while a run holds a row write waits for it, then
  deletes the row. — demonstrates `[SO-1]`
- `[VC-2]` Given two movie sections whose locations are `/media/movies` and `/media/kids`, and a
  new movie at `/media/movies/A (2020) {tmdb-1}`: the first run sends
  `refresh?path=/media/movies/A (2020) {tmdb-1}` to the first section only, and no lookup. A run
  two minutes later while the stub reports the section `refreshing` makes no lookup, and the next
  one does. Importing a movie through the library requests exactly one run after the commit,
  transcoding a file requests one, a publication whose commit is followed by a recovery error
  requests one, and a rolled-back publication requests none. A title the stub never lists gets a
  row without a key on the lookup run, no Plex call from the quarter-hour runs within the hour,
  then a rescan. Once its file is over 24 h old, the run records `plex_item_missing`, and a later
  scan-only run keeps that issue. A title under `/media/movies-4k` gets `plex_item_missing`
  naming its root and no scan, and the quarter-hour runs within the hour make no Plex call. A
  movie whose folder moves from `/media/kids` to `/media/movies` while its old key still reads is
  rescanned in `/media/movies` and looked up there by guid. A new episode of a keyed series that
  `allLeaves` never lists gets a row without a part id, no Plex call from the quarter-hour runs
  within the hour, then a rescan of the series folder, and `plex_item_missing` for the file once
  it is over 24 h old. Removing a title's last file clears its issues at the end of the next run.
  — demonstrates `[SO-2]`
- `[VC-3]` Given the setting `fr` and `en`, an `en-US` movie section holding French-original
  movie M and English-original movie H: the first lookup run writes `languageOverride=fr-FR` to M
  and refreshes it, writes nothing to H and does not refresh it, and stores `fr` and `NULL`. Every
  server call carries `S`. A second run makes no Plex call. When the stub refuses M's write, the
  run records `plex_write_failed` for M and still syncs H. The next run writes M and clears the
  issue. When the stub accepts M's write and fails its refresh twice, the next two runs each read
  `fr-FR`, write nothing and refresh M, and the third refresh clears the refresh owed. After the setting changes to `en` and `fr`, the
  next run writes an empty override to M and `en-US` to H. Changing the setting and changing it
  back before a run leaves the next run without a Plex call. — demonstrates `[SO-3]`, `[SO-5]`
- `[VC-4]` With user token `U` distinct from server token `S`, the stub answers stream reads with
  `S` as already matching `[CT-6]`, and with `U` as follows. M's part has audio `eng` (selected)
  and `fra`, and subtitles `fra` full (selected) and `fra` forced. H's part has audio `eng`
  (selected) and a `fra` subtitle selected. An episode part has audio `deu` and `spa` for an
  English-original series, and another only `deu`. The run reads streams and sends, with `U`
  only, `audioStreamID=<fra>` and `subtitleStreamID=<fra forced>` for M, nothing for H, and
  nothing for either episode. The first episode gets `plex_audio_missing`, the second no issue. A second run makes no stream call. After the setting changes to `en` and
  `en`, M is read again and gets no write, and H gets `subtitleStreamID=0`. No stream write
  carries `allParts`. After a transcode moves M's file to `.mp4` under the same file id, the next
  run rescans M's folder, and the run after finds the new part by path and writes its streams.
  The same holds when, after a scan for a new sidecar, a transcode rewrites M's `.mp4` at the same
  path with a new size before the next run. — demonstrates `[SO-2]`, `[SO-4]`
- `[VC-5]` The stub changes M's override to `de-DE` and gives H a new rating key. `plex.verify`
  writes nothing to Plex and clears both rows' `checked_at`. The next `plex.sync` run sends no
  folder scan, writes `fr-FR` back to M and refreshes it, finds H by its `tmdb://` guid, stores
  H's new key, and reads and stores H's part under the new item. — demonstrates `[SO-5]`

## Caveats

- `[C-1]` The PMS API docs (1.2.5, `libraryMetadataPutPrefs`) document the `prefs` write, and a
  published `includePreferences` response lists `languageOverride` with `fr-FR` among its values
  and an empty default. The first sync on the operator's server qualifies `[KD-10]`: a native
  movie and show should read back `fr-FR`, and a title made foreign by a setting change should
  read back empty. Whether a show's override
  localizes its episode names is undocumented. If it does not, `[SO-3]` holds for movies and
  show titles only.
- `[C-2]` Plex's docs say a refresh fetches metadata from the agent, and that locked fields do
  not update. The first sync qualifies it with `[C-1]`: after the refresh, a native title should
  show its native title and summary in Plex. A field the operator locked in Plex keeps its value.
- `[C-3]` The lookup matches the `tmdb://` and `tvdb://` guids of the Plex Movie and Plex Series
  agents. A section set to an NFO or legacy agent carries other guids, so its titles show as
  `plex_item_missing`.
- `[C-4]` The first run after linking reads every item once, and every episode once for its
  streams: about 25,000 requests on the LAN for 2,000 titles. Plex treats optional inclusions as
  requests, not guarantees, so `[KD-10]` and `[KD-11]` read per item. Trying the override in the
  section listing, or `includeOptionalElements=Stream` on `allLeaves`, is an optimization left to
  a measurement.
- `[C-5]` The PIN endpoints match Autoscan's working client and Plex's auth docs. The
  `home/users` and `switch` shapes come from Plex Web's client and a third-party probe, which also
  found that the owner switches to a protected managed user without its PIN and gets the same
  token each time. That the stored server tokens survive a new sign-in was not checked. A refused
  token shows as `plex_unreachable`, and saving the selection again replaces them.
- `[C-6]` Plex documents the part stream write as setting the calling user's selection. That a
  read with `U` reports `U`'s `selected` streams, not the owner's, was not checked. The first sync
  qualifies it: after it, the chosen user should play each synced file in its original language
  while the owner's choices stay unchanged. If a read reports the owner's choice, `[KD-11]` can skip a write
  `U` needs.
- `[C-7]` Plex must see the library at Armadarr's paths, as with Autoscan and plex-nix. The
  section match (`[KD-8]`) and the part match (`[KD-11]`) compare paths. A mismatch shows as
  `plex_item_missing` naming the root folder.
- `[C-8]` A folder scan request returns before the scan ends, and Plex states no duration. The
  section's `refreshing` flag is documented as whether it is scanning, and a scan not started
  within a minute escapes the gate. A missed title or file is recovered by the hourly rescan. A
  missed sidecar is not: the file keeps its old selection until its next file or sidecar change.
