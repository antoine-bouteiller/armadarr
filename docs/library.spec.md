---
title: Library Catalog
status: amended
author: Antoine Bouteiller
date: 2026-12-02
module:
  - app/backend/cmd/armadarr
  - app/backend/internal/config
  - app/backend/internal/integrations/tmdb
  - app/backend/internal/integrations/tvdb
  - app/backend/internal/core/library
  - app/backend/internal/services/library
  - app/backend/internal/database/migrations
  - proto/armadarr/v1/library.proto
  - app/frontend/src/features/library
  - app/frontend/src/features/library-settings
  - app/frontend/src/routes/movies
  - app/frontend/src/routes/series
  - app/frontend/src/routes/settings
  - flake.nix
  - docs/mockups/index.html
related:
  - docs/database_schema.spec.md
  - docs/project_foundation.spec.md
  - docs/authentication.spec.md
  - docs/download_clients.spec.md
  - docs/tasks.spec.md
  - docs/profiles.spec.md
  - docs/release_parsing.spec.md
---

## Why

Every feature that replaces Radarr, Sonarr, Bazarr and Autoscan reads the same catalog: which
movies and series exist, which files belong to them, and each title's TMDB metadata and languages.
Grabbing, importing, transcoding, language sync and subtitles all start from it, so it lands
first. The existing library already names every title folder with a `{tmdb-N}` token, as in
`/mnt/media/library/movies/Life of Pi (2012) {tmdb-87827}`. Scanning the root folders therefore
rebuilds the catalog from disk, which also migrates the Radarr and Sonarr libraries. The scan only
reads media folders, so it can run in production next to the current stack before cutover.
Series episodes follow TVDB's aired order rather than TMDB's, because the files Sonarr named and
the release names on indexers use it, and the two databases number some series differently.

- `[G-1]` Build the movie and series catalog by scanning root folders: each `{tmdb-N}` folder
  becomes a title with TMDB metadata, a series gets its seasons and episodes from TVDB, and its
  video files become `media_files` rows.
- `[G-2]` Keep the catalog in step with the disk and with TMDB and TVDB on a schedule and on demand.
- `[G-3]` Add a title from a TMDB search, which creates its folder, and remove a title, which
  deletes its folder.
- `[G-4]` Configure root folders and the defaults for new titles from a settings screen.
- `[G-5]` Browse movies and series, and edit monitoring and quality profile, from Movies and Series
  screens.
- `[NG-1]` Searching, grabbing and importing releases, renaming files, and the naming settings.
- `[NG-2]` Editing quality profiles. The profiles spec owns them.
- `[NG-3]` Parsing file names and mapping them to episodes. `docs/release_parsing.spec.md` owns both.
- `[NG-4]` Language profiles, the preferred-language editor and Plex. The subtitles and language
  sync specs own them.
- `[NG-5]` Library events for other features. Transcoding reacts to Armadarr's own import, which
  the import spec adds.
- `[NG-6]` Filesystem watching. Scans run on a schedule and on demand.
- `[NG-7]` History rows for scans, additions and removals.
- `[NG-8]` Scene and XEM episode numbering (`docs/database_schema.spec.md` `[C-1]`).
- `[NG-9]` Probing files with ffprobe. `media_files.media_info` stays `NULL`.

## Design

- ~~`[PI-1]` The disk is the truth for what exists: a `{tmdb-N}` folder in a root folder is a title,
  and a title has no existence apart from its folder.~~
- `[PI-1.1]` The disk is the truth for which media is present. A title whose folder is gone stays in
  the catalog so it stays wanted.
- `[PI-2]` Failing safe over failing clean: when the disk looks wrong, such as an unreadable root
  folder, the scan changes nothing rather than dropping state.
- `[PI-3]` TMDB anchors every title and its metadata. TVDB supplies only a series' seasons and
  episodes (`docs/database_schema.spec.md` `[KD-2]`).

