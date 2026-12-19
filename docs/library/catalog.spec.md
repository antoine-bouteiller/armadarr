---
title: Library Catalog and Administration
status: amended
author: Antoine Bouteiller
date: 2026-12-02
module:
  - app/backend/cmd/armadarr
  - app/backend/internal/core/library
  - app/backend/internal/services/library
  - app/backend/internal/database/migrations
  - proto/armadarr/v1/library.proto
  - sqlc.yaml
  - app/frontend/src/features/library
  - app/frontend/src/features/library-settings
  - app/frontend/src/features/issues
  - app/frontend/src/routes/movies
  - app/frontend/src/routes/series
  - app/frontend/src/routes/issues
  - app/frontend/src/routes/settings
  - flake.nix
  - docs/mockups/index.html
related:
  - docs/library/library.spec.md
  - docs/library/scan.spec.md
  - docs/library/metadata.spec.md
  - docs/database_schema.spec.md
  - docs/tasks.spec.md
  - docs/requests.spec.md
  - docs/grabbing.spec.md
---

## Why

The catalog owns administrative changes to titles, roots and season selection. It exposes the
shared Library RPCs to the operator and the add contract to requests.

## Design

The catalog owns schema, serialization and title mutations. The scan and metadata refresh use
the same lock so their observations do not undo an administrative change.

| Decision                     | Choice                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      | Rationale                                                                                                                                                                                                                                                                          |
| ---------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `[KD-1]` Removal             | Removing a title deletes its folder and files after a confirmation that names the path. No exclusion list.                                                                                                                                                                                                                                                                                                                                                                                                                                                                  | With auto-add, a title whose folder stays comes back on the next scan (`docs/library/library.spec.md` `[PI-1]`).                                                                                                                                                                   |
| `[KD-2]` Serialization       | The scan takes the library lock for one title at a time. Title add, folder matching, season removal, title deletion and refresh, and root folder removal take the same lock. Under the lock, the scan checks that the root id is still registered before changing catalog rows or reconciling issues. It rechecks that a candidate folder still exists before adding or moving a title.                                                                                                                                                                                     | A scan cannot re-create a removed title from a stale listing or re-create issues for a root that was unregistered.                                                                                                                                                                 |
| `[KD-3]` Folder name on add  | Movies use TRaSH's `plex-tmdb` folder format, `{Movie CleanTitle} ({Release Year}) {tmdb-{TmdbId}}`. Series use its `plex-tvdb` format, `{Series CleanTitleWithoutYear} {(Series Year)} {tvdb-{TvdbId}}`. `CleanTitle` reproduces Radarr's and Sonarr's `FileNameBuilder.CleanTitle`: `&` becomes `and`, and accents, brackets, and `:`, `'`, `?` and `,` before a space or the end of the title are dropped. `WithoutYear` first strips a trailing `(YYYY)` from the title. A missing year omits the year and its parentheses. `<>:"/\|?*` are removed.                    | The guide's Plex formats. Existing `{tmdb-N}` series folders keep their names. Naming sync from the guide and renames arrive with import (`docs/library/library.spec.md` `[NG-1]`, `docs/profiles.spec.md` `[NG-4]`).                                                              |
| `[KD-4]` Delete precondition | `DeleteTitle` carries the path the confirmation showed, and fails with `FailedPrecondition` when the title's path differs.                                                                                                                                                                                                                                                                                                                                                                                                                                                  | Same reason as `docs/download_clients.spec.md` `[KD-20]`: a rename between confirmation and request must not delete another folder.                                                                                                                                                |
| `[KD-5]` Root folder removal | Deleting a root folder removes its titles from the catalog and leaves the disk untouched.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | The folder is no longer scanned, so its titles do not return. Unregistering a mount must not delete media.                                                                                                                                                                         |
| `[KD-6]` Posters             | The browser loads posters from `image.tmdb.org` with the stored `poster_path`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              | Proxying images would cost server memory (`docs/project_foundation.spec.md` `[CT-10]`) for no gain on the tailnet.                                                                                                                                                                 |
| `[KD-7]` Season selection    | A movie is wanted as a whole until deleted. A series is wanted by season (`[CT-5]`). The admin can remove a selected season without deleting the series. Removal deselects the season and deletes its files, including files shared with retained episodes (`[CT-6]`). A later request can select it again (`docs/requests.spec.md` `[KD-4]`).                                                                                                                                                                                                                              | One add flow records who asked for every season. Following a show does not require requesting each new season or taking on its whole back catalogue.                                                                                                                               |
| ~~`[KD-9]` Title languages~~ | ~~One rule decides a title's languages from its `original_language` and the `library.languages` setting (`[CT-10]`). A title whose original language is the native language is a native title. Any other title is a foreign title. No title carries its own language setting.~~                                                                                                                                                                                                                                                                                             | ~~Audio, subtitles and metadata follow the original language, which refresh keeps current. A per-title override can come later as a nullable column.~~                                                                                                                             |
| `[KD-9.1]` Title languages   | One rule decides a title's languages from its effective original language and the `library.languages` setting (`[CT-10]`). The effective original language is the operator's `original_language_override` when set, and TMDB's `original_language` otherwise. A title whose effective original language is the native language is a native title. Any other title is a foreign title. Refresh updates `original_language` and never touches the override. Every reader of a title's original language, including grabbing, import and transcoding, reads the effective one. | TMDB records the production's language, which can differ from the spoken one: Emilia Pérez (`tmdb-974950`) is French on TMDB and in Radarr's metadata but spoken in Spanish. Keeping TMDB's value beside the override lets the operator see it and return to it without a refresh. |
| `[KD-8]` Stray file removal  | From Issues, the operator deletes the file of a `library.scan` issue with reason `unexpected_file`, or `ambiguous` on an episode video. `DeleteIssueFile` takes the issue id and, under the library lock, deletes only its subject: a regular file in the scan inventory of the scope's root that no `media_files` or `subtitle_files` row holds. It then drops the issue and requests a scan.                                                                                                                                                                              | The issue id binds the request to a path the scan reported, so the client cannot name another path. A file catalogued since the scan reported it stays.                                                                                                                            |

