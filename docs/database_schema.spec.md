---
title: Database Schema
status: amended
author: Antoine Bouteiller
date: 2026-11-29
module:
  - app/backend/internal/database/migrations
  - app/backend/internal/database/schema_test.go
related:
  - docs/project_foundation.spec.md
  - docs/download_clients.spec.md
  - docs/authentication.spec.md
  - docs/library/library.spec.md
  - docs/tasks.spec.md
  - docs/localization.spec.md
  - docs/subtitles/subtitles.spec.md
  - docs/subtitles/translation.spec.md
---

## Why

Armadarr replaces Sonarr, Radarr, Prowlarr, Bazarr, Recyclarr, Seerr and Autoscan. Each of them
keeps its own database, and several describe the same thing: a movie is a Radarr row, a Bazarr row,
a Seerr row and an Autoscan `media` row, joined only by path or TMDB id. Feature specs will land
one at a time, and without a shared schema each would invent its own identity, keys and
conventions. This spec declares every table those features need, which domain owns it, and the
constraints the database enforces.

- `[G-1]` Give every persisted concept of the replaced apps one table, owned by one domain, so a
  feature spec cites a table instead of designing one.
- `[G-2]` Keep one row per real-world thing: a movie, series, episode, video file or subtitle file
  exists once, and every app's state about it refers to that row.
- `[G-3]` Enforce references, uniqueness, closed value sets and ownership rules in the database,
  not only in Go.
- `[G-4]` Tie state derived from a file to that file, so replacing the file drops the state.
- `[NG-1]` Importing data from the existing apps. A later import tool maps their data by natural
  keys (TMDB id, path, info-hash), and the schema keeps no legacy ids for it.
- `[NG-2]` Usenet: no Usenet indexers, clients or protocol columns.
- `[NG-3]` Tags, delay profiles, release profiles, import lists and notification targets (Sonarr's
  "Connect"). Telegram and Plex refreshes stay built in and configured by environment.
- `[NG-4]` Seerr issues, 4K requests, request quotas, Plex watchlist auto-requests and per-user
  notification settings.
- `[NG-5]` Log tables. Logs go to the journal.
- `[NG-6]` Download state. The download client's queue is the truth
  (`docs/download_clients.spec.md` `[PI-1]`).

## Design

- `[PI-1]` One owner per table: a table belongs to one domain, whose store alone writes it. Other
  domains go through that domain's package (`docs/project_foundation.spec.md` `[PI-1]`).
- `[PI-2]` Store what cannot be cheaply re-derived: configuration, operator decisions, history,
  cached metadata the app filters on, and the state that spares a restart work that is not due.
  Free space, the download queue, the wanted list and indexer backoff are computed or kept in
  memory.
- `[PI-3]` Constraints over conventions: a rule that one row can check is a constraint. Rules that
  span tables, such as a movie's quality profile having `media_kind = 'movie'`, are enforced by the
  owning domain and named in its contract.

