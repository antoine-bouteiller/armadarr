---
title: Library Scan and Reconciliation
status: amended
author: Antoine Bouteiller
date: 2026-12-08
module:
  - app/backend/internal/core/library
  - app/backend/internal/integrations/ffprobe
related:
  - docs/library/library.spec.md
  - docs/library/catalog.spec.md
  - docs/library/metadata.spec.md
  - docs/tasks.spec.md
  - docs/release_parsing.spec.md
  - docs/importing.spec.md
---

## Why

The scan rebuilds the catalog from disk and keeps it current without changing media folders.
Its inventory stops at the depth limit.

## Design

Resolve titles with the provider clients before reconciling files. The scan uses the catalog
lock and follows the disk-safety intent of `docs/library/library.spec.md` `[PI-1]`, `[PI-2]`.

| Decision                        | Choice                                                                                                                                                                                                                                                                                                                                                                                                                                                                  | Rationale                                                                                                                                                                                                                                                   |
| ------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `[KD-1]` Title identity on disk | A direct subfolder of a root folder is a title's folder when its path is that title's `path`. Otherwise its name must contain exactly one supported id token in braces or square brackets. Either root kind accepts `tmdb-N`, `tvdb-N` or `imdb-ttN`, including the aliases `tmdbid-N`, `tvdbid-N` and `imdbid-ttN`. `N` is a decimal number. The token must resolve to exactly one title of the root folder's `media_kind` (`docs/library/metadata.spec.md` `[CT-1]`). | Radarr, Sonarr and TRaSH's folder formats carry these tokens. Matching by path keeps a folder the operator matched by hand without renaming it.                                                                                                             |
| `[KD-2]` Auto-add               | Every scan adds a folder whose token resolves, with the add defaults (`docs/library/catalog.spec.md` `[CT-2]`). A folder without exactly one resolvable token is reported `unmatched_folder` and shown on Issues, where the operator picks its title from a TMDB search without moving or renaming the folder (`docs/library/catalog.spec.md` `[CT-4.1]`).                                                                                                              | Adding a root folder migrates every folder named with an id. A title search can pick the wrong title, such as a remake, so a folder without an id waits for the operator (`docs/library/library.spec.md` `[PI-2]`).                                         |
| `[KD-3]` File identity          | A video file is identified by path, size and modification time. A change to size or modification time at the same path replaces the `media_files` row, which drops its derived state.                                                                                                                                                                                                                                                                                   | `docs/database_schema.spec.md` `[G-4]`. A feature that rewrites a file in place, such as transcoding, updates the row's size and time in the same step, so its state survives.                                                                              |
| `[KD-4]` Scan safety            | Skip a missing or unreadable root folder. Skip an empty root if it still has catalogued titles. A title whose folder is confirmed absent keeps its row and loses its files. If any required file or subfolder cannot be read or inspected, keep that title's file rows and associations unchanged.                                                                                                                                                                      | An unmounted disk or an incomplete listing must not drop file state.                                                                                                                                                                                        |
| `[KD-5]` Moved folder           | Update the title's path only when a successful listing of its available old root confirms the old folder is absent. Otherwise keep the old path and report the candidate as `duplicate`.                                                                                                                                                                                                                                                                                | A renamed folder keeps the title's id, settings and history. A second copy cannot take over while the original root is unavailable.                                                                                                                         |
| ~~`[KD-6]` Scan schedule~~      | ~~The scan of every root folder is the job `library.scan` of the task manager (`docs/tasks.spec.md` `[CT-1]`), with `Every` 12 h. `RunTask`, adding a root folder and `MatchFolder` request a run. The scan calls TMDB and TVDB only when resolving a token to add a title, and never searches by title.~~                                                                                                                                                              | ~~Radarr and Sonarr still import during the parallel run. The import spec emits files directly after cutover. A restart does not force a scan (`[C-4]`).~~                                                                                                  |
| `[KD-6.1]` Scan schedule        | The scan of every root folder is the job `library.scan` of the task manager (`docs/tasks.spec.md` `[CT-1.1]`), on the schedule `0 3,15 * * *`, at 03:00 and 15:00. `RunTask`, adding a root folder and `MatchFolder` request a run. The scan calls TMDB and TVDB only when resolving a token to add a title, and never searches by title.                                                                                                                               | Radarr and Sonarr still import during the parallel run. The import spec emits files directly after cutover. A restart does not force a scan (`[C-4]`). The 03:00 scan comes before the 04:00 metadata refresh (`docs/library/metadata.spec.md` `[KD-1.1]`). |
| `[KD-7]` Scan issues            | A scan reports issues under `library.scan` with the path as subject and the `[CT-1]` reason. It reconciles `<id>` for each registered root's availability and `<id>/titles` only for an available root. If a title's file inventory is incomplete, carry previous descendant issues into that reconciliation and report `folder_unreadable` at the title path. Root removal clears both scopes through the job's handle (`docs/tasks.spec.md` `[KD-8]`).                | A failed read must not clear issues or their dismissals. Normal absence from an otherwise readable title folder belongs to Missing, not Issues.                                                                                                             |