## Outcome

- ~~`[SO-1]` An approved request adds a title and its requested seasons. Deleting a title removes
  its folder without touching files outside its root.~~
- `[SO-1.1]` `Add` creates a title and selects the specified seasons. Deleting a title removes
  its folder without touching files outside its root. — demonstrated by `[VC-1]`, `[VC-2]`, `[VC-7]`
- `[SO-2]` The operator manages root folders and add defaults and matches unresolved folders
  from Issues. Removing a root leaves its files in place. — demonstrated by `[VC-3.1]`,
  `docs/library/library.spec.md` `[VC-1]`
- ~~`[SO-3]` Title pages show availability and let the operator request or remove individual
  seasons. Removal acts on the confirmed file list and reports partial deletion.~~
- `[SO-3.1]` Title pages show availability and let the operator remove individual seasons.
  Removal acts on the confirmed file list and reports partial deletion. — demonstrated by
  `[VC-3.1]`, `[VC-4]`, `[VC-5]`, `[VC-6]`
- `[SO-4]` The operator deletes, from Issues, a file the scan reports as unexpected or as a
  second video for an episode. Catalogued files and paths outside the root stay. — demonstrated
  by `[VC-8]`
- `[SO-5]` The operator sets the native and foreign languages on the library settings
  screen. Every title's metadata, wanted subtitles and wanted audio follow from them and its
  original language. — demonstrated by `[VC-9]`, `docs/library/metadata.spec.md` `[VC-5]`
- `[SO-6]` The operator corrects a title's original language on its page. Its audio, subtitles
  and metadata follow the correction, and refresh keeps it until the operator returns the title
  to TMDB's language. — demonstrated by `[VC-10]`
- `[SO-7]` A pending file's card shows why there are no missing subtitles yet and still lists
  its existing tracks and sidecars. — demonstrated by `[VC-11]`

## Contracts

### [CT-1] Tables

Kind: schema · Anchor: `app/backend/internal/database/migrations/00007_library.sql`

`app/backend/internal/database/migrations/00007_library.sql` is one append-only Goose migration
with an `Up` section. It follows `00006_profiles.sql` so title foreign keys can reference the
profile tables. Start with these task and issue registrations:

```sql
-- +goose Up
ALTER TYPE task_name ADD VALUE IF NOT EXISTS 'library.scan';
ALTER TYPE task_name ADD VALUE IF NOT EXISTS 'library.refresh';
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'library.scan';
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'library.refresh';
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'library.remove_season';
```

The same migration adds the reasons from `docs/library/scan.spec.md` `[CT-1]`,
`docs/library/metadata.spec.md` `[CT-3.1]` and this leaf's `[CT-6]` to `issue_reason`. Use the DDL in
`docs/database_schema.spec.md` `[CT-5]` for the library types and tables. Define `root_folders`
before `movies` and `series`. Define the title tables before alternate titles, `seasons` and
`media_files`. Define `seasons` and `media_files` before `episodes`, and `media_files` before
`subtitle_files`.

| Column             | Catalog value                                                         |
| ------------------ | --------------------------------------------------------------------- |
| `clean_title`      | the release parser's title normalization                              |
| `seasons.selected` | set by `[CT-5]`; there is no movie, series or episode monitoring flag |

For provider-derived values, see `docs/library/metadata.spec.md` `[CT-4.1]`. For file columns
written by the scan, see `docs/library/scan.spec.md` `[CT-4]`.

`app/backend/internal/database/migrations/00018_original_language_override.sql` adds the
operator's override (`[KD-9.1]`):

```sql
-- +goose Up
ALTER TABLE movies ADD COLUMN original_language_override language;
ALTER TABLE series ADD COLUMN original_language_override language;
```

### [CT-2] Add defaults

Kind: config · Anchor: `app/backend/internal/core/library/store.go#addDefaultsKey`

```json
{
  "movie": { "root_folder_id": "…", "quality_profile_id": "…", "minimum_availability": "released" },
  "series": { "root_folder_id": "…", "quality_profile_id": "…", "season_folder": true }
}
```