| Decision                      | Choice                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    | Rationale                                                                                                                                                                                                                                                                                                                              |
| ----------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `[KD-1.1]` Identity           | Entity tables have an `integer GENERATED ALWAYS AS IDENTITY` key that PostgreSQL assigns. External ids are unique columns. Join tables use composite keys.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                | Integers are readable across many joins, in logs and URLs. A single server needs no global uniqueness; 2³¹−1 ids per table is enough, and `int32` reaches the browser as a `number`.                                                                                                                                                   |
| `[KD-2]` Metadata source      | TMDB anchors movies and series: `tmdb_id` is required on both. A series also requires `tvdb_id`, the source of its seasons and episodes. `imdb_id` is an optional cross-reference.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        | Autoscan, Seerr and the Plex folder names (`{tmdb-N}`) use TMDB ids. Release names and the files Sonarr named follow TVDB episode order, which TMDB does not always share (`docs/library/metadata.spec.md` `[KD-4]`).                                                                                                                  |
| `[KD-3]` Episode numbering    | Episodes follow TVDB aired order, carry `tvdb_id`, and carry nullable `scene_season_number`, `scene_episode_number` and `scene_absolute_number`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          | Scene numbering differs from TVDB mostly for anime. A column per episode handles the remap without a mapping table.                                                                                                                                                                                                                    |
| `[KD-4]` Closed sets          | Closed sets are PostgreSQL enum types, including driver kinds, setting keys, quality names, languages, task names and issue reasons. A driver, setting key, language or job added later adds its values in a new migration. `quality_profiles.cutoff` stays `text` because it can name an operator-defined group.                                                                                                                                                                                                                                                                                                                                                                                                         | sqlc generates a Go type and constants for each enum, so Go and the database share one list, and the database rejects a value outside it on input. Adding a value is one `ALTER TYPE … ADD VALUE`. Removing one still takes a rename, create, cast and drop, as Autoscan's migration `20261106120000_drop_forced_removed_verdict` did. |
| `[KD-5]` JSON documents       | `text` columns decoded by the owning Go type, only for values the database never filters or joins on: driver settings, profile items, format specifications, `media_info`, history data, setting values.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  | Same choice and rationale as `docs/download_clients.spec.md` `[KD-8]`.                                                                                                                                                                                                                                                                 |
| `[KD-6]` Media files          | One `media_files` table for movie and episode files, owned by a movie or a series. Scan and import attach a series video to exactly one episode (`docs/library/scan.spec.md` `[CT-1.1]`, `docs/importing.spec.md` `[NG-2]`). A new video gets a new row.                                                                                                                                                                                                                                                                                                                                                                                                                                                                  | Subtitles reference one table. Replacing a video cascades their deletion, which Autoscan's path keys could not do: two re-downloaded subtitles inherited the verdict of the files they replaced.                                                                                                                                       |
| `[KD-7]` Media language       | `movies` and `series` store TMDB's `original_language`, which metadata refresh updates, the operator's nullable `original_language_override`, which wins when set, and `metadata_language`, the language their stored metadata is in (`docs/library/metadata.spec.md` `[KD-3.2]`). One rule over the effective original language and the `library.languages` setting decides a title's languages (`docs/library/catalog.spec.md` `[KD-9.1]`).                                                                                                                                                                                                                                                                             | A title's source language is distinct from the audio languages available in a file.                                                                                                                                                                                                                                                    |
| `[KD-8]` Activity             | One `history` table records release and subtitle events. A download maps to its media through its `grabbed` rows' `download_id`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          | One activity feed per title. Sonarr derives tracked downloads from history the same way, and no download state is stored (`[NG-6]`).                                                                                                                                                                                                   |
| `[KD-9]` Singleton settings   | `settings` is a key-value table with a JSON value per key. Each key has one owner domain.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 | Naming templates, import mode, defaults and the Plex link each exist once. A table per singleton would be a table with one row.                                                                                                                                                                                                        |
| `[KD-10]` Profiles            | The profiles domain holds quality definitions, quality profiles and custom formats. A row with a `trash_id` is managed by TRaSH guide sync.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               | They are the per-title "what to want" criteria and are referenced together by movies and series. `trash_id` lets the sync update, and delete, only the rows it created, as Recyclarr's `delete_old_custom_formats` does.                                                                                                               |
| `[KD-11]` Requests            | A request names `(media_kind, tmdb_id)` and seasons. Availability is joined from the library by `tmdb_id`, never stored.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  | A request exists before its title is in the library. A stored status would drift from the files.                                                                                                                                                                                                                                       |
| `[KD-12]` In-memory state     | Indexer, subtitle provider and translation provider backoff, queue-cleanup strikes and Telegram dialog state have no table.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               | They are short-lived and rebuild after a restart, as in Autoscan (its queue cleanup spec `[NG-3]`).                                                                                                                                                                                                                                    |
| `[KD-13]` Migrations          | Each domain's tables arrive in one migration when its first feature lands, numbered at that time. A migration follows every migration it references (`[CT-2]`).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           | A table lands with the code that uses it. Only `00001_download_clients.sql` is numbered already.                                                                                                                                                                                                                                       |
| `[KD-14]` Indexer stats       | Every indexer call and every grab writes one `indexer_calls` row (`[CT-7]`). Prowlarr's statistics are aggregates over it. The indexers domain deletes rows older than 90 days.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           | Prowlarr computes its stats from its history table the same way. Its per-application and per-host breakdowns become the call `kind`, because Armadarr is the only caller. 96 RSS polls a day for 10 indexers is under 100 000 rows in 90 days.                                                                                         |
| `[KD-15]` Indexer drivers     | Seed one row per built-in site. Operators can add named Torznab feeds and set each row's RSS and search tier.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             | Stable IDs keep statistics and release references when a driver is disabled.                                                                                                                                                                                                                                                           |
| ~~`[KD-16]` Issues~~          | ~~Only scheduled jobs have issue sources.~~                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |                                                                                                                                                                                                                                                                                                                                        |
| `[KD-16.1]` Issues            | One `issues` table holds current problems from scheduled jobs and other sources, keyed by `(source, scope, subject)` (`docs/tasks.spec.md` `[KD-8]`).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     | Problems survive a restart and share one screen and one notifier. Keeping only current problems needs no retention rule.                                                                                                                                                                                                               |
| ~~`[KD-17]` Subtitle wants~~  | ~~No table holds subtitle wants. They follow `docs/library/catalog.spec.md` `[CT-10]`. Each file of a foreign title wants a full subtitle in `foreign` and one in `native`, hearing impaired or not, which is one want when they are equal. Each file of a native title wants a forced subtitle in `native` until the file is 7 days old, and nothing after that. An embedded track in `media_info` or a non-invalid `subtitle_files` row of that language and kind meets the want. A missing full subtitle is an issue only when scheduled fallback requires user action (`docs/subtitles/subtitles.spec.md` `[KD-5.1]`). A missing forced subtitle is never an issue.~~                                                 | ~~Autoscan kept `french_profiles` and `missing_subtitles` because Bazarr owned the wanted list and forgot a released profile. Armadarr computes the wanted list (`[PI-2]`) from `original_language`, the setting and `media_files.added_at`. Most native titles have no forced subtitle, so its absence is expected.~~                 |
| `[KD-17.1]` Subtitle wants    | No table holds subtitle wants. They follow `docs/library/catalog.spec.md` `[CT-10]`. Each file of a foreign title wants a full subtitle in `foreign` and one in `native`, hearing impaired or not, which is one want when they are equal. Each file of a native title wants a forced subtitle in `native` until the file is 7 days old, and nothing after that. Only a non-invalid `subtitle_files` row of that language and kind meets the want. Only a file with a snapshot and `transcode_pending = false` can have missing wants. A missing full subtitle is an issue only when scheduled fallback requires user action (`docs/subtitles/subtitles.spec.md` `[KD-5.1]`). A missing forced subtitle is never an issue. | Armadarr computes wants (`[PI-2]`) from the title's effective original language, the setting and `media_files.added_at`. Embedded tracks do not count because a rewrite can drop them. Most native titles have no forced subtitle, so its absence is expected.                                                                         |
| `[KD-18]` Subtitle providers  | Subtitle providers have one seeded row per compiled-in driver, with a fixed `name` and a unique `kind`. The kind is `opensubtitlescom` or `gestdown`. Every provider call writes one `subtitle_provider_calls` row, and the subtitles domain deletes rows older than 90 days. `subtitle_files` and `subtitle_blocklist` name the driver kind, not the row.                                                                                                                                                                                                                                                                                                                                                                | Providers are external sources with the same operator needs as indexers: credentials, rate limits and health figures. A subtitle id is unique per driver, so a blocklist entry blocks the subtitle for every account of that driver and outlives a deleted account.                                                                    |
| `[KD-19]` Byparr              | Byparr is configured at startup and has no database state (`docs/indexers/byparr.spec.md` `[CT-1]`).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      | The endpoint belongs to the deployment, not to a source row.                                                                                                                                                                                                                                                                           |
| `[KD-20]` Task runs           | `task_runs` holds the last run of each job of the task manager (`docs/tasks.spec.md` `[CT-1.1]`): one row per job, replaced after every run. The `tasks` domain owns it with `issues`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    | A restart waits for each job's due time instead of running every daily job at once. One row per job needs no retention rule. A run's failure is an issue (`docs/tasks.spec.md` `[KD-6]`), so the row keeps none.                                                                                                                       |
| ~~`[KD-21]` Transcode state~~ | ~~No table holds transcoding results. Whether a file needs transcoding is computed from `media_files.media_info`, its title's `original_language` and the current rules, so the rules read only fields the snapshot keeps (`docs/library/scan.spec.md` `[CT-2]`). A file without a snapshot is undecided.~~                                                                                                                                                                                                                                                                                                                                                                                                               | ~~Autoscan's `transcode_scans` cached a passing verdict to avoid running `ffprobe` again. The library scan already stores the probe snapshot. A computed verdict follows rule and language changes without a scan version.~~                                                                                                           |
| `[KD-21.1]` Transcode state   | `media_files.transcode_pending` holds whether transcoding is pending. Daily discovery decides from the stored probe snapshot, effective original language and current rules (`docs/transcoding.spec.md` `[CT-3.1]`). A file without a snapshot remains ineligible for subtitle work regardless of the flag.                                                                                                                                                                                                                                                                                                                                                                                                               | The missing-subtitle overview can filter in SQL without decoding snapshots or running stream selection. Discovery reevaluates the decision as language rules change.                                                                                                                                                                   |
| `[KD-22]` Subtitle checks     | Provider downloads and explicit Validate run inline. Import checks only shape. `subtitle_files.verdict IS NULL` means trusted without a stored verdict. There is no queue or scheduled recheck (`docs/subtitles/checks.spec.md` `[CT-2]`).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                | A check samples the video's audio. Autoscan's re-check of its whole library, about 1,430 sidecars, took an estimated 1–5 hours of host time. Armadarr imports every new file, so a subtitle already in the library was checked on arrival or predates Armadarr.                                                                        |