## Outcome

- ~~`[SO-1]` A scan catalogs folders with accepted IDs and reconciles their episode files. The operator can match an unresolved folder without moving or renaming it.~~
- `[SO-1.1]` A scan catalogs folders with accepted IDs and attaches each series video to one
  episode or none. The operator can match an unresolved folder without moving or renaming it.
  — demonstrated by `[VC-1]`, `[VC-4.1]`, `[VC-8]`, `[VC-9]`
- `[SO-2]` Reconciliation preserves state on incomplete reads, keeps unchanged eligible file links,
  and handles changed files and folder moves. It stays within the memory budget. — demonstrated
  by `[VC-2]`, `[VC-3]`, `[VC-5]`, `[VC-6]`, `[VC-7]`
- `[SO-3]` The scan stores probe snapshots and sidecars and reports unexpected files within its
  inventory. — demonstrated by `docs/library/library.spec.md` `[VC-4]`, `[VC-5]`

## Contracts

### [CT-1] Scan

Kind: invariant · Anchor: `app/backend/internal/core/library/scan.go#scan`

`app/backend/internal/core/library/scan.go` implements the registered job and the one-folder
reconciliation used by `MatchFolder` (`[CT-5]`). Both use the catalog store. The job uses the
existing `tasks.Report` to publish issues to the scan scopes in `[KD-7]`.

```go
func (l *Library) scan(ctx context.Context, report *tasks.Report) error
```

A scan lists every available root folder before processing any title folder. The file inventory
includes files directly in the root, files directly in each resolved title folder, and files
one folder down in a resolved series folder, except in Plex extras. The scan does not descend
into movie subfolders or beyond one subfolder in a series folder. It does not report files
outside that inventory.

A video file has one of the extensions `.mkv .mp4 .m4v .avi .mov .ts .wmv .webm`, compared
case-insensitively. Visit title folders in lexicographic order of absolute path. A title's
existing catalogued folder takes precedence over a new candidate.