This is the `library.add_defaults` setting (`docs/database_schema.spec.md` `[CT-3]`). A scanned
title uses its own root folder and the other defaults. A missing or dangling quality profile id
falls back to the first profile of the media kind by name. An unset value elsewhere falls back to
the values shown. Season selection is not an add default: a request names its seasons
(`[CT-5]`). The requests flow prefills a request's root folder and profile from it.
`GetAddDefaults` returns both effective defaults and stored choices. Settings edits the stored
choices so a change to one field does not turn other fallbacks into explicit choices.

### [CT-3] API

Kind: api · Anchor: `proto/armadarr/v1/library.proto`, `app/backend/internal/core/library/add.go#Add`

```proto
// proto/armadarr/v1/library.proto
service LibraryService {
  rpc ListMovies(ListMoviesRequest) returns (ListMoviesResponse);       // NO_SIDE_EFFECTS
  rpc GetMovie(GetMovieRequest) returns (GetMovieResponse);             // NO_SIDE_EFFECTS
  rpc ListSeries(ListSeriesRequest) returns (ListSeriesResponse);       // NO_SIDE_EFFECTS
  rpc GetSeries(GetSeriesRequest) returns (GetSeriesResponse);          // NO_SIDE_EFFECTS, with seasons, episodes and files
  rpc SearchTitles(SearchTitlesRequest) returns (SearchTitlesResponse); // NO_SIDE_EFFECTS, query and optional year, TMDB results marked with the library id when present
  rpc MatchFolder(MatchFolderRequest) returns (MatchFolderResponse);    // root folder, folder name, TMDB id, quality profile
  rpc UpdateMovie(UpdateMovieRequest) returns (UpdateMovieResponse);    // quality profile, minimum availability, original language override
  rpc UpdateSeries(UpdateSeriesRequest) returns (UpdateSeriesResponse); // quality profile, series type, original language override
  rpc PreviewRemoveSeason(PreviewRemoveSeasonRequest) returns (PreviewRemoveSeasonResponse); // NO_SIDE_EFFECTS, series id and season number → current file paths and preview token
  rpc RemoveSeason(RemoveSeasonRequest) returns (RemoveSeasonResponse); // series id, season number and preview token ([CT-6])
  rpc DeleteTitle(DeleteTitleRequest) returns (DeleteTitleResponse);    // id and the confirmed path (`[KD-4]`)
  rpc RefreshTitle(RefreshTitleRequest) returns (RefreshTitleResponse); // one title, bypasses the scheduled policy
  rpc DeleteIssueFile(DeleteIssueFileRequest) returns (DeleteIssueFileResponse); // issue id ([KD-8])
}

service LibrarySettingsService {
  rpc ListRootFolders(ListRootFoldersRequest) returns (ListRootFoldersResponse); // NO_SIDE_EFFECTS, with title counts
  rpc AddRootFolder(AddRootFolderRequest) returns (AddRootFolderResponse);
  rpc DeleteRootFolder(DeleteRootFolderRequest) returns (DeleteRootFolderResponse);
  rpc GetAddDefaults(GetAddDefaultsRequest) returns (GetAddDefaultsResponse);    // NO_SIDE_EFFECTS
  rpc UpdateAddDefaults(UpdateAddDefaultsRequest) returns (UpdateAddDefaultsResponse);
  rpc GetLanguages(GetLanguagesRequest) returns (GetLanguagesResponse);          // NO_SIDE_EFFECTS, the effective setting and the offered codes ([CT-10])
  rpc UpdateLanguages(UpdateLanguagesRequest) returns (UpdateLanguagesResponse); // native and foreign codes
}
```

| RPC                           | Errors                                                                                                                                                                                                                                                                                                                 |
| ----------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `MatchFolder`                 | `NotFound` for an unknown root folder, folder, TMDB id or profile. `AlreadyExists` when the folder is a title's path, or the TMDB id belongs to a title whose folder exists. `FailedPrecondition` for a series TMDB links to no TVDB id, or whose TVDB id another series holds. `Unavailable` when TMDB or TVDB fails. |
| `DeleteTitle`                 | `NotFound` for an unknown id. `FailedPrecondition` when the path differs. `Internal` when the folder cannot be removed; the row then stays.                                                                                                                                                                            |
| `RefreshTitle`                | `NotFound` for an unknown id. `Unavailable` if a provider fails or no longer knows the title. `FailedPrecondition` with the affected episode number and TVDB ids for an episode number conflict. Neither failure changes the title.                                                                                    |
| `DeleteIssueFile`             | `NotFound` for an unknown issue or root. `FailedPrecondition` for another source or reason, or a subject that is not a regular, uncatalogued file in the root's scan inventory. `Internal` when the root looks unavailable or the file cannot be removed; the issue then stays. An absent file counts as removed.      |
| `AddRootFolder`               | `InvalidArgument` for a path that is not absolute, not a writable directory, or inside or around another root folder. `AlreadyExists` for a duplicate.                                                                                                                                                                 |
| `UpdateMovie`, `UpdateSeries` | `InvalidArgument` for a quality profile of the other media kind (`docs/database_schema.spec.md` `[PI-3]`), or an override that is not a `language` code. Nothing is stored.                                                                                                                                            |
| `UpdateLanguages`             | `InvalidArgument` for a code outside the metadata languages of `[CT-10]`. Nothing is stored.                                                                                                                                                                                                                           |