## Outcome

- `[SO-1]` The database rejects a row that breaks a declared reference, uniqueness rule, closed
  set, identity or ownership rule. — demonstrated by `[VC-1.1]`
- `[SO-2]` Deleting a series, movie or media file removes the state derived from it. Deleting
  a quality profile in use is refused. Deleting an indexer detaches its release blocklist rows.
  Deleting an indexer or a subtitle provider removes its call records. — demonstrated by
  `[VC-1.1]`, `[VC-2]`

## Contracts

### [CT-1] Conventions

Kind: invariant · Anchor: null

| Concern       | Rule                                                                                                                                                                                                                                                                                                                                               |
| ------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Names         | Plural snake_case tables. `<entity>_id` for references. `_at` for `timestamptz`, `_on` for `date`, `_bytes` for sizes.                                                                                                                                                                                                                             |
| Row ids       | `id integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY`, `integer` references, and 0 never names a row.                                                                                                                                                                                                                                              |
| Time          | `timestamptz` only.                                                                                                                                                                                                                                                                                                                                |
| Text          | `NOT NULL` with `''` for "none" on descriptive text. `NULL` only where absence differs from empty, such as an unknown id.                                                                                                                                                                                                                          |
| Languages     | `language`, the ISO 639-1 codes.                                                                                                                                                                                                                                                                                                                   |
| Media kind    | `media_kind`.                                                                                                                                                                                                                                                                                                                                      |
| Closed sets   | An enum type (`[KD-4]`) named for its concept, such as `series_status`.                                                                                                                                                                                                                                                                            |
| Paths         | Absolute, as Armadarr sees them.                                                                                                                                                                                                                                                                                                                   |
| Ownership XOR | A row owned by a movie or a series has nullable `movie_id` and `series_id` and `CHECK ((movie_id IS NULL) <> (series_id IS NULL))`.                                                                                                                                                                                                                |
| Deletes       | `ON DELETE CASCADE` for owned children, `SET NULL` for optional references, the default `NO ACTION` for required references.                                                                                                                                                                                                                       |
| Indexes       | Every foreign key column is the leading column of an index.                                                                                                                                                                                                                                                                                        |
| Credentials   | A row with credentials keeps them in a nullable `secrets text CHECK (secrets ~ '^v[0-9]+:')` column sealed with aad `<table>.secrets:<key>`. A setting holding credentials seals its whole `value` with aad `settings.value:<key>`, and a `CHECK` on `settings` names its key (`[CT-3]`). Both follow `docs/project_foundation.spec.md` `[CT-11]`. |

The fenced DDL below omits the foreign-key indexes that this rule implies.

The `types` migration creates the enum types that several domains use:

```sql
CREATE TYPE media_kind AS ENUM ('movie', 'series');
CREATE TYPE language   AS ENUM ('aa', 'ab', …, 'zu');  -- every ISO 639-1 code
CREATE TYPE quality    AS ENUM (  -- Radarr's quality names, then Sonarr's remux names
  'Unknown', 'WORKPRINT', 'CAM', 'TELESYNC', 'TELECINE', 'DVDSCR', 'REGIONAL', 'SDTV', 'DVD', 'DVD-R',
  'HDTV-720p', 'HDTV-1080p', 'HDTV-2160p', 'Raw-HD',
  'WEBDL-480p', 'WEBDL-720p', 'WEBDL-1080p', 'WEBDL-2160p',
  'WEBRip-480p', 'WEBRip-720p', 'WEBRip-1080p', 'WEBRip-2160p',
  'Bluray-480p', 'Bluray-576p', 'Bluray-720p', 'Bluray-1080p', 'Bluray-2160p', 'BR-DISK',
  'Remux-1080p', 'Remux-2160p', 'Bluray-1080p Remux', 'Bluray-2160p Remux');
```

A movie's quality is in Radarr's list and a series' in Sonarr's (`docs/release_parsing.spec.md`
`[CT-1]` `Qualities`). Each domain that writes a `quality` keeps it in its title's list.

### [CT-2] Ownership and migration order

Kind: boundary · Anchor: null

| Domain (`app/backend/internal/core/…`) | Migration name                             | Tables                                                                                                                                          | References                                |
| -------------------------------------- | ------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------- |
| —                                      | `types`                                    | none: the shared enum types (`[CT-1]`)                                                                                                          | —                                         |
| `downloadclients`                      | `download_clients`, `download_client_kind` | `download_clients` (`docs/download_clients.spec.md` `[CT-1.2]`)                                                                                 | —                                         |
| `settings`                             | `settings`                                 | `settings`                                                                                                                                      | —                                         |
| `tasks`                                | `tasks`                                    | `task_runs`, `issues`                                                                                                                           | —                                         |
| `downloadclients`                      | `download_client_issues`                   | none: the poller's issue source and reason (`docs/download_clients.spec.md` `[CT-9.2]`)                                                         | tasks                                     |
| `profiles`                             | `profiles`                                 | `quality_definitions`, `quality_profiles`, `custom_formats`, `quality_profile_scores`, `trash_guide_indexes`                                    | types, tasks                              |
| `library`                              | `library`                                  | `root_folders`, `movies`, `movie_alternate_titles`, `series`, `series_alternate_titles`, `seasons`, `media_files`, `episodes`, `subtitle_files` | types, profiles, tasks                    |
| `library`                              | `languages`                                | none: `metadata_language`, the `library.languages` key, and the removal of the unused language profiles (`[CT-3]`, `[CT-5]`)                    | settings, profiles, library               |
| `indexers`                             | `indexers`                                 | `indexers`, `indexer_calls`                                                                                                                     | tasks                                     |
| `rss`                                  | `rss`                                      | none: the `rss.sync` job (`docs/indexers/rss.spec.md` `[CT-3]`)                                                                                 | tasks                                     |
| `activity`                             | `activity`                                 | `history`, `release_blocklist`                                                                                                                  | types, library, indexers                  |
| `subtitles`                            | `subtitles`                                | `subtitle_providers`, `subtitle_provider_calls`, `subtitle_blocklist`, sidecar identity, provider and verdict columns, `subtitles.translation`  | types, library, tasks, settings, activity |
| `subtitles`                            | `translation_providers`                    | `translation_provider_calls` and the `subtitles.translation` issue source (`docs/subtitles/translation.spec.md` `[CT-3.2]`)                     | subtitles, tasks                          |
| `users`                                | `users`                                    | `users`                                                                                                                                         | —                                         |
| `requests`                             | `requests`                                 | `media_requests`, `media_request_seasons`, the `requests.defaults` key                                                                          | types, users, settings                    |
| `plex`                                 | `plex`                                     | `plex_items`, `plex_parts`, the `plex.link` key (`[CT-15.1]`)                                                                                   | types, library, tasks, settings           |
| `notifications`                        | `notifications`                            | none: `history.notified_at` and the `notifications.telegram` issue source (`docs/notifications.spec.md` `[CT-3]`)                               | tasks, activity                           |