| Decision                        | Choice                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           | Rationale                                                                                                                                                                                                    |
| ------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `[KD-1]` Title identity on disk | A direct subfolder of a root folder is a title when its name contains exactly one `{tmdb-N}` token. The root folder's `media_kind` decides movie or series.                                                                                                                                                                                                                                                                                                                                                                                                                      | The existing Radarr and Sonarr naming already carries the token, and Autoscan relies on it.                                                                                                                  |
| `[KD-2]` Auto-add               | Every scan adds an unknown `{tmdb-N}` folder with the add defaults (`[CT-3]`).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | Adding a root folder migrates its whole library. Unlike Radarr, there is no Library Import screen.                                                                                                           |
| `[KD-3]` Removal                | Removing a title deletes its folder and files after a confirmation that names the path. No exclusion list.                                                                                                                                                                                                                                                                                                                                                                                                                                                                       | With auto-add, a title whose folder stays comes back on the next scan (`[PI-1.1]`).                                                                                                                          |
| `[KD-4]` File identity          | A video file is identified by path, size and modification time. A change to size or modification time at the same path replaces the `media_files` row, which drops its derived state.                                                                                                                                                                                                                                                                                                                                                                                            | `docs/database_schema.spec.md` `[G-4]`. A feature that rewrites a file in place, such as transcoding, updates the row's size and time in the same step, so its state survives.                               |
| ~~`[KD-5]` Scan safety~~        | ~~A root folder that is missing, unreadable or empty while the catalog holds titles under it is skipped and reported, and its title issues are kept. A title whose folder disappeared keeps its row and loses its files.~~                                                                                                                                                                                                                                                                                                                                                       | ~~An unmounted disk must not wipe the catalog and every subtitle and transcode scan. A missing title stays wanted, as in Radarr.~~                                                                           |
| `[KD-5.1]` Scan safety          | Skip a missing or unreadable root folder. Skip an empty root if it still has catalogued titles. A title whose folder is confirmed absent keeps its row and loses its files. If any required file or subfolder cannot be read or inspected, keep that title's file rows and associations unchanged.                                                                                                                                                                                                                                                                               | An unmounted disk or an incomplete listing must not drop file state.                                                                                                                                         |
| ~~`[KD-6]` Moved folder~~       | ~~A new folder whose `tmdb-N` belongs to a title whose old folder is gone updates that title's path. If both folders exist, the new one is reported as a duplicate.~~                                                                                                                                                                                                                                                                                                                                                                                                            | ~~A renamed folder keeps the title's id, settings and history.~~                                                                                                                                             |
| `[KD-6.1]` Moved folder         | Update the title's path only when a successful listing of its available old root confirms the old folder is absent. Otherwise keep the old path and report the candidate as `duplicate`.                                                                                                                                                                                                                                                                                                                                                                                         | A renamed folder keeps the title's id, settings and history. A second copy cannot take over while the original root is unavailable.                                                                          |
| ~~`[KD-7]` Scan schedule~~      | ~~The scan of every root folder is the job `library.scan` of the task manager (`docs/tasks.spec.md` `[CT-1]`), with `Every` 12 h. `ScanLibrary` and adding a root folder request a run. A scan reads the disk and calls TMDB and TVDB only to add a title. `ScanLibrary` is the only library-wide manual action.~~                                                                                                                                                                                                                                                               | ~~Autoscan scans every 12 h. Radarr and Sonarr still import during the parallel run, and the import spec emits files directly after cutover. A restart does not rescan (`[C-14]`).~~                         |
| `[KD-7.1]` Scan schedule        | The scan of every root folder is the job `library.scan` of the task manager (`docs/tasks.spec.md` `[CT-1]`), with `Every` 12 h. `ScanLibrary` and adding a root folder request a run. The scan calls TMDB and TVDB only when trying to add a title.                                                                                                                                                                                                                                                                                                                              | Radarr and Sonarr still import during the parallel run. The import spec emits files directly after cutover. A restart does not force a scan (`[C-14]`).                                                      |
| ~~`[KD-8]` Metadata refresh~~   | ~~A job separate from the scan, `library.refresh`, has `Every` 24 h. It refreshes a title from TMDB, and a series' episodes from TVDB, only when `[CT-8]` selects it. `RefreshTitle` refreshes one title from its page, whatever `[CT-8]` says. A refresh writes `original_language`, never `preferred_language`. Episodes are matched by `tvdb_id`, so a renumbered episode keeps its row and file. An episode TVDB dropped is deleted unless it has a file. Adding a title and a successful refresh set `refreshed_at`. A failed refresh leaves it, so the next run retries.~~ | ~~`docs/database_schema.spec.md` `[KD-7]`. Radarr and Sonarr refresh only titles still changing, with a periodic backstop. Skipping titles refreshed in the last 12 h makes a restart cheap.~~               |
| `[KD-8.1]` Metadata refresh     | `library.refresh` runs every 24 h. Its scheduled runs and `RunTask` requests use `[CT-8]`. `RefreshTitle` bypasses it for one title. Refresh updates one title atomically, writes `original_language` but not `preferred_language`, and retains episode rows and file links by `tvdb_id`. Drop only episodes with no file and no match in TVDB. Keep seasons with retained episodes. A reused slot is unresolved when the dropped episode has a file (`[OQ-1]`). Only add and successful refresh set `refreshed_at`.                                                             | `RunTask` starts the same job (`docs/tasks.spec.md` `[CT-4]`). The backstop revisits settled titles without overwriting the operator's language preference (`docs/database_schema.spec.md` `[KD-7]`).        |
| ~~`[KD-9]` Serialization~~      | ~~The scan handles one title folder at a time under the library lock. Add, delete and refresh of a title take the same lock.~~                                                                                                                                                                                                                                                                                                                                                                                                                                                   | ~~A delete then never races a scan re-adding its folder, and waits at most for one folder's metadata calls.~~                                                                                                |
| `[KD-9.1]` Serialization        | The scan takes the library lock for one title at a time. Title add, delete and refresh, and root folder removal take the same lock. Under the lock, the scan checks that the root id is still registered before changing catalog rows or reconciling issues. It rechecks that a candidate folder still exists before adding or moving a title.                                                                                                                                                                                                                                   | A scan cannot re-create a removed title from a stale listing or re-create issues for a root that was unregistered.                                                                                           |
| `[KD-10]` Credentials           | `TMDB_API_TOKEN`, `TVDB_API_KEY` and the optional `TVDB_PIN`, from the environment or their `_FILE` variables (`[CT-6]`).                                                                                                                                                                                                                                                                                                                                                                                                                                                        | One account per provider, set at deploy time, like the encryption key.                                                                                                                                       |
| `[KD-11]` Metadata language     | TMDB requests use `language=en-US`, and TVDB episode lists are requested in `eng`. Alternate titles come from TMDB's alternative titles.                                                                                                                                                                                                                                                                                                                                                                                                                                         | The existing folder names are English titles, and release names mostly are.                                                                                                                                  |
| `[KD-12]` Folder name on add    | `<Title> (<Year>) {tmdb-N}`, or `<Title> {tmdb-N}` without a year, with Radarr's smart colon replacement and `<>:"/\|?*` removed.                                                                                                                                                                                                                                                                                                                                                                                                                                                | Matches the folders Radarr and Sonarr wrote. The naming templates arrive with import (`[NG-1]`).                                                                                                             |
| `[KD-13]` Delete precondition   | `DeleteTitle` carries the path the confirmation showed, and fails with `FailedPrecondition` when the title's path differs.                                                                                                                                                                                                                                                                                                                                                                                                                                                       | Same reason as `docs/download_clients.spec.md` `[KD-20]`: a rename between confirmation and request must not delete another folder.                                                                          |
| `[KD-14]` Root folder removal   | Deleting a root folder removes its titles from the catalog and leaves the disk untouched.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        | The folder is no longer scanned, so its titles do not return. Unregistering a mount must not delete media.                                                                                                   |
| `[KD-15]` Posters               | The browser loads posters from `image.tmdb.org` with the stored `poster_path`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | Proxying images would cost server memory (`docs/project_foundation.spec.md` `[CT-10]`) for no gain on the tailnet.                                                                                           |
| `[KD-16]` Episode source        | A series' seasons and episodes come from TVDB's `official` (aired) order. Its `tvdb_id` comes from TMDB's external ids. A series without one is not added.                                                                                                                                                                                                                                                                                                                                                                                                                       | Sonarr named the existing files in this order, and scene numbering is TVDB's with corrections. TMDB's own order differs for anime, split seasons and double-length episodes. Sonarr also requires a TVDB id. |
| `[KD-17]` Attribution           | The Movies and Series screens and every title page show "Metadata provided by TMDB and TheTVDB", linking to both, and TMDB's notice that the product is not endorsed or certified by TMDB.                                                                                                                                                                                                                                                                                                                                                                                       | Both providers' terms require a credit where their metadata is shown.                                                                                                                                        |
| ~~`[KD-18]` Scan issues~~       | ~~A folder or file the scan reports becomes an issue of the job `library.scan` (`docs/tasks.spec.md` `[CT-3]`), with its path as subject and the `[CT-2]` reason. Each root folder has two scopes: `<id>` for its own availability and `<id>/titles` for its folders and files. A scan reconciles `<id>` for every root folder, and `<id>/titles` only for a root folder it read. Deleting a root folder clears both through the job's handle (`docs/tasks.spec.md` `[KD-8]`).~~                                                                                                 | ~~The problems survive a restart and reach the Issues screen and Telegram. An unmounted root folder adds one issue and keeps its titles' issues and their dismissals (`[PI-2]`).~~                           |
| `[KD-18.1]` Scan issues         | A scan reports issues under `library.scan` with the path as subject and the `[CT-2.1]` reason. It reconciles `<id>` for each registered root's availability and `<id>/titles` only for an available root. If a title's file inventory is incomplete, carry previous descendant issues into that reconciliation and report `folder_unreadable` at the title path. Root removal clears both scopes through the job's handle (`docs/tasks.spec.md` `[KD-8]`).                                                                                                                       | A failed read must not clear issues or their dismissals. The issues survive restart and appear on the Issues screen.                                                                                         |