Both services are private (`docs/authentication.spec.md` `[CT-1]`). In
`app/backend/internal/services/library`, `service.go` delegates to one `*library.Library` and
maps domain errors to Connect codes. `wire.go` converts domain values to protobuf messages.
Neither file imports pgx or sqlc or calls a metadata provider directly. Season removal errors
are in `[CT-6]`.

```go
// app/backend/internal/core/library/add.go
type AddRequest struct {
	Kind             MediaKind
	TMDBID           int
	RootFolderID     int32
	QualityProfileID int32
	Seasons          []int // TVDB season numbers to select; empty for a movie
}

// Add adds a title, or selects more seasons of a series already in the catalog.
func (l *Library) Add(ctx context.Context, req AddRequest) (id int32, err error)
```

- `Add` is the library's only entry point for a new title outside scan and import. The requests
  service will call it on approval when Requests lands. It creates the folder named by `[KD-3]`
  under the root folder, adopting an existing folder of that name, then inserts the title.
  The folder name cannot start with a dot because the scan ignores those names.
- For a title already in the catalog, `Add` ignores the root folder and profile. It selects the
  listed seasons of a series and leaves the others as they were.
- `Add` fails, changing nothing, for an unknown TMDB id, root folder, profile or season, for a
  series TMDB links to no TVDB id or whose TVDB id another series holds, and when TMDB or TVDB
  fails. The requests service maps these to `NotFound`, `FailedPrecondition` and `Unavailable`.

- Folder matching follows `docs/library/scan.spec.md` `[CT-5]`.
- Metadata refresh follows `docs/library/metadata.spec.md` `[CT-3.1]`.
- `DeleteTitle` removes the folder, then the row. It removes only a direct child of a registered
  root folder of the title's kind, and never follows a symbolic link out of it. ~~A folder that is
  already absent counts as removed.~~ A folder confirmed absent from an available root counts as
  removed. `Add` and `DeleteTitle` leave state unchanged when the root looks unavailable under
  `docs/library/scan.spec.md` `[KD-4]`.

### ~~[CT-4] Screens with request actions~~

### [CT-4.2] Library screens

~~`[CT-4.1]` keyed the title pages by library id at `/movies/[id]` and `/series/[id]` and rendered them from the library's private RPCs.~~

Kind: boundary · Anchor: `app/frontend/src/features/library`, `app/frontend/src/features/library-settings`, `app/frontend/src/features/issues/match-folder-dialog.svelte`

| Route                     | Shows                                                                                                                                                                                                                                                                                                                                           |
| ------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `/movies`                 | Poster grid with All and Missing counts. Missing: available under `minimum_availability` and has no file. A poster's badge shows Available with a file, Missing, or Upcoming otherwise.                                                                                                                                                         |
| `/series`                 | Same grid with All, Available, Partial and Missing counts (`[CT-5]`). A poster's caption shows the year and whether the series ended. Its badge shows availability.                                                                                                                                                                             |
| `/movie/[tmdb]`           | The library block of the title page (`docs/requests.spec.md` `[KD-7]`): file path, size and quality, container and tracks, subtitle files, quality profile, minimum availability, Refresh metadata, Delete.                                                                                                                                     |
| `/tv/[tmdb]`              | The library block of the title page: episodes and files, container and tracks, subtitle files, quality profile, series type, Remove on each selected season (`[CT-6]`), Refresh metadata, Delete. Each selected season shows its availability.                                                                                                  |
| `/issues`                 | A `library.scan` issue with reason `unmatched_folder` offers Match folder. The dialog shows the folder path, preselects the first TMDB result, and lets the operator search for another. It prefills the quality profile from `[CT-2]` and sends `MatchFolder` on confirmation. A `library.scan` issue that `[KD-8]` covers offers Delete file. |
| Delete title confirmation | Names the folder path and states that the folder and every file in it are deleted.                                                                                                                                                                                                                                                              |
| Delete file confirmation  | Names the file path and states that the file is deleted from disk.                                                                                                                                                                                                                                                                              |
| `/settings/library`       | A new settings area: root folders with their kind and title count, Add root folder, Delete with the title count, the add defaults, Scan now and the scan status through `TaskService` (`docs/tasks.spec.md` `[CT-4.1]`), and the unmatched folder and library issue counts linking to `/issues`.                                                |

`/settings/library` also edits the native and foreign languages (`[CT-10]`), each from the
offered codes shown by name, with one line stating what each language controls.

`/movie/[tmdb]` and `/tv/[tmdb]` also edit the original language (`[KD-9.1]`) beside the quality
profile. The first option follows TMDB and names TMDB's language. The others are the `language`
codes shown by name. The header shows the effective original language.

The Match folder dialog reads the root id from the issue's `<id>/titles` scope and the path from
its subject. Its initial search strips id tokens from the folder name, then separates a trailing
`(YYYY)` into the year field. The dialog applies to every `unmatched_folder` case in
`docs/library/scan.spec.md` `[CT-1]`, including an id token the scan could not resolve.

The series page fetches a removal preview before opening the confirmation dialog. The dialog shows
all paths the server returned and says that removal stops automatic grabs for the season. If any
video is shared, it warns that other episodes lose access to it. It does not open on a preview
failure. If removal rejects a stale preview, the client fetches a new one for confirmation. If a
deletion fails, the client shows the error and reloads the series.