`download_client_kind` converts the shipped `download_clients.kind` to an enum (`[KD-4]`).
`missing_subtitle_issues` migrates existing subtitle issues without changing the table
(`docs/subtitles/subtitles.spec.md` `[CT-4.3]`).

```mermaid
erDiagram
  quality_profiles ||--o{ movies : ""
  quality_profiles ||--o{ series : ""
  series ||--|{ seasons : ""
  seasons ||--o{ episodes : ""
  movies ||--o| media_files : owns
  series ||--o{ media_files : owns
  media_files |o--o| episodes : serves
  media_files ||--o{ subtitle_files : ""
  movies ||--o{ history : ""
  series ||--o{ history : ""
  movies ||--o{ release_blocklist : ""
  series ||--o{ release_blocklist : ""
  indexers |o--o{ release_blocklist : ""
  movies ||--o{ subtitle_blocklist : ""
  series ||--o{ subtitle_blocklist : ""
  users ||--o{ media_requests : ""
```

### [CT-3] Settings

Kind: schema · Anchor: null

```sql
CREATE TYPE setting_key AS ENUM (
  'library.naming', 'library.media_management', 'library.add_defaults', 'profiles.trash_sync',
  'library.languages', 'plex.link', 'requests.defaults', 'subtitles.translation');

CREATE TABLE settings (
  key   setting_key PRIMARY KEY,
  value text        NOT NULL,  -- JSON shaped by the key's owner, sealed for a credential key
  CHECK (key NOT IN ('plex.link', 'subtitles.translation') OR value ~ '^v[0-9]+:')
);
```

| Key                        | Owner     | Holds                                                                                                                                      |
| -------------------------- | --------- | ------------------------------------------------------------------------------------------------------------------------------------------ |
| `library.naming`           | library   | reserved, unused; guide naming selections belong to `profiles.trash_sync`                                                                  |
| `library.media_management` | library   | `import_mode` only: `hardlink` (default) or `copy`                                                                                         |
| `library.add_defaults`     | library   | per media kind: root folder and quality profile defaults for new titles, including those added from an approved request                    |
| `library.languages`        | library   | the native and foreign languages of the title languages rule (`docs/library/catalog.spec.md` `[CT-10]`)                                    |
| `profiles.trash_sync`      | profiles  | per media kind: the TRaSH guide profiles, custom-format groups and quality-definition preset to sync, and the selected `media_naming` keys |
| `plex.link`                | plex      | the Plex account, server and user (`docs/plex.spec.md` `[CT-1]`); Autoscan's single `plex_tokens` row                                      |
| `subtitles.translation`    | subtitles | Sealed translation provider switches, Gemini model and key (`docs/subtitles/translation.spec.md` `[CT-4.1]`)                               |
| `requests.defaults`        | requests  | `{"auto_approve"}` that a new `users` row takes (`docs/requests.spec.md` `[CT-5]`)                                                         |

The `settings` domain owns the table and gives typed access per key. Only the owner writes a key.
A key added later arrives as a `setting_key` value in its owner's migration.
Seal `plex.link` and `subtitles.translation` with aad `settings.value:<key>`. The other values are plain.
A credential key added later joins the `CHECK` in its owner's migration.
An id inside a value is not a foreign key: the owner treats a missing referent as unset.

### [CT-4] Profiles

Kind: schema · Anchor: null

```sql
CREATE TABLE quality_definitions (
  media_kind     media_kind       NOT NULL,
  quality        quality          NOT NULL,
  min_size       double precision NOT NULL,  -- MiB per minute of runtime
  preferred_size double precision,           -- NULL: no preference
  max_size       double precision,           -- NULL: unlimited
  PRIMARY KEY (media_kind, quality)
);

CREATE TABLE quality_profiles (
  id                       integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  media_kind               media_kind NOT NULL,
  name                     text    NOT NULL,
  upgrade_allowed          boolean NOT NULL,
  items                    text    NOT NULL,  -- JSON: ordered qualities and quality groups, each allowed or not
  cutoff                   text    NOT NULL,  -- name of a quality or group in items
  min_format_score         integer NOT NULL,
  cutoff_format_score      integer NOT NULL,
  min_upgrade_format_score integer NOT NULL,
  trash_id                 text,
  UNIQUE (media_kind, name),
  UNIQUE (media_kind, trash_id)
);

CREATE TABLE custom_formats (
  id                integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  media_kind        media_kind NOT NULL,
  name              text    NOT NULL,
  include_in_rename boolean NOT NULL,
  specifications    text    NOT NULL,  -- JSON: conditions on release title, source, resolution, language, …
  trash_id          text,
  UNIQUE (media_kind, name),
  UNIQUE (media_kind, trash_id)
);

CREATE TABLE quality_profile_scores (
  quality_profile_id integer NOT NULL REFERENCES quality_profiles ON DELETE CASCADE,
  custom_format_id   integer NOT NULL REFERENCES custom_formats ON DELETE CASCADE,
  score              integer NOT NULL,
  PRIMARY KEY (quality_profile_id, custom_format_id)
);

CREATE TABLE trash_guide_indexes (
  media_kind    media_kind  PRIMARY KEY,
  guide_commit  text        NOT NULL,
  format        integer     NOT NULL,  -- version of the JSON shape; another version reads as no index
  entries       text        NOT NULL,  -- JSON: the guide index (docs/profiles.spec.md [KD-10])
  downloaded_at timestamptz NOT NULL
);
```

The profiles domain keeps a profile and the custom formats it scores in the same `media_kind`.

### [CT-5] Library

Kind: schema · Anchor: null