## Outcome

- `[SO-1]` Scanning a root folder catalogs every `{tmdb-N}` folder with TMDB metadata, TVDB
  episode numbering for a series, and its video files. Every folder or file it cannot catalog
  stays an issue until a scan no longer reports it. — demonstrated by `[VC-1.1]`, `[VC-4]`, `[VC-12]`
- `[SO-2]` The catalog follows the disk. A changed file gets a new row without derived state, a
  removed file loses its row, and a renamed folder moves its title. A root folder that looks
  unmounted keeps its catalog rows and title issues. A partial read does not drop file state. —
  demonstrated by `[VC-2]`, `[VC-3.1]`, `[VC-13]`, `[VC-14]`
- `[SO-3]` The metadata refresh keeps titles, seasons and episodes current without overwriting the
  operator's preferred language. The operator can bypass the refresh policy for one title from
  its page. — demonstrated by `[VC-5.1]`
- `[SO-4]` The operator adds a title from a TMDB search, which creates its folder, and removes a
  title, which deletes its folder and never anything outside its root folder. — demonstrated by
  `[VC-6]`, `[VC-7]`
- `[SO-5]` The operator manages root folders and add defaults from the settings screen. Removing a
  root folder unregisters its titles and keeps their files. — demonstrated by `[VC-8.1]`, `[VC-10]`
- `[SO-6]` The Movies and Series screens list the catalog with its filters and open each title's
  details. — demonstrated by `[VC-10]`
- `[SO-7]` The server scans a 2,000-title library within its memory budget. — demonstrated by
  `[VC-11]`

## Contracts

### [CT-1.1] Tables

Kind: schema · Anchor: null

The `library` migration creates the tables of `docs/database_schema.spec.md` `[CT-5]`, including
`transcode_scans`, after the `profiles` migration. This spec writes `root_folders`, `movies`,
`movie_alternate_titles`, `series`, `series_alternate_titles`, `seasons`, `episodes` and
`media_files`. It adds `library.scan` and `library.refresh` to `task_name` and `issue_source`,
and the scan reasons in `[CT-2.1]` to `issue_reason` (`docs/database_schema.spec.md` `[CT-12.1]`).

~~`[CT-1]` took the file's quality and revision directly from the parser and initialized episode
monitoring from the season, except that `future` monitored unaired episodes on add.~~