A movie is available when `minimum_availability` is `announced`, or `in_cinemas` and
`in_cinemas_on` has passed. Under `in_cinemas` or `released`, it is also available once the
earlier of `digital_release_on` and `physical_release_on` has passed or, with neither date, 90
days after `in_cinemas_on`. A date has passed when it is the server's current UTC date or earlier.

Title pages show current issues from the shared issue store using the standard issue display
(`docs/tasks.spec.md` `[KD-14]`). The scan's path subjects match the title folder or a path
under it. Refresh and season removal issues match the title's scope. The card links to its row
in `/issues`.
Browse filters read file availability independently of issues. Missing is not itself an issue.

Grid posters, issue links, download rows and the `/subtitles` screen link to `/movie/[tmdb]` and
`/tv/[tmdb]`. `docs/requests.spec.md` `[KD-7]` owns the page, its other blocks and its request
actions. `GetMovie`, `GetSeries` and every mutation keep library ids, which the library block carries.

Movie files and expanded episode files use the same Svelte component for the entire file detail
card. Its Subtitles section lists embedded tracks and sidecar files by language, format and
flags. Rows identify whether the subtitle is embedded or external and show the origin for an
external file where applicable. The card does not show subtitle filenames. The episode card uses
a contrasting background to distinguish it from the surrounding season panel.

#### [CT-4.3] File card subtitles

Kind: api · Anchor: `proto/armadarr/v1/library.proto`, `app/backend/internal/services/library/wire.go#encodeFile`, `app/frontend/src/features/library/media-file-card.svelte`

~~The card shows missing subtitles without a transcoding wait status.~~

```proto
// LibraryMediaFile (fields 1–12 unchanged)
bool transcode_pending = 13;
```

`GetMovie` and `GetSeries` encode the file's pending flag. While it is true, `missing_subtitles`
is empty and the Subtitles section shows `<Status tone="wait">` with “Waiting for transcoding”
(“En attente de transcodage” in French) above any embedded tracks and sidecars. It shows neither
“No subtitles.” nor Search, and still lists those subtitles with their existing actions. Otherwise,
the card shows missing subtitles for subtitle-ready files (`docs/subtitles/subtitles.spec.md`
`[CT-2.2]`). The Delete confirmation shows the file's full path. The subtitles spec owns the actions.

The separate `/subtitles` screen is a read-only overview of missing subtitles with links to the
relevant movie or expanded episode card.

`docs/mockups/index.html` is the visual reference for the library grids, title pages and library
settings.

### [CT-5] Season selection

Kind: invariant · Anchor: `app/backend/internal/core/library/catalog_read.go`, `app/backend/internal/core/library/store.go#discoverSeasons`

- `Add` selects the requested seasons. When a scan or `MatchFolder` adds a series from an
  existing folder, select each regular season with at least one file matched while adding it.
  Later scans do not change selection.
- `Add` accepts any catalogued season, including one with no episodes or air dates yet. Only
  `RemoveSeason` deselects a retained season (`[CT-6]`). The season and its episode metadata
  stay in the catalog.
- On refresh, use the highest regular season number known before the refresh. If that season
  was selected, select any newly discovered regular season with a higher number, regardless
  of air date. Otherwise leave new seasons unselected. Do not select a newly discovered earlier
  season or season 0 automatically. Retained seasons keep their selection.
- An episode belongs to the selection of its season, including episodes discovered later and
  episodes with `aired_at = NULL`. An episode is Missing when its season is selected, its
  `aired_at <= now` and it has no file. An undated episode is never Missing.
- A season's availability, and a series' over its selected seasons, counts their aired episodes:
  Available when every one has a file, Partial when some do, Missing when none does, and Upcoming
  when none has aired. A series whose status is ended is Available instead of Upcoming. An
  Available season stays selected, so episodes that air later are wanted too.

### [CT-6] Season removal

Kind: invariant · Anchor: `app/backend/internal/core/library/remove_season.go`

```mermaid
sequenceDiagram
    participant UI as Series page
    participant L as Library (lock)
    participant D as Disk
    UI->>L: PreviewRemoveSeason
    L->>D: read file inventory
    L-->>UI: paths and preview token
    Note over UI: operator confirms
    UI->>L: RemoveSeason with token
    L->>D: rebuild the preview from disk and episode links
    alt different preview
        L-->>UI: FailedPrecondition, nothing changes
    else matching preview
        L->>L: deselect the season
        L->>D: attempt every previewed deletion
        L-->>UI: ok, or Internal if a deletion failed, without rollback
    end
```

- `PreviewRemoveSeason` takes the library lock and reads the current file inventory for a
  selected season. It lists the present videos linked to its episodes and their present
  sidecars, even when a linked video is absent. Include catalogued sidecars and discover
  unscanned sidecars using `docs/library/scan.spec.md` `[CT-3]`. The preview lists each absolute
  path once and indicates whether another season shares any listed video. The preview token
  binds the series, season, title folder and affected episode links, as well as each listed
  file's path, size and modification time (`docs/library/scan.spec.md` `[KD-3]`). An empty list
  still requires confirmation to deselect the season.