```sql
CREATE TYPE minimum_availability AS ENUM ('announced', 'in_cinemas', 'released');
CREATE TYPE series_status        AS ENUM ('upcoming', 'continuing', 'ended');
CREATE TYPE series_type          AS ENUM ('standard', 'daily', 'anime');

CREATE TABLE root_folders (
  id         integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  media_kind media_kind NOT NULL,
  path       text       NOT NULL UNIQUE
);

CREATE TABLE movies (
  id                   integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  tmdb_id              integer     NOT NULL UNIQUE,
  imdb_id              text        UNIQUE,
  title                text        NOT NULL,
  clean_title          text        NOT NULL,  -- normalized for release-name matching
  year                 integer,
  overview             text        NOT NULL,
  poster_path          text,                  -- TMDB image path
  runtime_minutes      integer,
  tmdb_rating          real,                  -- TMDB vote average out of 10; NULL without votes
  tmdb_votes           integer,
  original_language    language    NOT NULL,  -- TMDB's
  original_language_override language,       -- the operator's; wins when set
  metadata_language    language    NOT NULL,  -- language of the stored title and overview
  in_cinemas_on        date,
  digital_release_on   date,
  physical_release_on  date,
  path                 text        NOT NULL UNIQUE,
  minimum_availability minimum_availability NOT NULL,
  quality_profile_id   integer     NOT NULL REFERENCES quality_profiles,
  added_at             timestamptz NOT NULL,
  refreshed_at         timestamptz           -- last metadata refresh
);
CREATE INDEX ON movies (clean_title);

CREATE TABLE movie_alternate_titles (
  movie_id    integer NOT NULL REFERENCES movies ON DELETE CASCADE,
  clean_title text NOT NULL,
  title       text NOT NULL,
  PRIMARY KEY (movie_id, clean_title)
);
CREATE INDEX ON movie_alternate_titles (clean_title);

CREATE TABLE series (
  id                  integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  tmdb_id             integer     NOT NULL UNIQUE,
  tvdb_id             integer     NOT NULL UNIQUE,
  imdb_id             text        UNIQUE,
  title               text        NOT NULL,
  clean_title         text        NOT NULL,
  year                integer,
  overview            text        NOT NULL,
  poster_path         text,
  runtime_minutes     integer,
  tmdb_rating         real,
  tmdb_votes          integer,
  original_language   language    NOT NULL,
  original_language_override language,
  metadata_language   language    NOT NULL,  -- also the language of its episodes' names
  status              series_status NOT NULL,
  series_type         series_type NOT NULL,
  path                text        NOT NULL UNIQUE,
  season_folder       boolean     NOT NULL,
  quality_profile_id  integer     NOT NULL REFERENCES quality_profiles,
  added_at            timestamptz NOT NULL,
  refreshed_at        timestamptz
);
CREATE INDEX ON series (clean_title);

CREATE TABLE series_alternate_titles (
  series_id     integer NOT NULL REFERENCES series ON DELETE CASCADE,
  clean_title   text    NOT NULL,
  title         text    NOT NULL,
  season_number integer,  -- set when the title names only this season
  PRIMARY KEY (series_id, clean_title)
);
CREATE INDEX ON series_alternate_titles (clean_title);

-- One overview per interface locale (docs/localization.spec.md [CT-3]); '' when TMDB has none.
CREATE TABLE movie_overviews (
  movie_id integer          NOT NULL REFERENCES movies ON DELETE CASCADE,
  locale   interface_locale NOT NULL,
  overview text             NOT NULL,
  PRIMARY KEY (movie_id, locale)
);

CREATE TABLE series_overviews (
  series_id integer          NOT NULL REFERENCES series ON DELETE CASCADE,
  locale    interface_locale NOT NULL,
  overview  text             NOT NULL,
  PRIMARY KEY (series_id, locale)
);

CREATE TABLE seasons (
  series_id     integer NOT NULL REFERENCES series ON DELETE CASCADE,
  season_number integer NOT NULL CHECK (season_number >= 0),  -- 0 holds specials
  selected      boolean NOT NULL,
  PRIMARY KEY (series_id, season_number)
);

CREATE TABLE media_files (
  id               integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  movie_id         integer     UNIQUE REFERENCES movies ON DELETE CASCADE,
  series_id        integer     REFERENCES series ON DELETE CASCADE,
  path             text        NOT NULL UNIQUE,
  size_bytes       bigint      NOT NULL,
  modified_at      timestamptz NOT NULL,
  quality          quality     NOT NULL,
  quality_revision integer     NOT NULL CHECK (quality_revision >= 1),  -- 2 and above: proper or repack
  release_group    text,
  edition          text,
  scene_name       text,       -- release name the file was imported from
  media_info       text,       -- normalized probe snapshot; NULL when unavailable
  added_at         timestamptz NOT NULL,
  transcode_pending boolean     NOT NULL DEFAULT true,
  CHECK ((movie_id IS NULL) <> (series_id IS NULL))
);

CREATE TABLE episodes (
  id                    integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  series_id             integer     NOT NULL,
  season_number         integer     NOT NULL,
  episode_number        integer     NOT NULL,
  absolute_number       integer,
  scene_season_number   integer,
  scene_episode_number  integer,
  scene_absolute_number integer,
  tvdb_id               integer     NOT NULL UNIQUE,
  title                 text        NOT NULL,
  overview              text        NOT NULL,
  aired_at              timestamptz,
  runtime_minutes       integer,
  media_file_id         integer     REFERENCES media_files ON DELETE SET NULL,
  FOREIGN KEY (series_id, season_number) REFERENCES seasons ON DELETE CASCADE,
  UNIQUE (series_id, season_number, episode_number)
);
CREATE INDEX ON episodes (series_id, scene_season_number, scene_episode_number);

CREATE TYPE subtitle_origin AS ENUM ('provider', 'translated', 'extracted', 'external');

CREATE TABLE subtitle_files (
  id                   integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  media_file_id        integer     NOT NULL REFERENCES media_files ON DELETE CASCADE,
  path                 text        NOT NULL UNIQUE,
  language             language    NOT NULL,
  forced               boolean     NOT NULL,
  hearing_impaired     boolean     NOT NULL,
  origin               subtitle_origin NOT NULL,
  size_bytes           bigint      NOT NULL,  -- stat at the last library scan
  modified_at          timestamptz NOT NULL,
  added_at             timestamptz NOT NULL
);
```

- A movie has at most one file. Importing an upgrade deletes the old `media_files` row and
  inserts the new one in one transaction, in that order.
- Transcoding rewrites its file's row in place: the release is the same, so its subtitles
  survive. It replaces or clears the probe snapshot with the file stat update
  (`docs/library/scan.spec.md` `[CT-2]`).
- The library domain keeps an episode's file in the episode's series, and a title's profiles in
  its `media_kind`. The one-episode rule in `[KD-6]` is a writer invariant. The existing foreign
  key alone does not prevent shared rows from older scans.
- The library scan writes `subtitle_files` rows of origin `external` and keeps the stat of every
  row current (`docs/library/scan.spec.md` `[CT-3]`). The subtitles and transcoding features write
  the other origins.

#### [CT-5.1] Transcode pending

Kind: schema · Anchor: `app/backend/internal/database/migrations/00028_transcode_pending.sql`

`00028_transcode_pending.sql` adds `media_files.transcode_pending`. Existing rows and scan
inserts start pending; `InsertImportedFile` inserts `false` after preparation. The down
migration drops the column. Transcoding owns subsequent changes (`docs/transcoding.spec.md`
`[CT-3.1]`).

### [CT-7] Indexers

Kind: schema · Anchor: null