| Column                                                                | Written by this spec                                                                                                                                                                                       |
| --------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `clean_title`                                                         | the release parser's title normalization                                                                                                                                                                   |
| `preferred_language`                                                  | `original_language` when the title is added, then only by the language sync spec                                                                                                                           |
| `in_cinemas_on`, `digital_release_on`, `physical_release_on`          | the earliest TMDB release date of type 3, 4 and 5, across countries                                                                                                                                        |
| `series.status`                                                       | `Returning Series` → `continuing`. `Ended`, `Canceled` → `ended`. Anything else → `upcoming`.                                                                                                              |
| `series.series_type`                                                  | `standard` on add, then edited by the operator                                                                                                                                                             |
| `series.monitor_new_seasons`                                          | on add, `true` for `all` and `false` for `none`. The value for `future` is unresolved (`[OQ-2]`). The operator can override it in `UpdateSeries`.                                                          |
| `seasons.monitored`                                                   | season 0 starts unmonitored. On add, other seasons are monitored for `all` only. On refresh, a newly discovered non-special season takes `series.monitor_new_seasons`.                                     |
| `episodes.monitored`                                                  | Toggling a season in `UpdateSeries` sets its episodes. New episodes normally take their season's value. `future` monitors episodes not yet aired on add. Its behavior on refresh is unresolved (`[OQ-2]`). |
| `series.tvdb_id`                                                      | TMDB's `external_ids.tvdb_id`                                                                                                                                                                              |
| `seasons`, `episodes`                                                 | TVDB's `official` episode list: `seasonNumber`, `number`, `absoluteNumber` (store `NULL` when it is 0), `name`, `overview`, `runtime`, and the episode `id` as `tvdb_id`                                   |
| `episodes.aired_at`                                                   | the end of TVDB's `aired` date in UTC−12, the earliest time it is over everywhere: `2026-01-05` becomes `2026-01-06T12:00:00Z`                                                                             |
| `media_files.quality`, `quality_revision`, `release_group`, `edition` | the release parser's result. If `ParseMovie` returns no match and did not time out, use `Unknown`, revision `1`, and `NULL` for group and edition.                                                         |
| `media_files.scene_name`                                              | `NULL`: a scanned file has no known release name                                                                                                                                                           |

### [CT-2.1] Scan

Kind: invariant · Anchor: null

~~`[CT-2]` A scan of an unchanged library calls neither TMDB nor TVDB, and writes nothing.~~

A scan walks each root folder's direct subfolders. A video file has one of the extensions
`.mkv .mp4 .m4v .avi .mov .ts .wmv .webm`, compared case-insensitively. Visit title folders in
lexicographic order of absolute path. A catalogued title's existing folder takes precedence over
a new candidate.

| Folder or file                                                                                                                                          | Outcome                                                                                                                                                                         |
| ------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| folder of a known title                                                                                                                                 | files reconciled                                                                                                                                                                |
| folder with no `{tmdb-N}` token, or more than one                                                                                                       | reported `no_tmdb_id`, skipped                                                                                                                                                  |
| unknown folder whose `tmdb-N` is not in the catalog                                                                                                     | title fetched from TMDB and added, then files reconciled                                                                                                                        |
| unknown folder whose `tmdb-N` belongs to a title whose folder is confirmed absent                                                                       | title path updated (`[KD-6.1]`), then files reconciled                                                                                                                          |
| unknown folder whose `tmdb-N` belongs to a title whose folder exists or cannot be confirmed absent                                                      | reported `duplicate`, skipped                                                                                                                                                   |
| root folder skipped under `[KD-5.1]`                                                                                                                    | reported `root_folder_unavailable`                                                                                                                                              |
| title folder whose required file inventory is incomplete                                                                                                | reported `folder_unreadable`, file rows and associations unchanged                                                                                                              |
| TMDB or TVDB answers 404                                                                                                                                | reported `tmdb_not_found` or `tvdb_not_found`, skipped                                                                                                                          |
| TMDB or TVDB fails otherwise                                                                                                                            | reported `metadata_unavailable`, skipped                                                                                                                                        |
| series whose TMDB record has no TVDB id                                                                                                                 | reported `no_tvdb_id`, skipped                                                                                                                                                  |
| no quality profile for the media kind                                                                                                                   | reported `no_quality_profile`, skipped                                                                                                                                          |
| movie folder: video files directly inside                                                                                                               | none: no file. One: that file, with metadata from `ParseMovie` on its basename. Several: reported `ambiguous`, row unchanged                                                    |
| series folder: video files inside it or one level down                                                                                                  | new and changed files, and files that did not match on the previous scan, are parsed with `ParseEpisodePath` and attached with `MatchEpisodes` (`docs/release_parsing.spec.md`) |
| series file whose episodes are not all in the catalog, or do not parse                                                                                  | reported `unmatched_file`                                                                                                                                                       |
| file whose parse lists a pattern in `TimedOut` (`docs/release_parsing.spec.md` `[KD-8]`)                                                                | reported `parse_timeout`, rows unchanged                                                                                                                                        |
| series file naming an episode another file already holds                                                                                                | reported `ambiguous`, rows unchanged                                                                                                                                            |
| subfolder named as a Plex extra (`Extras`, `Featurettes`, `Behind The Scenes`, `Deleted Scenes`, `Interviews`, `Scenes`, `Shorts`, `Trailers`, `Other`) | ignored                                                                                                                                                                         |

- Reconciling inserts a row for a new file, replaces the row of a file whose size or modification
  time changed (`[KD-4]`), and deletes the row of a file confirmed absent. One file naming
  several episodes is one row (`docs/database_schema.spec.md` `[KD-6]`).
- For a series, preserve unchanged files and their episode links before matching other files in
  lexicographic path order. A claim on several episodes succeeds only if every episode is free.
- Retry metadata lookups for eligible folders that the scan has not catalogued, including folders
  that previously returned 404. For unchanged, already catalogued titles, the scan makes no
  metadata calls. If files and issues are unchanged, it changes no catalog or issue rows. The task
  manager still records the run.
- Report and reconcile issues as in `[KD-18.1]`.

### [CT-3] Add defaults

Kind: config · Anchor: null