- `RemoveSeason` takes the same lock and rebuilds the preview before changing any state. A
  different preview returns `FailedPrecondition` without removing files or deselecting the
  season. Both calls return `NotFound` for an unknown series or season, `FailedPrecondition` for
  an unselected season, and `Internal` for an unreadable inventory, including an unavailable
  root under `docs/library/scan.spec.md` `[KD-4]`. Neither call follows a symlink out of the
  registered root or title folder. `RemoveSeason` deletes only previewed paths.
- With a matching preview, deselect the season and attempt every listed deletion. A video
  shared with another season is deleted once, along with its sidecars. Remove rows for the
  season's videos and sidecars confirmed absent, clearing all episode links to those videos.
  A retained episode with no file is Missing only if it meets `[CT-5]`. Keep the season and
  episode metadata. The deselected season stops being a target for automatic grabs and can be
  requested again.
- If a deletion fails, keep the season deselected and return `Internal` without rolling back
  successful deletions. Report `season_delete_failed` under `library.remove_season`, with scope
  `series/<id>` and one subject per failed path. Preserve failures for other paths in that scope.
  A complete scan of the title clears failure issues for paths it confirms absent and reports
  leftover sidecars without a video as `unexpected_file` (`docs/library/scan.spec.md`
  `[CT-3]`). Removing the title or its root clears the removal issue scope.

### [CT-7] Deployment

Kind: config · Anchor: `flake.nix`

`services.armadarr` in `flake.nix` gains `secrets.tmdbTokenFile`, `secrets.tvdbApiKeyFile` and the
optional `secrets.tvdbPinFile`. They map to the provider `_FILE` variables in
`docs/library/metadata.spec.md` `[CT-2]`.

The deployment gives the service user write access to the media folders, for example through
`users.users.armadarr.extraGroups`, as plex-nix does for Radarr.
The NixOS service and development shell provide `ffprobe` on `PATH` through `flake.nix`.
Other deployments provide it on `PATH` themselves. The server fails to start without it.

### [CT-8] Library store

Kind: boundary · Anchor: `app/backend/internal/core/library/store.go#Store`

Only `app/backend/internal/core/library` imports the generated queries. Its `store.go` owns
`Store` over the existing `pgxpool.Pool` and uses `queries.WithTx(tx)` when a catalog change
spans rows. Callers outside the package receive domain values, never sqlc rows.

Add this entry to the existing `sql` list in `sqlc.yaml`:

```yaml
- engine: postgresql
  schema: app/backend/internal/database/migrations
  queries: app/backend/internal/core/library/queries.sql
  gen:
    go:
      package: sqlc
      out: app/backend/internal/core/library/internal/sqlc
      sql_package: pgx/v5
      emit_pointers_for_null_types: true
      omit_unused_structs: true
```

`store.go` reads and writes `[CT-2]` through the existing settings domain:

```go
var addDefaultsKey = settings.JSON[AddDefaults]("library.add_defaults")
```

### [CT-9] Startup and job registration

Kind: boundary · Anchor: `app/backend/cmd/armadarr/main.go#runWithGuide`, `app/backend/internal/core/library/catalog.go#RegisterJobs`

`app/backend/cmd/armadarr/main.go` wires the library into the existing `runWithGuide` startup:

```text
config.Load → provider credentials and endpoints
exec.LookPath("ffprobe") → required executable path
open PostgreSQL pool and apply pending migrations
construct the library store, provider adapters and ffprobe adapter
construct one Library with those dependencies and the season-removal issue reporter
register library.scan and library.refresh with the existing task manager
register both library RPCs on the private surface
start the existing task manager and HTTP listeners
```

The reporter comes from `taskStore.Reporter("library.remove_season")`. `catalog.go` retains the
job handles to request scans and clear scopes when titles or roots are removed:

```go
func (l *Library) RegisterJobs(manager *tasks.Manager) {
	l.scanJob = manager.Register(tasks.Job{
		Name: "library.scan", Schedule: "0 3,15 * * *", Run: l.scan,
	})
	l.refreshJob = manager.Register(tasks.Job{
		Name: "library.refresh", Schedule: "0 4 * * *", Run: l.refresh,
	})
}
```

The library does not start its own worker or force a scan during startup. Generate the wire
bindings from `library.proto` with `just generate` and the repository queries with
`sqlc generate` from the repository root.

### [CT-10] Title languages

Kind: config · Anchor: `app/backend/internal/core/library/languages.go`, `app/backend/internal/database/migrations/00008_languages.sql`

```json
{ "native": "fr", "foreign": "en" }
```

This is the `library.languages` setting (`docs/database_schema.spec.md` `[CT-3]`). An absent
setting reads as `{"native": "en", "foreign": "en"}`, which keeps the metadata Armadarr stored
before the setting existed. `native` and `foreign` may be equal.