```sql
CREATE TYPE indexer_kind AS ENUM ('eztv', 'knaben', 'limetorrents', 'nyaa', 'yggreborn', 'torznab');
CREATE TYPE indexer_call_kind AS ENUM ('automatic_search', 'interactive_search', 'rss', 'grab', 'auth', 'test');
CREATE TYPE indexer_call_failure AS ENUM ('unreachable', 'unauthorized', 'rate_limited', 'blocked', 'invalid_response');

CREATE TABLE indexers (
  id          integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  kind        indexer_kind NOT NULL,
  name        text NOT NULL UNIQUE,
  enabled     boolean NOT NULL DEFAULT false,
  last_resort boolean NOT NULL DEFAULT false,
  rss         boolean NOT NULL DEFAULT true,
  settings    text NOT NULL DEFAULT '{}',  -- driver settings JSON
  secrets     text CHECK (secrets ~ '^v[0-9]+:'),  -- sealed API key or passkey
  CHECK (kind IN ('torznab', 'yggreborn') OR secrets IS NULL),
  CHECK (kind <> 'yggreborn' OR NOT enabled OR secrets IS NOT NULL),
  CHECK (NOT (last_resort AND rss))
);

CREATE UNIQUE INDEX indexers_builtin_kind ON indexers (kind) WHERE kind <> 'torznab';

INSERT INTO indexers (kind, name, last_resort, rss) VALUES
  ('knaben', 'Knaben', false, true),
  ('eztv', 'EZTV', false, true),
  ('nyaa', 'Nyaa.si', false, true),
  ('limetorrents', 'LimeTorrents', false, true),
  ('yggreborn', 'YggReborn', true, false);

CREATE TABLE indexer_calls (
  id           integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  indexer_id   integer     NOT NULL REFERENCES indexers ON DELETE CASCADE,
  occurred_at  timestamptz NOT NULL,
  kind         indexer_call_kind NOT NULL,
  query        text        NOT NULL,  -- search terms, '' when the call carries none
  failure      indexer_call_failure,  -- NULL: succeeded
  elapsed_ms   integer     CHECK (elapsed_ms >= 0),
  result_count integer     CHECK (result_count >= 0),  -- releases returned by a search or RSS call
  CHECK (elapsed_ms IS NOT NULL OR kind = 'grab')
);
CREATE INDEX ON indexer_calls (indexer_id, occurred_at);
CREATE INDEX ON indexer_calls (occurred_at);
```

- A `grab` row is written for every release grabbed from the indexer. Its `elapsed_ms` is the
  torrent-file fetch, and is `NULL` for a magnet link, which sends no request.
- Prowlarr's per-indexer figures map to: queries are `automatic_search` and `interactive_search`
  rows, RSS queries are `rss` rows, grabs are `grab` rows, failures are rows with a `failure`, and
  the average response time is the mean `elapsed_ms` of rows without one.

### [CT-8] Activity

Kind: schema · Anchor: `app/backend/internal/database/migrations/00012_activity.sql`

```sql
CREATE TYPE history_event AS ENUM (
  'grabbed', 'imported', 'download_failed', 'import_failed', 'file_deleted', 'file_renamed',
  'subtitle_downloaded', 'subtitle_upgraded', 'subtitle_translated', 'subtitle_repaired',
  'subtitle_deleted', 'subtitle_blocklisted');

CREATE TABLE history (
  id           integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  occurred_at  timestamptz NOT NULL,
  event        history_event NOT NULL,
  movie_id     integer     REFERENCES movies ON DELETE CASCADE,
  series_id    integer     REFERENCES series ON DELETE CASCADE,
  episode_id   integer     REFERENCES episodes ON DELETE CASCADE,
  source_title text        NOT NULL,  -- release name or subtitle file name
  download_id  text,                  -- download client item id, the info-hash for qBittorrent
  data         text        NOT NULL,  -- JSON, shaped by event
  notified_at  timestamptz,           -- grabbed and imported rows sent by the notifier
  CHECK ((movie_id IS NULL) <> (series_id IS NULL)),
  CHECK (episode_id IS NULL OR series_id IS NOT NULL)
);
CREATE INDEX ON history (movie_id, occurred_at);
CREATE INDEX ON history (series_id, occurred_at);
CREATE INDEX ON history (download_id) WHERE download_id IS NOT NULL;
CREATE INDEX ON history (occurred_at);
CREATE INDEX ON history (id) WHERE notified_at IS NULL AND event IN ('grabbed', 'imported');

CREATE TABLE release_blocklist (
  id           integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  movie_id     integer     REFERENCES movies ON DELETE CASCADE,
  series_id    integer     REFERENCES series ON DELETE CASCADE,
  source_title text        NOT NULL,
  info_hash    text,
  indexer_id   integer     REFERENCES indexers ON DELETE SET NULL,
  quality      quality     NOT NULL,
  message      text        NOT NULL,
  blocked_at   timestamptz NOT NULL,
  alternate_hash text,
  title_fingerprint text, -- SHA-256 of listing title, which may be redacted for display
  CHECK ((movie_id IS NULL) <> (series_id IS NULL))
);
CREATE INDEX ON release_blocklist (info_hash) WHERE info_hash IS NOT NULL;
```

A grab of several episodes writes one `grabbed` row per episode with the same `download_id`.
Indexer and download-client names go in `data`, so history outlives them. `activity_links`
retains the listing fingerprint for a grab and copies it to `release_blocklist` on blocklisting.
`awaiting_observation` identifies acknowledged grabs not yet observed by a poll; `linked_at`
is the start of that grace period (`docs/grabbing.spec.md` `[CT-5]`).

### [CT-9] Subtitles

Kind: schema · Anchor: null