| Folder or file                                                                                                                                          | Outcome                                                                                                                                                                         |
| ------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| folder whose path is a catalogued title's path                                                                                                          | files reconciled                                                                                                                                                                |
| folder without exactly one supported id token (`[KD-1]`)                                                                                                | reported `unmatched_folder`, skipped                                                                                                                                            |
| token that resolves to zero or several titles of the root's media kind                                                                                  | reported `unmatched_folder`, skipped                                                                                                                                            |
| other folder whose token resolves to a title not in the catalog                                                                                         | title fetched and added, then files reconciled                                                                                                                                  |
| other folder whose token resolves to a catalogued title whose folder is confirmed absent                                                                | title path updated (`[KD-5]`), then files reconciled                                                                                                                            |
| other folder whose token resolves to a catalogued title whose folder exists or cannot be confirmed absent                                               | reported `duplicate`, skipped                                                                                                                                                   |
| folder resolves to a series whose TVDB ID already belongs to another series                                                                             | reported `tvdb_id_duplicate` with `tvdbId`, skipped                                                                                                                             |
| root folder skipped under `[KD-4]`                                                                                                                      | reported `root_folder_unreadable` with `error` or `root_folder_empty` without params                                                                                            |
| folder of a known title confirmed absent after resolving moves into other folders                                                                       | report `title_folder_missing`, keep the title, remove its files                                                                                                                 |
| title folder whose publication recovery is blocked                                                                                                      | reported `publication_recovery_blocked` with `error`                                                                                                                            |
| title folder whose required file inventory is incomplete                                                                                                | reported `folder_unreadable`, file rows and associations unchanged                                                                                                              |
| catalogued file whose probe fails (`[CT-2]`)                                                                                                            | report `probe_failed`, keep the file row and its associations                                                                                                                   |
| TVDB answers 404 for the series                                                                                                                         | reported `tvdb_not_found`, skipped                                                                                                                                              |
| TMDB `original_language` outside `language`                                                                                                             | reported `unsupported_language`, skipped                                                                                                                                        |
| TMDB or TVDB fails otherwise                                                                                                                            | reported `metadata_unavailable`, skipped                                                                                                                                        |
| series whose TMDB record has no TVDB id                                                                                                                 | reported `no_tvdb_id`, skipped                                                                                                                                                  |
| no quality profile for the media kind                                                                                                                   | reported `no_quality_profile`, skipped                                                                                                                                          |
| movie folder: video files directly inside                                                                                                               | none: no file. One: that file, with metadata from `ParseMovie` on its basename. Several: reported `ambiguous`, row unchanged                                                    |
| series folder: video files inside it or one level down                                                                                                  | new and changed files, and files that did not match on the previous scan, are parsed with `ParseEpisodePath` and attached with `MatchEpisodes` (`docs/release_parsing.spec.md`) |
| series file that does not identify exactly one catalog episode (`[CT-1.1]`)                                                                             | reported `unmatched_file`, no file row                                                                                                                                          |
| file whose parse lists a pattern in `TimedOut` (`docs/release_parsing.spec.md` `[KD-8]`)                                                                | reported `parse_timeout`, rows unchanged                                                                                                                                        |
| series file naming an episode another file already holds                                                                                                | reported `ambiguous`, no file row                                                                                                                                               |
| subtitle file named after a catalogued video in its folder                                                                                              | recorded in `subtitle_files` (`[CT-3]`)                                                                                                                                         |
| any other file the catalog does not account for (`[CT-3]`)                                                                                              | reported `unexpected_file`                                                                                                                                                      |
| subfolder named as a Plex extra (`Extras`, `Featurettes`, `Behind The Scenes`, `Deleted Scenes`, `Interviews`, `Scenes`, `Shorts`, `Trailers`, `Other`) | ignored                                                                                                                                                                         |

- Reconciling inserts a row for a new file, replaces the row of a file whose size or modification
  time changed (`[KD-3]`), and deletes the row of a file confirmed absent.
- For a series, preserve unchanged single-episode files and their links before matching other
  files in lexicographic path order (`[CT-1.1]`).
- A series file without a row is parsed again on every scan and is not probed.
- Retry metadata lookups for folders with a token that the scan has not catalogued, including
  tokens that previously did not resolve. A folder without a token causes no metadata call. For
  unchanged, already catalogued titles, the scan makes no metadata calls. If files, probe results and issues are unchanged, it changes no catalog or issue rows. The task
  manager still records the run.
- Report and reconcile issues as in `[KD-7]`.

### [CT-1.1] Series file eligibility

Kind: invariant · Anchor: null

~~`[CT-1]` One file naming several episodes was one row if every episode was free.~~

Apply the single-target rule of `docs/importing.spec.md` `[CT-1]` to each video, not to the
folder or release. `MatchEpisodes` still resolves ranges for other callers.

```text
incomplete inventory or parse timeout → preserve existing state under [CT-1]
multiple episode numbers, multiple absolutes, or episodes across seasons → unmatched_file
MatchEpisodes fails or returns other than one ID → unmatched_file
that episode is already claimed → ambiguous
otherwise → attach the video to that episode alone
```

Never reserve a subset of a rejected file's episodes, probe it or attach its sidecars. A shared
row from an older scan is not an unchanged single-episode file. Re-evaluate it on a complete
scan even if size and mtime match. Retire a rejected row and its links, never its disk files.

### [CT-2] Media probe snapshot

Kind: invariant · Anchor: `app/backend/internal/integrations/ffprobe/probe.go`, `app/backend/internal/core/library/scan_probe.go`

`app/backend/internal/integrations/ffprobe/probe.go` runs the executable resolved at startup
and parses its output. The library owns when to probe, whether the file still matches, and
whether the result can be saved. `media_files.media_info` stores only the normalized snapshot,
not the full `ffprobe` response. For example:

```json
{
  "container": "matroska,webm",
  "tracks": [
    {
      "index": 0,
      "kind": "video",
      "codec": "hevc",
      "profile": "Main 10",
      "width": 3840,
      "height": 2160,
      "bit_depth": 10,
      "color_transfer": "smpte2084",
      "color_primaries": "bt2020",
      "dolby_vision_profile": 8,
      "hdr10_plus": true
    },
    {
      "index": 1,
      "kind": "audio",
      "codec": "truehd",
      "profile": "Dolby TrueHD + Dolby Atmos",
      "language": "jpn",
      "channels": 8,
      "channel_layout": "7.1",
      "default": true
    },
    { "index": 2, "kind": "subtitle", "codec": "subrip", "language": "eng", "forced": true }
  ]
}
```

- Use `format_name` for `container`. Keep video, audio and embedded subtitle streams in stream
  index order. Keep their codec, profile, language tag and title where present. Keep a video
  track's dimensions, bit depth, color transfer and primaries, Dolby Vision profile, and the
  `hdr10_plus` and `stereo_3d` flags when true. Keep an audio track's channel count and layout.
  Keep the `default`, `forced` and `hearing_impaired` flags when true. A missing language is
  unknown, not English. The probe does not replace the quality parsed from the filename.
- Bit depth comes from `bits_per_raw_sample`, else the pixel format. HDR10+ comes from the side
  data of the first video frame. These fields feed the import spec's naming tokens (`docs/library/library.spec.md` `[NG-1]`).
  Those tokens include `MediaInfo VideoDynamicRangeType`, `VideoBitDepth`, `3D` and the audio
  codec with its Atmos or DTS-HD variant.
- Probe new or replaced files and retry present files still missing a snapshot on the next
  scan. Skip unchanged files with a snapshot. Run one probe at a time, with a 30 s timeout per
  file, at most 1 MiB of output and only the `file` protocol. Do not hold the library lock while probing. Store
  the result only if the row and the file identity from `[KD-3]` still match. Open the file inside
  the registered root and pass that open file to the probe rather than reopening its path.
- A failed probe leaves `media_info` null and reports `probe_failed` for that path. A succeeding
  probe clears the issue. A readable video without a snapshot still counts as present.
- `GetMovie` and `GetSeries` return the optional snapshot as typed fields on each file. The UI
  shows the track list or “Track information unavailable”. RPCs and page views never run
  `ffprobe`.
- Future import and transcoding writers populate the snapshot for the bytes they publish. If a
  transcode rewrites a file in place, replace or clear the old snapshot with the size and
  modification time update rather than exposing tracks from before the rewrite.

### [CT-3] Subtitle files and unexpected files

Kind: invariant · Anchor: `app/backend/internal/core/library/scan_fs.go#parseSidecar`, `app/backend/internal/core/library/scan_store.go#reconcileScanSidecars`

```text
Movie (2020) {tmdb-1}.mkv
Movie (2020) {tmdb-1}.fr.forced.srt   → fr, forced
Movie (2020) {tmdb-1}.en.sdh.srt      → en, hearing impaired
Movie (2020) {tmdb-1}.srt             → unexpected_file: no language
poster.jpg                            → unexpected_file
```

- A subtitle file has one of the extensions `.srt .ass .ssa .vtt .sup`, compared
  case-insensitively. It belongs to the video in the same folder whose name without extension,
  followed by a dot, starts its name. The tokens between that prefix and the extension hold
  exactly one language and any of the flags `forced`, `sdh`, `hi`, `cc` and `default`, in any
  order. The language is an ISO 639-1 code, an ISO 639-2 code, or either with a region such as
  `pt-BR`, mapped to `language`. `sdh`, `hi` and `cc` mean hearing impaired. With no other
  language token, `hi` means Hindi. `default` is accepted in names but is not stored.
- The scan inserts new sidecars as `external`. Compare device, inode, size and microsecond mtime
  (`docs/subtitles/subtitles.spec.md` `[CT-1]`). On a missing identity or any difference, store all
  four fields, clear the verdict and provider identity, and change a provider origin to `external`.
  Frozen rows stay unchanged. Delete a confirmed absent file's row whatever its origin. Replacing a video's row (`[KD-3]`) drops its subtitle rows, and the same
  scan records the subtitle files still present as `external`. An incomplete inventory (`[KD-4]`)
  leaves the title's subtitle rows unchanged.
- The scan reports `unexpected_file`, with the path as subject, for files in the inventory
  defined by `[CT-1]` that the catalog does not account for. These include sidecars that match no
  catalogued video or whose tokens do not parse, other non-video files, and any file directly in a
  root folder. It ignores names starting with `.`, `Thumbs.db` and `desktop.ini`. Video files in
  title folders keep the reasons of `[CT-1]`.
