---
title: Library Catalog
kind: umbrella
status: amended
author: Antoine Bouteiller
date: 2026-12-02
module: null
related:
  - docs/database_schema.spec.md
  - docs/project_foundation.spec.md
  - docs/authentication.spec.md
  - docs/download_clients.spec.md
  - docs/tasks.spec.md
  - docs/profiles.spec.md
  - docs/release_parsing.spec.md
  - docs/grabbing.spec.md
  - docs/requests.spec.md
---

## Why

Every feature that replaces Radarr, Sonarr, Bazarr and Autoscan reads the same catalog: which
movies and series exist, which files belong to them, and each title's TMDB metadata and languages.
Grabbing, importing, transcoding, language sync and subtitles all start from it, so it lands
first. The existing library names every title folder with an id token, as in
`/mnt/media/library/movies/Life of Pi (2012) {tmdb-87827}`. Scanning the root folders therefore
rebuilds the catalog from disk, which also migrates the Radarr and Sonarr libraries. A folder
without a resolvable token waits for the operator to match it from Issues. The scan only
reads media folders, so it can run in production next to the current stack before cutover.
Series episodes follow TVDB's aired order rather than TMDB's, because the files Sonarr named and
the release names on indexers use it, and the two databases number some series differently.

- `[G-1]` Build the movie and series catalog by scanning root folders: resolve titles from
  TMDB, TVDB or IMDb IDs, get title metadata from TMDB and series episodes from TVDB, and
  catalog video files. The operator matches unresolved folders from a title search.
- `[G-2]` Keep the catalog in step with the disk and with TMDB and TVDB on a schedule and on demand.
- ~~`[G-3]` Add a title when a request is approved, which creates its folder and selects the
  requested seasons, and remove a title, which deletes its folder.~~
- `[G-3.1]` Provide the add operation for future request approval. It creates the title folder
  and selects the specified seasons. Let the operator remove a title and its folder.
- `[G-4]` Configure root folders and the defaults for new titles from a settings screen.
- ~~`[G-5]` Browse movies and series, request or remove individual seasons of a series, and edit a
  title's quality profile.~~
- `[G-5.1]` Browse movies and series, remove individual seasons of a series, and edit a title's
  quality profile.
- `[G-6]` Inspect the container, embedded tracks and subtitle files of catalogued video files, and
  see files within the scan's depth limit that the catalog does not account for (`docs/library/scan.spec.md` `[CT-1]`).
- `[G-7]` Configure, from a settings screen, the native and foreign languages that decide each
  title's metadata language, wanted subtitles and wanted audio from its original language.
- `[NG-1]` Searching, grabbing and importing releases, renaming files, and the naming settings.
  `docs/grabbing.spec.md` owns searching and grabbing.
- `[NG-2]` Editing quality profiles. The profiles spec owns them.
- `[NG-3]` Parsing file names and mapping them to episodes. `docs/release_parsing.spec.md` owns both.
- ~~`[NG-4]` Language profiles, language sync and Plex. The subtitles and language sync specs own
  them. The subtitles feature reports wanted subtitles that are missing and files
  that fail subtitle validation as distinct issues. A missing subtitle keeps its notification
  delay (`docs/database_schema.spec.md` `[C-3]`).~~
- ~~`[NG-4.1]` A missing full subtitle raised an issue with a notification delay.~~
- `[NG-4.2]` Subtitles, language sync and Plex. The subtitles and language sync specs own them,
  and read the title languages rule from the library (`docs/library/catalog.spec.md` `[CT-10]`).
  Only an actionable missing full subtitle raises an issue (`docs/subtitles/subtitles.spec.md`
  `[KD-5.1]`). An invalid sidecar does not meet a want or raise a separate issue. An inconclusive
  sidecar needs review.
- `[NG-5]` Library events and transcoding. Armadarr's import triggers transcoding. The step that
  fails reports one issue and keeps the source available for retry. A playable file already in
  the library is not Missing because its transcode failed. Transcoding also removes unwanted
  tracks, such as commentary, so the probe snapshot (`docs/library/scan.spec.md` `[CT-2]`) does not flag them.
- `[NG-6]` Filesystem watching. Scans run on a schedule and on demand.
- `[NG-7]` History rows for scans, additions and removals.
- `[NG-8]` Scene and XEM episode numbering (`docs/database_schema.spec.md` `[C-1]`).
- `[NG-9]` Reminders for movies or episodes that remain Missing. The library owns how long each
  item has been continuously Missing, when reminders are due, and when they stop. The notification
  service only delivers and retries the messages the library submits. Missing reminders do not
  create issues.
- `[NG-10]` TVDB's other episode orders, such as DVD, absolute or alternate. Every series follows
  the aired order (`docs/library/metadata.spec.md` `[KD-4]`).