```json
{
  "movie": { "root_folder_id": "…", "quality_profile_id": "…", "monitored": true, "minimum_availability": "released" },
  "series": { "root_folder_id": "…", "quality_profile_id": "…", "monitor": "all", "season_folder": true }
}
```

This is the `library.add_defaults` setting (`docs/database_schema.spec.md` `[CT-3]`). `monitor` is
`all`, `future` or `none`. A scanned title uses its own root folder and the other defaults. A
missing or dangling quality profile id falls back to the first profile of the media kind by name.
An unset value elsewhere falls back to the values shown.

### [CT-4] Metadata clients

Kind: api · Anchor: null

```go
// app/backend/internal/core/library/metadata.go
type Metadata interface {
	Movie(ctx context.Context, tmdbID int) (MovieMetadata, error)
	// Series returns the series without episodes. TVDBID is 0 when TMDB links none.
	Series(ctx context.Context, tmdbID int) (SeriesMetadata, error)
	Search(ctx context.Context, kind MediaKind, query string) ([]SearchResult, error)
}

type EpisodeSource interface {
	// Episodes returns every episode of the series in TVDB aired order, specials included.
	Episodes(ctx context.Context, tvdbID int) ([]EpisodeMetadata, error)
}

var ErrMetadataNotFound = errors.New("metadata not found")
```

`app/backend/internal/integrations/tmdb` calls `/movie/{id}` with
`append_to_response=alternative_titles,release_dates,external_ids`, `/tv/{id}` with
`alternative_titles,external_ids`, `/search/movie` and `/search/tv`, and returns TMDB's own types.

`app/backend/internal/integrations/tvdb` calls the v4 API and returns TVDB's own types:

- `POST /login` with `apikey` and, when set, `pin` returns a bearer token valid for a month. The
  client keeps it in memory, logs in once for concurrent callers, and on a `401` logs in again and
  retries the request once.
- `GET /series/{id}/episodes/official/eng?page=N` from page 0, following `links.next` until it is
  `null`. A page holds at most 500 episodes.

`core/library` maps both. Tests inject stubs through the interfaces or through `TMDB_API_URL` and
`TVDB_API_URL`.

### [CT-5] API

Kind: api · Anchor: null

```proto
// proto/armadarr/v1/library.proto
service LibraryService {
  rpc ListMovies(ListMoviesRequest) returns (ListMoviesResponse);       // NO_SIDE_EFFECTS
  rpc GetMovie(GetMovieRequest) returns (GetMovieResponse);             // NO_SIDE_EFFECTS
  rpc ListSeries(ListSeriesRequest) returns (ListSeriesResponse);       // NO_SIDE_EFFECTS
  rpc GetSeries(GetSeriesRequest) returns (GetSeriesResponse);          // NO_SIDE_EFFECTS, with seasons, episodes and files
  rpc SearchTitles(SearchTitlesRequest) returns (SearchTitlesResponse); // NO_SIDE_EFFECTS, TMDB results marked with the library id when present
  rpc AddTitle(AddTitleRequest) returns (AddTitleResponse);             // media kind, tmdb id, root folder, quality profile, monitoring
  rpc UpdateMovie(UpdateMovieRequest) returns (UpdateMovieResponse);    // monitored, quality profile, minimum availability
  rpc UpdateSeries(UpdateSeriesRequest) returns (UpdateSeriesResponse); // monitored, monitored seasons, monitor_new_seasons, quality profile, series type
  rpc DeleteTitle(DeleteTitleRequest) returns (DeleteTitleResponse);    // id and the confirmed path (`[KD-13]`)
  rpc RefreshTitle(RefreshTitleRequest) returns (RefreshTitleResponse); // one title's metadata, whatever `[CT-8]` says (`[KD-8.1]`)
  rpc ScanLibrary(ScanLibraryRequest) returns (ScanLibraryResponse);    // queues a scan (`[KD-7.1]`)
  rpc GetScanStatus(GetScanStatusRequest) returns (GetScanStatusResponse); // NO_SIDE_EFFECTS: whether a scan runs or is queued, when the last one finished, and when the next is due
}

service LibrarySettingsService {
  rpc ListRootFolders(ListRootFoldersRequest) returns (ListRootFoldersResponse); // NO_SIDE_EFFECTS, with title counts
  rpc AddRootFolder(AddRootFolderRequest) returns (AddRootFolderResponse);
  rpc DeleteRootFolder(DeleteRootFolderRequest) returns (DeleteRootFolderResponse);
  rpc GetAddDefaults(GetAddDefaultsRequest) returns (GetAddDefaultsResponse);    // NO_SIDE_EFFECTS
  rpc UpdateAddDefaults(UpdateAddDefaultsRequest) returns (UpdateAddDefaultsResponse);
}
```

| RPC                           | Errors                                                                                                                                                                                                        |
| ----------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `AddTitle`                    | `AlreadyExists` for a `tmdb_id` in the catalog. `NotFound` for an unknown TMDB id, root folder or profile. `FailedPrecondition` for a series TMDB links to no TVDB id. `Unavailable` when TMDB or TVDB fails. |
| `DeleteTitle`                 | `NotFound` for an unknown id. `FailedPrecondition` when the path differs. `Internal` when the folder cannot be removed; the row then stays.                                                                   |
| `RefreshTitle`                | `NotFound` for an unknown id. `Unavailable` when TMDB or TVDB fails or no longer knows the title; the title then stays as it was.                                                                             |
| `AddRootFolder`               | `InvalidArgument` for a path that is not absolute, not a writable directory, or inside or around another root folder. `AlreadyExists` for a duplicate.                                                        |
| `UpdateMovie`, `UpdateSeries` | `InvalidArgument` for a quality profile of the other media kind (`docs/database_schema.spec.md` `[PI-3]`).                                                                                                    |