- `GetMovie` and `GetSeries` return each file's subtitle files with path, language, flags and
  origin. Title pages list them with the file's tracks (`docs/library/catalog.spec.md` `[CT-4.2]`).

~~`[CT-4]` Scan inserts did not record whether transcoding was pending.~~

### [CT-4.1] Scanned file columns

Kind: schema · Anchor: `app/backend/internal/core/library/scan_store.go#reconcileScanFiles`

| Column                                                                | Value on scan                                                                                                                                      |
| --------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------- |
| `media_files.quality`, `quality_revision`, `release_group`, `edition` | the release parser's result. If `ParseMovie` returns no match and did not time out, use `Unknown`, revision `1`, and `NULL` for group and edition. |
| `media_files.scene_name`                                              | `NULL`: a scanned file has no known release name                                                                                                   |
| `media_files.transcode_pending`                                       | `true` by default on insert (`docs/database_schema.spec.md` `[CT-5.1]`); probing does not change it                                                |
| `media_files.media_info`                                              | the probe snapshot in `[CT-2]`; `NULL` until a probe succeeds                                                                                      |

### [CT-5] Match an existing folder

Kind: boundary · Anchor: `app/backend/internal/core/library/scan.go#MatchFolder`

`MatchFolder` takes a folder directly inside a registered root. Under the library lock, it
rechecks the folder, then adds the title at that path or updates the path of a catalogued title
whose old folder is confirmed absent (`[KD-5]`). A manual match uses the selected TMDB title's
TVDB link, not an unverified folder token. It does not move or rename anything on disk.
It reconciles the folder's files as a scan does, then requests a `library.scan` run.

## Acceptance

Scan criteria use a successful probe stub unless they exercise a probe failure.

- `[VC-1]` Given a temporary movie root folder, movie quality profiles `B` and `A`, add defaults
  naming a deleted profile id, and a TMDB stub, scan the folders below. Every added movie gets
  profile `A`. Add `Copy {tmdb-87827}` only after the first scan has catalogued Life of Pi. A
  repeat scan with the same folders and responses calls TMDB only for `Gone` and changes no
  catalog or issue rows. When the stub starts returning metadata for `Gone` and `Notes` is
  removed, the scan adds the missing movie and clears both issues. — demonstrates `[SO-1.1]`

  | Folder                                                                          | Result                                                                                  |
  | ------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------- |
  | `Life of Pi (2012) {tmdb-87827}` with one file                                  | movie with the stub's title and `original_language` `hi`, one file row                  |
  | `Notes`                                                                         | issue `unmatched_folder`                                                                |
  | `Copy {tmdb-87827}`                                                             | issue `duplicate`                                                                       |
  | `Two Files (2001) {tmdb-11}` with two `.mkv`                                    | movie with no file, issue `ambiguous`                                                   |
  | `Unlabelled {tmdb-12}` with file `0e895c37245186812cb08aab1529cf8ee389dd05.mkv` | movie with one file of quality `Unknown`, revision `1`, and no release group or edition |
  | `Gone {tmdb-999999}`, stub answers 404                                          | issue `unmatched_folder`, no movie                                                      |

- `[VC-2]` Given a scanned movie whose file has a sidecar of origin `provider`: a rescan after
  changing the file's size gives the file a new row id and the sidecar origin `external`. Rescanning without a change
  keeps the row id. Deleting the file and rescanning removes its row. Renaming the folder keeps
  the movie's id with the new path. — demonstrates `[SO-2]`
- `[VC-3]` Given three catalogued movies in a root folder, scan after emptying the root and
  again after removing it. Both scans preserve the catalog rows and a dismissed `unmatched_folder`
  issue and report `root_folder_unreadable` if the root cannot be read, or `root_folder_empty` if it is unexpectedly empty. While the old root is missing, a folder with
  the same TMDB id in a second root does not take over. Restoring the original folders clears
  the availability issue. — demonstrates `[SO-2]`