- `[NG-11]` Discover and requests. `docs/requests.spec.md` owns the only add flow: every add,
  the admin's included, is a request, and approval calls `Add` (`docs/library/catalog.spec.md` `[CT-3]`).
- `[NG-12]` Importing media from outside a registered library root. A separate import spec owns
  that flow.

## Design

- `[PI-1]` The disk is the truth for which media is present. A title whose folder is gone stays in
  the catalog so it stays wanted.
- `[PI-2]` Failing safe over failing clean: when the disk looks wrong, such as an unreadable root
  folder, the scan changes nothing rather than dropping state.
- `[PI-3]` TMDB anchors every title and its metadata. TVDB supplies only a series' seasons and
  episodes (`docs/database_schema.spec.md` `[KD-2]`).

| Leaf                            | Owns                                                                                                                                 |
| ------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| `docs/library/catalog.spec.md`  | Catalog schema and serialization, administrative API and screens, root settings, title and season lifecycle, deployment integration. |
| `docs/library/scan.spec.md`     | Disk inventory and reconciliation, existing folder ID tokens and matching, file identity, probes, and sidecars.                      |
| `docs/library/metadata.spec.md` | TMDB and TVDB clients, title ID resolution, metadata mapping, and scheduled and on-demand refresh.                                   |

The umbrella owns no code. The catalog owns the shared migration, RPC surface and lock. The
scan and metadata refresh follow the catalog's lock contract (`docs/library/catalog.spec.md`
`[KD-2]`).

### Backend files

Paths are new unless marked `edit` or `generated`.

```text
app/backend/
├── cmd/armadarr/main.go                     edit: construct the library, register jobs and mount RPCs
└── internal/
    ├── config/config.go                     edit: load provider credentials and endpoints
    ├── core/library/
    │   ├── catalog.go                       Library, shared lock, title reads and updates, root settings
    │   ├── add.go                           approved requests, title folders and requested seasons
    │   ├── remove.go                        title and season deletion, preview and failure reporting
    │   ├── store.go                         PostgreSQL store, domain types and typed defaults
    │   ├── queries.sql                      sqlc queries for all library tables
    │   ├── internal/sqlc/                   generated: Go queries and row types
    │   ├── scan.go                          root inventory, file reconciliation and MatchFolder
    │   ├── metadata.go                      provider interfaces and catalog mapping
    │   └── refresh.go                       scheduled and single-title metadata refresh
    ├── database/migrations/00007_library.sql    catalog tables and task and issue enum values
    ├── integrations/
    │   ├── tmdb/client.go                   TMDB title details, search and ID lookup
    │   ├── tvdb/client.go                   TVDB login, series details and paginated episodes
    │   └── ffprobe/probe.go                 read-only file probe and normalized track snapshot
    ├── services/library/
    │   ├── service.go                       Connect handlers for both library services
    │   └── wire.go                          domain-to-protobuf conversion
    └── gen/armadarr/v1/                     generated: library.pb.go and armadarrv1connect/library.connect.go
proto/armadarr/v1/library.proto              RPC and message definitions
sqlc.yaml                                    edit: library's SQL generation target
flake.nix                                    edit: credential files and ffprobe on PATH
```

## Outcome

- `[SO-1]` Scanning a root folder catalogs titles from supported TMDB, TVDB or IMDb IDs, with
  TMDB metadata, TVDB episode numbering for a series, and its video files within the scan's
  depth limit. From Issues, the operator matches folders the scan could not resolve without
  moving or renaming them. An in-scope folder or file the scan cannot catalog stays an issue
  until a scan no longer reports it. — demonstrated by `[VC-2]`, `[VC-5]`;
  `docs/library/scan.spec.md` `[VC-1]`, `[VC-4.1]`, `[VC-8]`, `[VC-9]`;
  `docs/library/catalog.spec.md` `[VC-3.1]`; and `docs/library/metadata.spec.md` `[VC-2]`, `[VC-4]`
- `[SO-2]` The catalog follows the disk. A changed file gets a new row without derived state, a
  removed file loses its row, and a renamed folder moves its title. A root folder that looks
  unmounted keeps its catalog rows and title issues. A partial read does not drop file state.
  A confirmed missing title folder is an issue. — demonstrated by `[VC-3]` and
  `docs/library/scan.spec.md` `[VC-2]`, `[VC-3]`, `[VC-6]`, `[VC-7]`
- `[SO-3]` The metadata refresh keeps titles, seasons and episodes current. The operator can bypass
  the refresh policy for one title from its page. A conflicting episode number leaves the previous
  mapping intact. — demonstrated by
  `docs/library/metadata.spec.md` `[VC-1]`, `[VC-3]`
- ~~`[SO-4]` An approved request adds a title with its seasons and creates its folder, or selects
  more seasons of a series already in the library. The operator removes a title, which deletes
  its folder and never anything outside its root folder. — demonstrated by
  `docs/library/catalog.spec.md` `[VC-1]`, `[VC-2]`~~