Both services are private (`docs/authentication.spec.md` `[CT-1]`).

- `AddTitle` creates the folder named by `[KD-12]` under the root folder, then inserts the title.
  An existing folder of that name is adopted.
- `DeleteTitle` removes the folder, then the row. It removes only a direct child of a registered
  root folder of the title's kind, and never follows a symbolic link out of it.

### [CT-6] Configuration

Kind: config · Anchor: `app/backend/internal/config/config.go#Load`

| Variable         | Required | Meaning                                                                                  |
| ---------------- | -------- | ---------------------------------------------------------------------------------------- |
| `TMDB_API_TOKEN` | yes      | TMDB read access token. Read from `TMDB_API_TOKEN_FILE` when that is set.                |
| `TMDB_API_URL`   | no       | Defaults to `https://api.themoviedb.org/3`. Tests point it at a stub.                    |
| `TVDB_API_KEY`   | yes      | TVDB v4 project API key. Read from `TVDB_API_KEY_FILE` when that is set.                 |
| `TVDB_PIN`       | no       | TVDB subscriber PIN, sent at login when set. Read from `TVDB_PIN_FILE` when that is set. |
| `TVDB_API_URL`   | no       | Defaults to `https://api4.thetvdb.com/v4`. Tests point it at a stub.                     |

`services.armadarr` in `flake.nix` gains `secrets.tmdbTokenFile`, `secrets.tvdbApiKeyFile` and the
optional `secrets.tvdbPinFile`, mapped onto the `_FILE` variables.
The deployment gives the service user write access to the media folders, for example through
`users.users.armadarr.extraGroups`, as plex-nix does for Radarr.

### [CT-7] Screens

Kind: boundary · Anchor: null

| Route               | Shows                                                                                                                                                                                                                    |
| ------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `/movies`           | Poster grid with pills All, Missing and Unmonitored and their counts, and Add movie. Missing: monitored, available under `minimum_availability`, and no file.                                                            |
| `/series`           | Same grid. Missing: a monitored episode aired with no file. Add series.                                                                                                                                                  |
| `/movies/[id]`      | Metadata, file path, size and quality, monitored, quality profile, minimum availability, Refresh metadata, Delete.                                                                                                       |
| `/series/[id]`      | Metadata, seasons with their episodes and files, monitored per series and season, quality profile, series type, Refresh metadata, Delete.                                                                                |
| Add dialog          | TMDB search, results marked when already in the library, then root folder, quality profile and monitoring prefilled from `[CT-3]`.                                                                                       |
| Delete confirmation | Names the folder path and states that the folder and every file in it are deleted.                                                                                                                                       |
| `/settings/library` | A new settings area: root folders with their kind and title count, Add root folder, Delete with the title count, the add defaults, Scan now with the scan status, and the number of library issues linking to `/issues`. |

`docs/mockups/index.html` gains the Series grid, a title page, the add dialog and the library
settings area before the client lands. Every screen showing metadata carries the credit of
`[KD-17]`.

### [CT-8] Metadata refresh policy

Kind: invariant · Anchor: null

The task of `[KD-8.1]` applies the first row that matches a title. A `NULL` `refreshed_at` counts as
more than 30 days ago.

| Title                                                                                                                               | Refreshed |
| ----------------------------------------------------------------------------------------------------------------------------------- | --------- |
| `refreshed_at` less than 12 h ago                                                                                                   | no        |
| `refreshed_at` more than 30 days ago                                                                                                | yes       |
| movie without `digital_release_on` and `physical_release_on`, or whose earlier of the two is less than 30 days ago or in the future | yes       |
| series whose `status` is not `ended`, or with an episode whose `aired_at` is less than 30 days ago                                  | yes       |
| any other title                                                                                                                     | no        |

## Acceptance

- ~~`[VC-1]` Given a temporary movie root folder and a TMDB stub, a scan produces the table below,
  and a second scan makes no TMDB call and no write. Deleting `Notes` and scanning again deletes its
  issue and keeps the others. — demonstrates `[SO-1]`~~

- `[VC-1.1]` Given a temporary movie root folder, a movie quality profile and a TMDB stub, scan the
  folders below. Add `Copy {tmdb-87827}` only after the first scan has catalogued Life of Pi. A
  repeat scan with the same folders and responses calls TMDB only for `Gone` and changes no
  catalog or issue rows. When the stub starts returning metadata for `Gone` and `Notes` is
  removed, the scan adds the missing movie and clears both issues. — demonstrates `[SO-1]`

  | Folder                                                                          | Result                                                                                  |
  | ------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------- |
  | `Life of Pi (2012) {tmdb-87827}` with one file                                  | movie with the stub's title and `original_language` `hi`, one file row                  |
  | `Notes`                                                                         | issue `no_tmdb_id`                                                                      |
  | `Copy {tmdb-87827}`                                                             | issue `duplicate`                                                                       |
  | `Two Files (2001) {tmdb-11}` with two `.mkv`                                    | movie with no file, issue `ambiguous`                                                   |
  | `Unlabelled {tmdb-12}` with file `0e895c37245186812cb08aab1529cf8ee389dd05.mkv` | movie with one file of quality `Unknown`, revision `1`, and no release group or edition |
  | `Gone {tmdb-999999}`, stub answers 404                                          | issue `tmdb_not_found`, no movie                                                        |

- `[VC-2]` Given a scanned movie whose file has a `transcode_scans` row: a rescan after changing
  the file's size gives the file a new row id and no transcode scan. Rescanning without a change
  keeps the row id. Deleting the file and rescanning removes its row. Renaming the folder keeps
  the movie's id with the new path. — demonstrates `[SO-2]`