```sql
CREATE TYPE subtitle_provider_kind AS ENUM ('opensubtitlescom', 'gestdown');  -- `[KD-18]`
CREATE TYPE subtitle_provider_call_kind AS ENUM ('automatic_search', 'interactive_search', 'download', 'auth', 'test');
CREATE TYPE subtitle_provider_call_failure AS ENUM ('unreachable', 'unauthorized', 'rate_limited', 'quota_exceeded', 'blocked', 'invalid_response');
CREATE TYPE subtitle_verdict AS ENUM ('passed', 'invalid', 'inconclusive');

CREATE TABLE subtitle_providers (
  id       integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name     text    NOT NULL UNIQUE,
  kind     subtitle_provider_kind NOT NULL UNIQUE,  -- one seeded row per driver
  enabled  boolean NOT NULL,
  settings text    NOT NULL,  -- JSON
  secrets  text    CHECK (secrets ~ '^v[0-9]+:'),  -- sealed JSON: API key and account login
  CHECK (kind = 'opensubtitlescom' OR secrets IS NULL),
  CHECK (kind <> 'opensubtitlescom' OR NOT enabled OR secrets IS NOT NULL)
);

CREATE TABLE subtitle_provider_calls (
  id                   integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  subtitle_provider_id integer     NOT NULL REFERENCES subtitle_providers ON DELETE CASCADE,
  occurred_at          timestamptz NOT NULL,
  kind                 subtitle_provider_call_kind NOT NULL,
  query                text        NOT NULL,  -- title and language searched, '' when the call carries none
  failure              subtitle_provider_call_failure,  -- NULL: succeeded
  elapsed_ms           integer     NOT NULL CHECK (elapsed_ms >= 0),
  result_count         integer     CHECK (result_count >= 0)  -- subtitles returned by a search
);
CREATE INDEX ON subtitle_provider_calls (subtitle_provider_id, occurred_at);
CREATE INDEX ON subtitle_provider_calls (occurred_at);

-- Added by `translation_providers`. The configuration is the `subtitles.translation` setting.
CREATE TYPE translation_provider_kind AS ENUM ('gemini', 'google_translate');
CREATE TYPE translation_provider_call_kind AS ENUM ('translation', 'test');

CREATE TABLE translation_provider_calls (
  id          integer     GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  provider    translation_provider_kind NOT NULL,
  occurred_at timestamptz NOT NULL,
  kind        translation_provider_call_kind NOT NULL,
  failure     subtitle_provider_call_failure,  -- NULL: succeeded
  elapsed_ms  integer     NOT NULL CHECK (elapsed_ms >= 0)
);
CREATE INDEX ON translation_provider_calls (occurred_at);

-- subtitle_files lands with the library (`[CT-5]`).
ALTER TABLE subtitle_files
  ADD COLUMN provider             subtitle_provider_kind,
  ADD COLUMN provider_subtitle_id text,
  ADD COLUMN verdict              subtitle_verdict,  -- NULL: trusted without a verdict
  ADD COLUMN device               bigint,
  ADD COLUMN inode                bigint,
  ADD CHECK ((device IS NULL) = (inode IS NULL)),
  ADD CHECK ((origin = 'provider') = (provider IS NOT NULL)),
  ADD CHECK ((provider IS NULL) = (provider_subtitle_id IS NULL));

CREATE TABLE subtitle_blocklist (
  provider             subtitle_provider_kind NOT NULL,
  provider_subtitle_id text        NOT NULL,
  movie_id             integer     REFERENCES movies ON DELETE CASCADE,
  series_id            integer     REFERENCES series ON DELETE CASCADE,
  language             language    NOT NULL,
  title                text        NOT NULL,  -- subtitle release name
  blocked_at           timestamptz NOT NULL,
  PRIMARY KEY (provider, provider_subtitle_id),
  CHECK ((movie_id IS NULL) <> (series_id IS NULL))
);
```

- `origin`: `provider` was downloaded by Armadarr, `translated` was produced from another
  subtitle, `extracted` came out of the container during transcoding, and `external` was found on
  disk.
- Scan backfills missing identities and clears stale verdicts and provider attribution on file
  changes (`docs/subtitles/subtitles.spec.md` `[CT-1]`, `[C-5]`).
- Compute wants from the title's effective original language (including any override),
  `library.languages` and `media_files.added_at`. For a subtitle-ready video, compare them only
  with sidecars under `docs/subtitles/subtitles.spec.md` `[CT-2.2]`.
- A search drops every candidate whose `(provider, provider_subtitle_id)` is in
  `subtitle_blocklist`, so a blocklisted subtitle is never downloaded again.

### [CT-10] Users

Kind: schema · Anchor: null

```sql
CREATE TYPE interface_locale AS ENUM ('en', 'fr');  -- created by the localization migration (docs/localization.spec.md [KD-1])

CREATE TABLE users (
  id           integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  email        text        NOT NULL UNIQUE CHECK (email = lower(email)),  -- the Cloudflare Access identity
  username     text        NOT NULL,
  auto_approve boolean     NOT NULL,
  locale       interface_locale,           -- NULL follows the browser (docs/localization.spec.md [CT-1])
  created_at   timestamptz NOT NULL
);
```

A row is a person who signs in to the public surface (`docs/authentication.spec.md` `[KD-3]`). A
row takes `auto_approve` from the `requests.defaults` setting, false when unset.
An admin is a Tailscale login. An admin whose login is an email shares the row of that email
(`docs/requests.spec.md` `[KD-6]`). The row grants no admin rights. Cloudflare Access replaces Plex sign-in and issues the
session, which removes `plex_account_id`, `avatar_url`, `is_admin` and the `user_sessions` table.

### [CT-11] Requests

Kind: schema · Anchor: null

```sql
CREATE TYPE request_status AS ENUM ('pending', 'approved', 'declined');

CREATE TABLE media_requests (
  id           integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  user_id      integer     REFERENCES users ON DELETE CASCADE,  -- NULL when requested_by is set
  requested_by text,                  -- admin's Tailscale login when it is not an email
  media_kind   media_kind  NOT NULL,
  tmdb_id      integer     NOT NULL,
  status       request_status NOT NULL,
  requested_at timestamptz NOT NULL,
  decided_at   timestamptz,
  decided_by   text,                  -- Tailscale login of the admin; NULL for an auto-approval
  CHECK ((status = 'pending') = (decided_at IS NULL)),
  CHECK ((user_id IS NULL) <> (requested_by IS NULL))
);
CREATE INDEX ON media_requests (media_kind, tmdb_id);
CREATE INDEX ON media_requests (user_id);

CREATE TABLE media_request_seasons (
  media_request_id integer NOT NULL REFERENCES media_requests ON DELETE CASCADE,
  season_number    integer NOT NULL,
  PRIMARY KEY (media_request_id, season_number)
);
```

A movie request has no season rows. Every add is a request, the admin's included
(`docs/requests.spec.md` `[KD-1]`).

~~`[CT-12]` typed `issues.source` as `task_name`.~~

### [CT-12.1] Issues

Kind: schema · Anchor: null

```sql
CREATE TYPE issue_source AS ENUM ();
CREATE TYPE issue_reason AS ENUM ('unexpected_error');

CREATE TABLE issues (
  id            integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  source        issue_source NOT NULL,
  scope         text         NOT NULL,
  subject       text         NOT NULL,
  reason        issue_reason NOT NULL,
  params        jsonb        NOT NULL DEFAULT '{}',   -- string values the client words the issue with
  first_seen_at timestamptz  NOT NULL,
  dismissed_at  timestamptz,
  notified_at   timestamptz,
  UNIQUE (source, scope, subject)
);
CREATE INDEX ON issues (first_seen_at);
```

A subject is text, not a foreign key, so a source can report a folder that is in no table. Each
owner's migration adds its sources and reasons. The database checks both enums but not which
reasons belong to a source. The manager writes `unexpected_error` (`docs/tasks.spec.md` `[KD-5]`).

### [CT-13] Coverage of the replaced apps

Kind: boundary · Anchor: null