| Concern   | Native title (effective original language = `native`)                              | Foreign title                                                             | Owner                                      |
| --------- | ---------------------------------------------------------------------------------- | ------------------------------------------------------------------------- | ------------------------------------------ |
| Audio     | the original language                                                              | the original language                                                     | `docs/grabbing.spec.md` `[KD-4]`           |
| Subtitles | a forced subtitle in `native`, wanted until the file is 7 days old, never an issue | ~~a full subtitle in `foreign`~~ full subtitles in `foreign` and `native` | `docs/database_schema.spec.md` `[KD-17.1]` |
| Metadata  | in `native`                                                                        | in `foreign`                                                              | `docs/library/metadata.spec.md` `[KD-3.2]` |

Both values are metadata languages, the codes the providers are asked in:

| Code | TMDB `language` | TVDB language |
| ---- | --------------- | ------------- |
| `en` | `en-US`         | `eng`         |
| `fr` | `fr-FR`         | `fra`         |
| `de` | `de-DE`         | `deu`         |
| `es` | `es-ES`         | `spa`         |
| `it` | `it-IT`         | `ita`         |
| `nl` | `nl-NL`         | `nld`         |
| `pt` | `pt-PT`         | `por`         |
| `ja` | `ja-JP`         | `jpn`         |
| `ko` | `ko-KR`         | `kor`         |
| `zh` | `zh-CN`         | `zho`         |

```go
// app/backend/internal/core/library/languages.go
type Languages struct {
	Native  string `json:"native"`
	Foreign string `json:"foreign"`
}

// MetadataLanguage returns the language a title of originalLanguage is described in.
func (l Languages) MetadataLanguage(originalLanguage string) string

// MetadataLanguages returns the codes Languages accepts, in display order.
func MetadataLanguages() []string

func (l *Library) Languages(ctx context.Context) (Languages, error)
func (l *Library) UpdateLanguages(ctx context.Context, languages Languages) error
```

The effective original language is `COALESCE(original_language_override, original_language)`
(`[KD-9.1]`). `library.Title.OriginalLanguage` carries it.
`library.Title.TMDBOriginalLanguage` and `library.Title.OriginalLanguageOverride` carry the two
stored values, the override empty when unset. The `Movie` and `Series` messages carry the same
three fields. `UpdateMovie` and `UpdateSeries` replace the override, an empty value clearing it.
When the effective original language changed, they request a `library.refresh` run, which
refreshes the title if its metadata language no longer follows the rule.

Other domains, such as subtitles and grabbing, read the setting through `Library.Languages`.
`UpdateLanguages` stores the setting under the library lock. When the value changed, it requests
a `library.refresh` run, which refreshes every title whose metadata language no longer follows
the rule (`docs/library/metadata.spec.md` `[CT-3.1]`).

## Acceptance

- `[VC-1]` `Add` for the stub's `Mission: Impossible` (1996, `tmdb-954`) creates
  `Mission Impossible (1996) {tmdb-954}` and the movie. Adding it again returns the same id and
  changes nothing. `Add` for the stub's series `Law & Order: Special Victims Unit` (1999, TVDB
  `75692`) with season 1 creates `Law and Order Special Victims Unit (1999) {tvdb-75692}` and
  selects only season 1. A second `Add` with season 2 selects season 2 and keeps season 1. — demonstrates `[SO-1.1]`
- `[VC-2]` `DeleteTitle` with the shown path removes the folder and the movie, and the next scan
  does not add it again. With another path, it returns `FailedPrecondition` and the folder stays.
  For a title folder that is a symbolic link to a directory outside the root folder, it removes
  the link and leaves the directory's files. For a title confirmed absent from an available root,
  it removes the title. — demonstrates `[SO-1.1]`
- ~~`[VC-3]` Client stories render over a router transport built from the generated services. The
  Movies grid shows the All and Missing counts from the stub. Missing lists only the missing
  movie. The delete confirmation shows the path and sends it in `DeleteTitle`. A series page
  marks wanted seasons, and Request more with a season with no air date picked sends a request
  for that season only. Library settings lists root folders and sends `DeleteRootFolder` after a
  confirmation naming the title count. On Issues, Match folder for `Life of Pi (2012) {tmdb-999999}`
  searches for `Life of Pi` in `2012`, preselects the first result, and sends `MatchFolder` with
  the root id, folder name, selected TMDB id and quality profile when confirmed.~~
- `[VC-3.1]` Client stories render over a router transport built from the generated services.
  The Movies grid shows the All and Missing counts from the stub. Missing lists only the missing
  movie. The delete confirmation shows the path and sends it in `DeleteTitle`. A series page marks
  wanted seasons. Library settings lists root folders and sends `DeleteRootFolder` after a
  confirmation naming the title count. On Issues, Match folder for `Life of Pi (2012) {tmdb-999999}`
  searches for `Life of Pi` in `2012`, preselects the first result, and sends `MatchFolder` with
  the root id, folder name, selected TMDB id and quality profile when confirmed. — demonstrates
  `[SO-2]`, `[SO-3.1]`
- `[VC-4]` Given series A and B with seasons 1 and 2 and no missing episodes, `Add` selects
  season 2 on A and season 1 on B. Refresh with a new season 3 that has no episodes and an undated episode
  in season 2 of both series. Both stay Available. Both list season 3, but only A has it
  selected. When the stub dates the new season 2 episodes in the past, only A is Partial.
  `Add` selects the empty season 3 on B, which is Upcoming. When the stub adds an aired episode to
  that season, B is Partial without another selection, and a series C whose only selected season
  has aired episodes and no file is Missing. — demonstrates `[SO-3.1]`