- ~~`[VC-3]` Given three catalogued movies in a root folder, a scan after emptying the root folder,
  and one after removing it, change no catalog row, record a `root_folder_unavailable` issue, and
  keep the dismissed `no_tmdb_id` issue of a folder under it. Restoring the folders and scanning
  deletes the `root_folder_unavailable` issue. —
  demonstrates `[SO-2]`~~
- `[VC-3.1]` Given three catalogued movies in a root folder, scan after emptying the root and
  again after removing it. Both scans preserve the catalog rows and a dismissed `no_tmdb_id`
  issue and report `root_folder_unavailable`. While the old root is missing, a folder with
  the same TMDB id in a second root does not take over. Restoring the original folders clears
  the availability issue. — demonstrates `[SO-2]`
- `[VC-4]` Given a TMDB stub whose series links TVDB id `500` and lists one episode in season 1,
  a TVDB stub listing for `500` one special and episodes S01E01 to S01E03 with ids `101` to `103`,
  and a series folder holding `Season 01/Show - S01E02E03.mkv`, `Season 01/Show - S09E01.mkv` and
  `Featurettes/Making Of.mkv`: episodes `102` and `103` share one file row, S09E01 is reported
  `unmatched_file`, the featurette is not reported, and season 0 is unmonitored. A second series
  folder whose TMDB record links no TVDB id is reported `no_tvdb_id`. An episode whose `aired` is
  `2026-01-05` has `aired_at` `2026-01-06T12:00:00Z`. — demonstrates `[SO-1]`
- ~~`[VC-5]` Under a fixed clock, the refresh task calls the stubs for exactly the titles marked yes
  below. `RefreshTitle` on movie D then calls the TMDB stub and sets its `refreshed_at`. Given a
  movie with `preferred_language` `fr`, and a stub that now answers
  `original_language` `ja`, a refresh stores `ja` and keeps `fr`. Given a series whose TVDB stub
  drops E2 and E3, where E3 has a file, and moves the episode with id `104` and a file from S01E04
  to S02E01: a refresh deletes E2, keeps E3, and keeps `104`'s row and file under S02E01. —
  demonstrates `[SO-3]`~~
- `[VC-5.1]` Under a fixed clock, request `library.refresh` through `RunTask`. It calls the stubs
  for exactly the titles marked yes below. `RefreshTitle` on movie D bypasses the policy and sets
  `refreshed_at`. A refresh that changes `original_language` from `hi` to `ja` keeps
  `preferred_language` at `fr`. For a series whose TVDB stub drops E2 without a file and E3 with
  one, moves TVDB id `104` from S01E04 to S02E01, and inserts a new episode at S01E04: refresh
  deletes E2, keeps E3, and preserves the row and file of `104`. A rescan with the unchanged
  filename `Show - S01E04.mkv` leaves that file on `104` and the new S01E04 without a file. —
  demonstrates `[SO-3]`

  | Title | `refreshed_at` | Dates and status                                    | Refreshed |
  | ----- | -------------- | --------------------------------------------------- | --------- |
  | A     | 2 h ago        | movie, digital release in 3 months                  | no        |
  | B     | 40 days ago    | movie, digital release in 2001                      | yes       |
  | C     | 2 days ago     | movie, digital release 10 days ago                  | yes       |
  | D     | 2 days ago     | movie, digital release in 2020, no physical release | no        |
  | E     | 2 days ago     | movie, no digital or physical release date          | yes       |
  | F     | 2 days ago     | series, `continuing`                                | yes       |
  | G     | 2 days ago     | series, `ended`, last episode aired 10 days ago     | yes       |
  | H     | 2 days ago     | series, `ended`, last episode aired in 2015         | no        |

- `[VC-6]` Through the generated Go client, `AddTitle` for the stub's `Mission: Impossible` (1996,
  `tmdb-954`) creates `Mission - Impossible (1996) {tmdb-954}` and the movie. Adding it again
  returns `AlreadyExists`. — demonstrates `[SO-4]`
- `[VC-7]` `DeleteTitle` with the shown path removes the folder and the movie, and the next scan
  does not add it again. With another path, it returns `FailedPrecondition` and the folder stays.
  For a title folder that is a symbolic link to a directory outside the root folder, it removes
  the link and leaves the directory's files. — demonstrates `[SO-4]`
- ~~`[VC-8]` `AddRootFolder` returns `InvalidArgument` for `relative/path`, a missing directory and a
  subfolder of an existing root folder. `DeleteRootFolder` on a root folder with two movies removes
  both rows and their issues and leaves both folders, and a scan does not add them again. —
  demonstrates `[SO-5]`~~
- `[VC-8.1]` `AddRootFolder` returns `InvalidArgument` for a relative path, a missing directory
  and a subfolder of an existing root. Pause a scan after it lists a root folder with two
  catalogued movies and before it processes those folders. `DeleteRootFolder` removes both
  catalog rows and both issue scopes without changing the disk. Resuming the scan does not
  re-create the rows or issues. — demonstrates `[SO-5]`
- `[VC-9]` `config.Load` without `TMDB_API_TOKEN`, or without `TVDB_API_KEY`, fails with an error
  naming the variable. With `TVDB_API_KEY_FILE` it reads the file without its trailing newline. —
  demonstrates `[SO-1]`
- `[VC-10]` Client stories render over a router transport built from the generated services. The
  Movies grid shows the counts the stub returns for All, Missing and Unmonitored, and Missing lists
  only the missing movie. Add movie sends `AddTitle` with the defaults from `GetAddDefaults`. The
  delete confirmation shows the path and sends it in `DeleteTitle`. The library settings area
  lists root folders and sends `DeleteRootFolder` after a confirmation naming the title count. The
  Movies grid and a series page show the `[KD-17]` credit. — demonstrates `[SO-5]`, `[SO-6]`