| App         | Tables                                                                                                                                                                                                                                 |
| ----------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Sonarr      | `series`, `series_alternate_titles`, `seasons`, `episodes`, `media_files`, `root_folders`, `quality_definitions`, `quality_profiles`, `custom_formats`, `quality_profile_scores`, `history`, `release_blocklist`, `library.*` settings |
| Radarr      | `movies`, `movie_alternate_titles`, `media_files`, and the same profile, activity and settings tables                                                                                                                                  |
| Prowlarr    | `indexers`, `indexer_calls`                                                                                                                                                                                                            |
| Bazarr      | `subtitle_providers`, `subtitle_files`, `subtitle_blocklist`, the `subtitle_*` history events. Language profiles become the `library.languages` rule (`[KD-17.1]`)                                                                     |
| Recyclarr   | `trash_id` on quality profiles and custom formats, `quality_definitions`, `profiles.trash_sync`                                                                                                                                        |
| Seerr       | `users`, `media_requests`, `media_request_seasons`                                                                                                                                                                                     |
| qBittorrent | `download_clients`                                                                                                                                                                                                                     |

| Autoscan table or state                       | Armadarr                                                                                                   |
| --------------------------------------------- | ---------------------------------------------------------------------------------------------------------- |
| `media` (`tmdb_id`, `type`, languages, title) | `movies` and `series`, with `original_language` (`[KD-7]`)                                                 |
| `plex_tokens`                                 | `plex.link` setting, sealed                                                                                |
| `transcode_scans` keyed by `file_path`        | `media_files.transcode_pending`, reevaluated from the stored snapshot (`[KD-21.1]`)                        |
| `subtitle_scans` keyed by `file_path`         | `subtitle_files.verdict`, without `sync_requested`, evidence or scan version (`[KD-22]`)                   |
| `missing_subtitles` keyed by Bazarr item      | computed missing wants for subtitle-ready files; `issues` only for actionable wants (`[KD-17.1]`)          |
| `french_profiles` keyed by Bazarr item        | derived from `original_language`, the `library.languages` setting and `media_files.added_at` (`[KD-17.1]`) |
| Queue-cleanup strikes, in memory              | in memory (`[KD-12]`)                                                                                      |

### [CT-14] Task runs

Kind: schema · Anchor: null

```sql
CREATE TYPE task_name AS ENUM ();  -- each job's owner migration adds its name

CREATE TABLE task_runs (
  name        task_name   PRIMARY KEY,
  started_at  timestamptz NOT NULL,
  finished_at timestamptz NOT NULL,
  failures    integer     NOT NULL CHECK (failures >= 0)  -- consecutive failed runs
);
```

A job's owner migration adds the same name to `task_name` and `issue_source`. The `tasks`
migration creates both enums and `issue_reason` with `issues` and `task_runs`
(`docs/tasks.spec.md` `[CT-2]`). Only the task manager writes a `task_runs` row. A job's owner
reads its status through the manager.

~~`[CT-15]` kept one `plex_items` row per title with its applied `metadata_language`.~~

### [CT-15.1] Plex

Kind: schema · Anchor: null

```sql
CREATE TABLE plex_items (
  movie_id          integer     UNIQUE REFERENCES movies ON DELETE CASCADE,
  series_id         integer     UNIQUE REFERENCES series ON DELETE CASCADE,
  path              text        NOT NULL,  -- title folder at the last scan
  scanned_at        timestamptz NOT NULL,  -- last scan requested, or found without a covering section
  checked_at        timestamptz,           -- last lookup; NULL: none since the scan or plex.verify
  rating_key        text,                  -- NULL: no covering section or Plex item at checked_at
  language_override language,              -- applied override; NULL: the section default
  refresh_pending   boolean     NOT NULL DEFAULT false, -- override written, refresh not yet done
  CHECK ((movie_id IS NULL) <> (series_id IS NULL)),
  CHECK (language_override IS NULL OR rating_key IS NOT NULL),
  CHECK (NOT refresh_pending OR rating_key IS NOT NULL)
);

CREATE TABLE plex_parts (
  media_file_id   integer     PRIMARY KEY REFERENCES media_files ON DELETE CASCADE,
  path            text        NOT NULL,    -- the file as synced
  size_bytes      bigint      NOT NULL,
  modified_at     timestamptz NOT NULL,
  part_id         text,                    -- NULL: no Plex part had the file's path at checked_at
  audio_language  language,                -- applied audio language
  native_language language,                -- native language of the applied subtitle rule; NULL: foreign title
  checked_at      timestamptz NOT NULL,
  CHECK (part_id IS NOT NULL OR (audio_language IS NULL AND native_language IS NULL))
);
```

The rows record what the Plex sync last applied to a title's item and a file's part
(`docs/plex.spec.md` `[KD-6]`).

## Acceptance

- `[VC-1.1]` A schema test in `app/backend/internal/database` runs one case per kind of rule on a
  migrated test database. Each statement fails with the listed SQLSTATE, and the same statement
  with the offending value corrected succeeds. — demonstrates `[SO-1]`, `[SO-2]`

  | Rule                | Statement                                                                                                | SQLSTATE |
  | ------------------- | -------------------------------------------------------------------------------------------------------- | -------- |
  | Row id              | insert a `download_clients` row with explicit `id` 1; without `id`, the first two inserts return 1 and 2 | `428C9`  |
  | Ownership XOR       | insert a `history` row with both `movie_id` and `series_id`                                              | `23514`  |
  | Credentials         | update the seeded YggReborn row with `secrets` `hunter2`                                                 | `23514`  |
  | Closed set          | insert a `movies` row with `original_language` `eng`                                                     | `22P02`  |
  | Composite reference | insert an `episodes` row whose `(series_id, season_number)` has no `seasons` row                         | `23503`  |
  | Uniqueness          | insert an `episodes` row repeating `(series_id, season_number, episode_number)`                          | `23505`  |
  | Required reference  | delete a `quality_profiles` row that a movie uses                                                        | `23503`  |

- `[VC-2]` Given a series with season 1 and episode E1 on media file F, and F with subtitle file S:
  deleting F leaves E1 with no media file and removes S. Deleting the series then removes its
  season and E1. — demonstrates `[SO-2]`

## Caveats

- `[C-1]` Scene numbering differs from TVDB numbering for anime and some long-running series.
  The `scene_*` columns need a mapping source, such as XEM, which the grabbing spec chooses. Until
  they are filled, releases are matched against TVDB numbering.
- `[C-2]` Grabbing needs a per-media-kind category on each download client. That is a change to
  `docs/download_clients.spec.md` `[CT-1.2]` settings, which
  are JSON, so it needs no migration.
- `[C-3]` The 72-hour fallback gate and a native title's forced window both use the file's
  `added_at`. Deleting a subtitle or its issue does not reset the file's age or the translation
  allowance. Translation success is keyed by video ID and target language in
  `subtitle_translated` history (`docs/subtitles/translation.spec.md` `[KD-3]`, `[CT-2.2]`).
- `[C-4]` `language` holds ISO 639-1 codes, so regional variants such as pt-BR cannot be
  stored. Allowing one adds a value to `language`.
- `[C-5]` The request surface is exposed outside Tailscale behind Cloudflare Access, and the
  admin surface stays on the tailnet (`docs/authentication.spec.md`).