- `[SO-4.1]` `Add` creates the title folder and selects seasons of a new or existing series.
  The operator removes a title, which deletes its folder and never anything outside its root
  folder. — demonstrated by `docs/library/catalog.spec.md` `[VC-1]`, `[VC-2]`
- `[SO-5]` The operator manages root folders and add defaults from the settings screen. Removing a
  root folder unregisters its titles and keeps their files. — demonstrated by `[VC-1]` and
  `docs/library/catalog.spec.md` `[VC-3.1]`
- ~~`[SO-6]` The Movies screen shows which movies are Missing, the Series screen which series are
  Available, Partial or Missing, and both open each title's
  details, including stored track information, subtitle files and current issues. The operator
  requests seasons independently, including unreleased seasons, and removes selected seasons
  after confirming the current file list. Failed deletions raise an issue. New episodes and
  later seasons follow the season selection rules. — demonstrated by `[VC-3]`, `[VC-4]`, `[VC-5]`
  and `docs/library/catalog.spec.md` `[VC-3]`, `[VC-4]`, `[VC-5]`, `[VC-6]`~~
- `[SO-6.1]` The Movies screen shows which movies are Missing. The Series screen shows which
  series are Available, Partial or Missing. Both grids open title details with stored track
  information, subtitle files and current issues. The operator removes selected seasons after
  confirming the current file list. Failed deletions raise an issue. New episodes and later
  seasons follow the season selection rules. — demonstrated by `[VC-3]`, `[VC-4]`, `[VC-5]`
  and `docs/library/catalog.spec.md` `[VC-3.1]`, `[VC-4]`, `[VC-5]`, `[VC-6]`
- `[SO-7]` The server scans a 2,000-title library within its memory budget. — demonstrated by
  `docs/library/scan.spec.md` `[VC-5]`
- `[SO-8]` A title's metadata is in the native language when that is its original language, and
  in the foreign language otherwise, as set on the library settings screen. — demonstrated by
  `docs/library/catalog.spec.md` `[VC-9]` and `docs/library/metadata.spec.md` `[VC-5]`

## Acceptance

Use a successful probe stub unless the criterion exercises a probe failure.

- `[VC-1]` `AddRootFolder` returns `InvalidArgument` for a relative path, a missing directory
  and a subfolder of an existing root. Pause a scan after it lists a root folder with two
  catalogued movies and before it processes those folders. `DeleteRootFolder` removes both
  catalog rows and both issue scopes without changing the disk. Resuming the scan does not
  re-create the rows or issues. — demonstrates `[SO-5]`
- `[VC-2]` `config.Load` without `TMDB_API_TOKEN`, or without `TVDB_API_KEY`, fails with an error
  naming the variable. With `TVDB_API_KEY_FILE` it reads the file without its trailing newline. Startup
  with no `ffprobe` on `PATH` fails with an error naming it. — demonstrates `[SO-1]`
- `[VC-3]` Given an available root with a scanned movie and an eligible movie that has never
  had a video, remove the scanned movie's folder. Both titles are Missing, but only the
  disappeared folder produces `title_folder_missing`. Its title page shows the same issue as
  `/issues`. Restoring the folder without its video and scanning clears the issue, but the movie
  stays Missing. — demonstrates `[SO-2]`, `[SO-6.1]`
- `[VC-4]` The probe stub returns a video codec, audio language and forced subtitle track
  for a newly scanned file. `GetMovie` returns those values and the title page displays them.
  A rescan and a page reload do not call the stub again. Replace the file and make its probe
  fail. The title still has a file, shows no old track data and has a `probe_failed` issue.
  The next successful probe returns the replacement tracks and clears the issue. —
  demonstrates `[SO-6.1]`
- `[VC-5]` Given the movie folder of `docs/library/scan.spec.md` `[CT-3]` with a `.DS_Store`, a
  series folder holding `Season 01/Show - S01E01.mkv`, `Season 01/Show - S01E01.de.srt`,
  `Season 01/Show - S01E02.en.srt` without its video and `Season 01/Disc 1/Show - S01E03.mkv`,
  and `notes.txt` directly in the movie root:
  the scan records `fr` forced and `en` hearing impaired for the movie and `de` for S01E01, all
  `external`. It reports `unexpected_file` for the subtitle without a language, `poster.jpg`,
  the S01E02 subtitle and `notes.txt`. It reports nothing for `.DS_Store` or the video inside
  `Disc 1`. It does not catalog that video. `GetMovie` returns both subtitles. The movie card
  shows French SubRip as forced and external. The expanded episode card shows German SubRip as external.
  Neither displays the sidecar filename. Deleting the `fr` file and rescanning deletes its row.
  — demonstrates `[SO-1]`, `[SO-6.1]`