- ~~`[VC-4]` Episodes `102` and `103` shared a file row for `Show - S01E02E03.mkv`.~~
- `[VC-4.1]` Given a TMDB stub whose series links TVDB id `500` and lists one episode in season 1,
  a TVDB stub listing for `500` special S00E01 with id `100` and episodes S01E01 to S01E03 with
  ids `101` to `103`, and a series folder holding `Season 00/Show - S00E01.mkv`,
  `Season 01/Show - S01E02E03.mkv`, its `.de.srt` sidecar, `Season 01/Show - S09E01.mkv` and
  `Featurettes/Making Of.mkv`: both regular videos are `unmatched_file` without rows or probes.
  The sidecar is `unexpected_file`. The featurette is ignored. Only the special has a file and
  neither season is selected. On fresh discovery with separate E02 and E03 videos alongside
  them, each gets its own row and probe. Only season 1 is selected.
  The combined video stays `unmatched_file`, not `ambiguous`. Repeat with an unchanged legacy
  row linking both episodes to the combined video. A complete scan yields the same two distinct
  links and leaves all disk files intact. A second series
  folder whose TMDB record links no TVDB id is reported `no_tvdb_id`. An episode whose `aired` is
  `2026-01-05` has `aired_at` `2026-01-06T12:00:00Z`. — demonstrates `[SO-1.1]`
- `[VC-5]` `just memory` runs the child with a root folder of 2,000 movie folders with one file
  each and TMDB and probe stubs. It checks the memory budget after the first scan has catalogued
  all 2,000 files with probe data. — demonstrates `[SO-2]`
- `[VC-6]` Given a scanned series with a file and a dismissed issue under season 1, make the
  season directory unreadable while the root stays available. A scan preserves the file row,
  its episode links and the dismissed issue, and reports `folder_unreadable` at the title path.
  Restoring access clears the new issue. — demonstrates `[SO-2]`
- `[VC-7]` Given two new files `Show - S01E01-A.mkv` and `Show - S01E01-B.mkv`, the scan links A
  and reports B as `ambiguous`. Add `Show - S01E01-0.mkv`. The next scan leaves A linked and reports
  both other files as `ambiguous`. Delete A. The next scan links 0 and clears its issue. — demonstrates `[SO-2]`
- `[VC-8]` Given a series root with `A [tvdbid-500]`, `B [tmdbid-600]`, `C [imdbid-tt700]`
  and `D {tvdb-800}`, TMDB's `/find` maps TVDB `500` to one series whose external ids name TVDB
  `501`, IMDb `tt700` to one series, and TVDB `800` to two series. The scan adds A with TVDB id
  `500`, B with the TVDB id from TMDB's external ids, and C. It reports D as `unmatched_folder`.
  In a movie root, the scan adds `E {imdb-tt900}`. It looks up `F {tvdb-901}` but reports
  `unmatched_folder` because `/find` returns only a series. — demonstrates `[SO-1.1]`
- `[VC-9]` Given a movie root holding `Life of Pi (2012)` with one file, a scan reports
  `unmatched_folder` and calls no TMDB endpoint. `MatchFolder` with TMDB id `87827` adds the movie
  at that path without moving or renaming it and links its file. The next scan makes no TMDB call
  and clears the issue. After the folder is renamed `Life of Pi`, a scan reports
  `title_folder_missing` and `unmatched_folder`, and `MatchFolder` on the new folder keeps the
  movie's id with the new path.
  — demonstrates `[SO-1.1]`

## Caveats

- `[C-1]` Episodes follow TVDB aired order, which the files Sonarr named share. A file named with
  scene numbers that differ from TVDB's, mostly anime, is reported `unmatched_file` (`docs/library/library.spec.md` `[NG-8]`).
- `[C-2]` A file Radarr or Sonarr is still copying can be scanned half written. The next scan sees
  its final size and replaces the row.
- `[C-3]` A TMDB or TVDB outage during a scan turns every uncatalogued folder with a token into a
  `metadata_unavailable` issue, which the next scan clears once the provider answers.
- `[C-4]` A disk change made while the server is down waits for the next due scan, up to 12 h
  later, or for Scan now (`[KD-6]`).
- `[C-5]` A folder matched by hand carries no id, so the scan cannot follow its rename. The
  title reports `title_folder_missing` until the operator matches the renamed folder.
- `[C-6]` A library where Radarr or Sonarr wrote metadata files, such as `.nfo` and images,
  reports each of them as `unexpected_file` on the first scan. Deleting or dismissing them clears
  the list.
- `[C-7]` The scan compares saved modification times at PostgreSQL's microsecond resolution.
  It uses full filesystem precision when rechecking a probe's file or a season removal preview.
- `[C-8]` `[CT-1.1]` is not implemented. `TestScanSeriesMatchesAiredEpisodesSelectsRegularSeasonsAndLimitsDepth`
  still expects the shared row. Replace that expectation with `[VC-4.1]` when changing scan.