- `[VC-11]` `just memory` runs the child with a root folder of 2,000 movie folders and a TMDB stub,
  and passes after the first scan, which a job that never ran starts at once. — demonstrates `[SO-7]`
- `[VC-12]` Given a TVDB stub that accepts only the token it issued for key `k-test` and PIN
  `p-test`, and serves a series' episodes on three pages: two concurrent `Episodes` calls log in
  once and each return the episodes of all three pages. After the stub revokes the token, the next
  call logs in again and succeeds. A stub that answers `401` after a fresh login fails the call
  after one retry. — demonstrates `[SO-1]`
- `[VC-13]` Given a scanned series with a file and a dismissed issue under season 1, make the
  season directory unreadable while the root stays available. A scan preserves the file row,
  its episode links and the dismissed issue, and reports `folder_unreadable` at the title path.
  Restoring access clears the new issue. — demonstrates `[SO-2]`
- `[VC-14]` Given two new files `Show - S01E01-A.mkv` and `Show - S01E01-B.mkv`, the scan links A
  and reports B as `ambiguous`. Add `Show - S01E01-0.mkv`. The next scan leaves A linked and reports
  both other files as `ambiguous`. Delete A. The next scan links 0 and clears its issue. —
  demonstrates `[SO-2]`

## Caveats

- ~~`[C-1]` This spec depends on two specs not written yet: profiles, for `quality_profiles` and its
  migration, and release parsing, for `clean_title`, quality, release group, edition and episode
  numbers from a file name. Each must land first. The parser has to return a quality for every
  file, since `media_files.quality` is `NOT NULL`.~~
- ~~`[C-2]` The `settings` domain does not exist yet. The profiles spec or this one, whichever lands
  first, adds its migration and typed access.~~
- `[C-1.1]` This spec depends on `docs/tasks.spec.md`, for the task manager and `issues`, on
  `docs/profiles.spec.md`, for the `settings` domain, the `quality_profiles` table and its first
  synced profiles, and on `docs/release_parsing.spec.md`, for `clean_title`, quality, release
  group, edition, and `MatchEpisodes`, which maps a series file to its episodes. All three land
  first.
- `[C-3]` Episodes follow TVDB aired order, which the files Sonarr named share. A file named with
  scene numbers that differ from TVDB's, mostly anime, is reported `unmatched_file` (`[NG-8]`).
- `[C-4]` During the parallel run, a title added from the search gets a folder that Radarr and
  Sonarr ignore, and removing a title deletes files those apps still track. Adding and removing
  titles is for after cutover. Scanning is safe before.
- `[C-5]` A file Radarr or Sonarr is still copying can be scanned half written. The next scan sees
  its final size and replaces the row.
- `[C-6]` TVDB's `aired` is a date without a time. Storing the end of that date in UTC−12 means an
  episode never counts as aired early, but it can count as aired up to about two days late. A
  later evolution can take exact air times from TVmaze, which needs no key, as HolyArrs does.
- `[C-7]` Posters load from `image.tmdb.org` directly, so the browser contacts TMDB.
- `[C-8]` Only English metadata is stored (`[KD-11]`). Titles show in English even when the
  operator searches in French.
- `[C-9]` TVDB licenses its API: a project key and, for some projects, a subscriber PIN, which
  TVDB sells at $11.99 a year. The deployment's project key logged in without a PIN on
  2026-12-02.
- `[C-10]` On 2026-12-02 the live API answered as `[CT-4]` describes, unlike TVDB's
  `swagger.yml`, which documents the `/{lang}` episode list without episodes. The `eng` list
  returns English names where the list without a language returns the original ones, Japanese for
  One Piece. The token lifetime of a month comes from the same file and was not observed.
- `[C-11]` A series TVDB does not list cannot be added (`[KD-16]`). Sonarr has the same limit.
- `[C-12]` An edit on TMDB or TVDB to a title `[CT-8]` considers settled shows up within 30 days.
  TMDB's `/movie/changes` and `/tv/changes` and TVDB's `/updates` would bring that down to a day,
  as Radarr does with its own change feed. On 2026-12-02, TVDB's feed listed 2,757 series and
  10,910 episode updates for one day, 28 pages of 500. TMDB's feed pages hold 100 ids, and its
  volume was not measured. For a library of about 500 titles, reading the feeds costs about as
  many calls as refreshing every title. The refresh does not use them, although the time of its
  previous run is in `task_runs` (`docs/database_schema.spec.md` `[CT-14]`).
- `[C-13]` A TMDB or TVDB outage during a scan turns every unknown folder into a
  `metadata_unavailable` issue, which the next scan clears once the provider answers.
- `[C-14]` A disk change made while the server is down waits for the next due scan, up to 12 h
  later, or for Scan now (`[KD-7.1]`).

## Open Questions

- `[OQ-1]` If TVDB drops an episode with a file and gives its season and episode number to
  another TVDB id, should refresh keep the old catalog mapping and report a conflict, or give
  the slot to the current TVDB episode and preserve the old episode and file outside the aired
  lineup? — needs: `semantics` · TVDB episode identity, retention of existing files, episode
  numbering constraints
- `[OQ-2]` Should `future` select only the unaired episodes known when a series is added, or
  also monitor newly discovered unaired episodes on refresh? This decides the initial
  `monitor_new_seasons` value for `future` and the behavior for new episodes in an existing
  unmonitored season. The policy must say whether a missing air date counts as future. — needs:
  `semantics` · series add defaults, season monitoring, refresh