- `[VC-5]` Given two selected seasons with aired episodes sharing one video, add a matching
  sidecar after the last scan. The Remove confirmation lists the video once, includes the new
  sidecar, and warns that another season shares the video. Change the video's size at the same
  path before confirming. `RemoveSeason` rejects that
  preview without deleting anything or deselecting the season. After a new preview and
  confirmation, both files are gone, only the removed season is deselected, and the episode in
  the other season is Missing. A subsequent `Add` can select the removed season again. — demonstrates `[SO-3.1]`
- `[VC-6]` Given a selected season with a video and a sidecar, let deletion remove the video but
  fail for the sidecar. The season stays deselected, all links to the removed video are cleared,
  and `season_delete_failed` names the sidecar path. The next scan reports it as `unexpected_file`.
  Removing the sidecar and rescanning clears both issues. — demonstrates `[SO-3.1]`
- `[VC-7]` A registered root with a catalogued title becomes empty. `DeleteTitle` with the stored
  path fails and leaves the title and its file row. `Add` for another title leaves the root empty
  and adds no row. — demonstrates `[SO-1.1]`
- `[VC-8]` Given a scanned movie root with `poster.jpg` in a title folder, `notes.txt` at the root
  and a title folder holding two videos, `DeleteIssueFile` on the first two issues removes both
  files and their issues and keeps an unrelated dismissal. On the folder's `ambiguous` issue, on
  an `unexpected_file` issue naming the catalogued video or a file outside the root, and on an
  issue of another source, it returns `FailedPrecondition` and nothing is deleted. Given a series
  file reported `ambiguous`, it removes that file and the other keeps its episode. On Issues,
  Delete file is offered on both file issues but not on the folder, and sends the issue id only
  after a confirmation naming the path. — demonstrates `[SO-4]`
- `[VC-9]` Through the generated client, `GetLanguages` on an empty database returns `en` and `en`
  and offers `fr`. `UpdateLanguages` with `sv` returns `InvalidArgument`. With `fr` and `en`, it
  stores the setting, and `GetLanguages` returns it. In the library, a changed value runs
  `library.refresh`, and saving the same value again leaves the job idle. In a client story,
  Library settings shows French and English, and choosing German as the native language sends
  `UpdateLanguages` with `de` and `en`. — demonstrates `[SO-5]`
- `[VC-10]` With the setting `fr` and `en`, a movie whose TMDB `original_language` is `fr` is a
  native title. `UpdateMovie` with the override `es` makes `GetMovie` return `es` as the original
  language, `fr` as TMDB's and `es` as the override, and runs `library.refresh`, which stores the
  metadata in `en` after asking TMDB once, in `en-US`. Transcoding discovery reports `es` as the
  original language of the movie's file. A refresh where TMDB answers `it` keeps the override and
  the effective `es`, and stores `it` as TMDB's. Saving the same override again leaves
  `library.refresh` idle. `UpdateMovie` with `xx` returns `InvalidArgument` and keeps `es`.
  `UpdateMovie` with an empty override returns the effective language to TMDB's. `UpdateSeries`
  stores and validates the override the same way, and the grabbing catalog reads it. In a client
  story, the follow TMDB option names TMDB's language, and choosing Spanish on a movie page sends
  `UpdateMovie` with `es` and shows Spanish in the header. — demonstrates `[SO-6]`

- `[VC-11]` A pending file with one embedded track and no sidecar shows “Waiting for transcoding”
  and the embedded row, but neither “No subtitles.” nor Search. A decided file without tracks
  or missing wants shows the usual “No subtitles.” message. `GetMovie` returns `transcode_pending = true` on a
  scan insert and `false` after discovery decides it. — demonstrates `[SO-7]`

## Caveats

- `[C-1]` This spec depends on `docs/tasks.spec.md`, for the task manager and `issues`, on
  `docs/profiles.spec.md`, for the `settings` domain, the `quality_profiles` table and its first
  synced profiles, and on `docs/release_parsing.spec.md`, for `clean_title`, quality, release
  group, edition, and `MatchEpisodes`, which maps a series file to its episodes. All three land
  first.
- `[C-2]` During the parallel run, a title added from a request gets a folder that Radarr and
  Sonarr ignore, and removing a title deletes files those apps still track. Adding and removing
  titles is for after cutover. Scanning is safe before.
- `[C-3]` Posters load from `image.tmdb.org` directly, so the browser contacts TMDB.
- `[C-4]` Season selection is inferred from files, not migrated from Sonarr's monitoring. A
  continuing series whose latest season has no file starts with that season unselected, so
  `[CT-5]` does not select later seasons until the operator requests it.
- `[C-5]` `Add` names a native title's folder from its native title (`[KD-3]`), as Radarr does
  with its `Original` movie info language. Existing folders keep their names, because the scan
  resolves folders by their id token.
- `[C-6]` The shared-video warning in `[CT-6]` and the fixture in `[VC-5]` protect existing
  links from older scans. They do not authorize new shared links (`docs/library/scan.spec.md`
  `[CT-1.1]`).
