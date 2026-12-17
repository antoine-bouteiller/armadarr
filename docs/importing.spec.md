---
title: Importing completed downloads
status: amended
author: Antoine Bouteiller
date: 2026-12-09
module:
  - app/backend/internal/core/importing
  - app/backend/internal/core/downloadclients
  - app/backend/internal/core/library
  - app/backend/internal/core/activity
  - app/backend/internal/integrations/qbittorrent
  - app/backend/internal/services/downloads
  - app/backend/internal/services/library
  - app/backend/internal/database/migrations
  - app/backend/cmd/armadarr
  - proto/armadarr/v1
  - app/frontend/src/features/downloads
  - app/frontend/src/features/library-settings
  - flake.nix
related:
  - docs/transcoding.spec.md
  - docs/download_clients.spec.md
  - docs/grabbing.spec.md
  - docs/release_parsing.spec.md
  - docs/library/scan.spec.md
  - docs/library/catalog.spec.md
  - docs/profiles.spec.md
  - docs/database_schema.spec.md
---

## Why

A completed torrent is not a library file. A grab records intended coverage, but a season pack can
omit episodes. Import must inspect the actual files and finish any required transcoding **before**
putting them in the library or recording them as imported.

- ~~`[G-1]` Import the movies and episodes actually present in a completed, library-linked download while the original continues seeding.~~
- `[G-1.1]` Import the movies and episodes actually present in a completed, library-linked download, then remove the download and its files once nothing in it awaits the operator.
- `[G-2]` Name imported files with the TRaSH naming scheme selected on the profiles screen.
- `[G-3]` As in Radarr and Sonarr, a file that cannot be imported becomes an issue. The operator resolves an unmatched file by assigning it to the linked movie or an episode.
- ~~`[NG-1]` Selecting releases, removing torrents and choosing streams belong to grabbing, download clients and transcoding respectively.~~
- `[NG-1.1]` Selecting releases, removing torrents other than a settled import (`[CT-8]`) and choosing streams belong to grabbing, download clients and transcoding respectively.
- `[NG-2]` Multi-episode files. A video naming more than one episode is reported, not imported. Multi-season packs of single-episode files are imported.

## Design

- `[PI-1]` The unit of publication is one video, for one movie or one episode, and its sidecars, not the torrent.
- `[KD-1]` The importer chooses the final names and requests publication. The library installs the files under its catalog lock. Transcoding prepares the media and never writes import history.
- `[KD-2]` Name files with the TRaSH template the operator selects on the profiles screen (`docs/profiles.spec.md` `[CT-6]`) and publish them in the selected hardlink or copy mode (`[CT-5]`). Title folders keep the name the library gave them on add. MediaInfo naming tokens describe the **output**; release quality, group and edition describe the release. The profiles spec owns the naming selection; this spec renders it.
- `[KD-3]` A file that cannot be imported waits as one issue, as in Radarr and Sonarr: an unmatched or ambiguous name until the operator assigns it (`[CT-6]`), a release that is not an upgrade, a multi-episode file, or a failed hardlink. Hardlink mode never falls back to copying.
- `[KD-4]` The pass that settles a download removes it from the client with its files (`[CT-8]`). There is no setting and no seeding after import. A download with any import issue stays, so the operator can still assign or retry its files. A download kept by a `multi_episode_file` or `not_an_upgrade` issue leaves only when the operator removes it.

## Outcome

- ~~`[SO-1]` A partial pack fills only the episodes its published files contain. A missing episode can be grabbed elsewhere while the pack keeps seeding. Replaying the completion does not import a file twice. — demonstrated by `[VC-1]`, `[VC-5]`~~
- `[SO-1.1]` A partial pack fills only the episodes its published files contain. A missing episode can be grabbed elsewhere. Replaying the completion does not import a file twice. — demonstrated by `[VC-1]`, `[VC-5]`
- ~~`[SO-2]` An import never exposes an unfinished transcode, damages a seeding source or displaces a playable file with a failed upgrade. — demonstrated by `[VC-2]`, `[VC-3]`, `[VC-4]`~~
- `[SO-2.1]` An import never exposes an unfinished transcode, modifies a source file or displaces a playable file with a failed upgrade. — demonstrated by `[VC-2.1]`, `[VC-3]`, `[VC-4]`
- `[SO-3]` Imported files carry the name the selected TRaSH template gives in Radarr or Sonarr. — demonstrated by `[VC-6]`
- `[SO-4]` A file Armadarr cannot import is one issue on the Issues screen. An unmatched file imports once the operator assigns it, a failed file only when the operator retries it, and a release that is not an upgrade replaces nothing. — demonstrated by `[VC-2.1]`, `[VC-7]`, `[VC-8]`
- `[SO-5]` Subtitle files the torrent ships beside a video arrive in the library under the video's new name, without displacing a subtitle extracted from the video. — demonstrated by `[VC-9]`
- `[SO-6]` A download whose import settled leaves the client with its files, and the library keeps its own. Its release is not blocklisted. A download with an open import issue stays in the client. — demonstrated by `[VC-10]`

## Contracts

### [CT-1] From a client item to candidate files

Kind: boundary · Anchor: `app/backend/internal/core/downloadclients/queue_files.go#Files`, `app/backend/internal/core/importing/inspect.go#inspectManifest`

Internal Go API (`downloadclients`), not a Downloads RPC:

```go
type ManifestFile struct {
	Name     string // relative to SavePath, including any torrent folder
	Size     int64
	Priority int
	Progress float64
}

type Manifest struct {
	SavePath string
	Files    []ManifestFile
}

func (q *Queue) Files(ctx context.Context, clientID int32, sessionID uuid.UUID, itemID string) (Manifest, error)

// Added to Session (docs/download_clients.spec.md [CT-2]); may run during Poll.
Files(ctx context.Context, id string) (Manifest, error)
```

```http
GET /api/v2/torrents/info?hashes=<itemID> HTTP/1.1
GET /api/v2/torrents/files?hash=<itemID> HTTP/1.1
```

```json
[
  {
    "name": "Show.S01/Show.S01E02.mkv",
    "size": 104857600,
    "priority": 1,
    "progress": 1
  }
]
```

`SavePath` is the `save_path` of the `info` response, read before the file list. `Item` does not carry it. `Files` reads `info` again after the file list and fails unless both responses return the item with the same `save_path` in a state `docs/download_clients.spec.md` `[CT-4.1]` maps to `Completed`, so a `moving` torrent or a move between the reads is retried. [qBittorrent 5.0](https://github.com/qbittorrent/qBittorrent/blob/release-5.0.0/src/webui/api/torrentscontroller.cpp) returns `[]` for a torrent without metadata and `404` for an unknown hash. Resolve `name` under `save_path`, **not** `content_path`. On NixOS both processes see the same absolute path.

```nix
services.armadarr.downloadRoot = "/srv/downloads"; # → ARMADARR_DOWNLOAD_ROOT
```

Only this absolute directory authorizes a read. `SavePath` must resolve inside it. Unset, no download is readable and every inspection retries.

```text
Queue.Subscribe → inspect initial snapshot and changes; on Resync, subscribe again
on reconnect    → reconsider completed items even without a status change
enqueue once per (client, session, item) if connected && Completed && link exists && !link.pending

inspect(item):                                      # outside the poller
  manifest := Queue.Files(client, expectedSession, item)
  if session changed, request failed, files empty, or any wanted file incomplete: retry; keep prior coverage
  for each listed video with priority > 0, excluding samples and extras:
    reject escaping or invalid names before matching or opening them
    episode parse names more than one episode or absolute number → multi_episode_file; never published or assigned
    assigned (see [CT-6]) → use the assignment instead of the name
    movie   → parser.ParseMovie(basename); its year, when known, must equal the link's movie year
    episode → parser.ParseEpisodePath(path) → parser.MatchEpisodes(seriesType, parsed, episodes of the link's series)
    parsed title, when present, under the title rule of docs/grabbing.spec.md [CT-2]:
      resolves to another catalog title only → unmatched_file
      resolves to the linked title and another → ambiguous
      resolves to no catalog title → the link's title
    no parse or a MatchEpisodes error, including a duplicate air date → unmatched_file
    open regular file beneath trusted root; reject symlinks and size mismatches
    if opening or validating fails → import_file_failed for an OS path error, otherwise import_failed; a safely matched episode stays held, never published
    on success remember (device, inode, size, mtime) of the open file
  publish only single-target matches
  subtitle files: each listed, complete file beside a published video, opened as above, whose name
    is that video's stem, a dot, then one language and flags under the scan's sidecar rule
    (docs/library/scan.spec.md [CT-3]); a matching wanted subtitle that is missing,
    unreadable or the wrong size holds its video for Retry. Unsafe or unrelated sidecars are skipped.
  conclusive pass (no unmatched or ambiguous video): inspected set := matched episodes
  inconclusive pass: inspected set := (stored set, else the prediction) ∪ matched episodes
```

The link admits the download; no `grabbed` row is required. Never use the predicted episode list to supply, expand or limit a file match (`docs/grabbing.spec.md` `[CT-6]`, `docs/release_parsing.spec.md` `[CT-2.2]`).

### [CT-2] Publication and import credit

Kind: boundary · Anchor: `app/backend/internal/core/importing/publish.go#publish`, `app/backend/internal/core/activity/import.go#RecordImport`

```text
importOne(file, target, linkGeneration):            # target: the link's movie or one episode
  op := journal.beginStaging()                       # [CT-4], before any scratch file
  result := prepare(file, op)                        # docs/transcoding.spec.md [CT-1]
  failed    → report once; keep source and previous release; clean up op; return
  unchanged → stageHardlinkOrCopy(file, library.media_management, op)  # hardlink failure → import_file_failed
  prepared  → use result.stagedMP4 and result.sidecars
  for each torrent sidecar ([CT-1]):
    full SubRip → strip hearing-impaired annotations before Shape
    Shape on presentation runtime (prepared MP4 or validated input)
      runtime error → preparation failure
      invalid → log and skip only the sidecar
    resolve normalized names ([C-11])
    changed bytes → write a new stage file, even in hardlink mode
    unchanged bytes → stageHardlinkOrCopy(file, library.media_management, op)

  names := renderWithin(titleFolder, profiles.Naming(), target, parsedRelease, result.snapshot)
  activity.Store.WithClient(client) && locked.Ready(session) && Queue.Session(client) == session, then catalog lock:
    recheck(linkGeneration, registeredRoot, title, sourceIdentity, replacementTarget)
    names inside the scan inventory, else import_failed
    if target is credited for (client, itemOrProvenAlias, linkGeneration): discardStages(op); return
    target's current file is not replaced by this release under docs/grabbing.spec.md [CT-3] step 3
      → not_an_upgrade; discardStages(op); return
    installPrepared(op, names)                       # [CT-4]: backups + fsync before install
    transaction(tx):
      fileID := library.replaceRelease(tx, names, finalStats, result.snapshot, result.sidecars)
      library.attachEpisode(tx, fileID, target)          # preserve other links on legacy shared rows only
      activity.recordImport(tx, linkGeneration, target, file) # credit and clear only this file's retryable failure
      journal.markCommitted(tx, op)
```

Lock order is client gate, then catalog lock, then the database transaction. No shipped path takes the catalog lock before the gate, and scan and recovery never wait for a gate. No path under the client gate calls a queue helper that reacquires it. Publication does not call the remote client. Settled cleanup uses the gated preflight in `[CT-8]`. `Queue.Session` reads under `q.mu` only; checking it under the gate rejects an old session that `Queue.stop` has removed but not yet cleared. A publication that passed the check finishes even if `Queue.stop` or `Queue.start` retires its session meanwhile: the stopped client's `Clear` and the new session's first poll both wait for the gate, so they observe the committed credit.

The scan inventory is what `inventoryTitle` in `app/backend/internal/core/library/scan_fs.go` reads: a movie video directly in its title folder, an episode video in the title folder or one subfolder that is neither dot-prefixed nor a Plex extras name, with a scan video extension. A name the scan would not inventory would be removed by the next scan while its credit stays. `activity.recordImport` writes one row under that gate; `$2` is the current queue key, `$4` is the matched episode ID or `NULL` for a movie, and `$5` is the matched movie or series ID. Require one returned row, otherwise roll back the publication.

```sql
INSERT INTO history (occurred_at, event, movie_id, series_id, episode_id, source_title, download_id, data)
SELECT now(), 'imported', l.movie_id, l.series_id, $4::integer, l.source_title, l.item_id,
       json_build_object('client_id', l.client_id)::text
FROM activity_links AS l
WHERE l.client_id = $1 AND l.item_id = $2 AND l.linked_at = $3 AND NOT l.pending
  AND ((l.movie_id = $5 AND $4::integer IS NULL)
       OR (l.series_id = $5 AND EXISTS (SELECT 1 FROM episodes AS e WHERE e.series_id = l.series_id AND e.id = $4)))
RETURNING id;
```

Render release quality and group from the parse, MediaInfo tokens from the **output** snapshot (DTS converted to AAC renders as AAC), and subtitle names from the final stem (`<stem>.de.forced.srt`). A torrent's subtitle file keeps its extension and gets origin `external`; an extracted one gets `extracted`.

```sql
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'downloads.import';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'transcode_failed';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'import_failed';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'import_file_failed';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'not_an_upgrade';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'multi_episode_file';
```

Import issues use a `Reporter` for `downloads.import`, scope `<client id>/<item id>` and subject the file name relative to `SavePath`. Reconcile the scope after each inspect-and-import pass over the item, and empty it once its link is gone. Full credit does not empty it: a `multi_episode_file` or `not_an_upgrade` issue stays until the download is removed. A pass skips a file with a current `transcode_failed`, `import_failed` or `import_file_failed` issue, and keeps that issue, until the operator retries it (`[CT-7]`).

| Reason               | Cause                                                                               | Resolution                            |
| -------------------- | ----------------------------------------------------------------------------------- | ------------------------------------- |
| `unmatched_file`     | name parses to nothing in the linked title                                          | assign the file (`[CT-6]`)            |
| `ambiguous`          | name matches several movies or episode sets                                         | assign the file (`[CT-6]`)            |
| `multi_episode_file` | name covers more than one episode                                                   | remove the download                   |
| `not_an_upgrade`     | the target's current file outranks this release                                     | remove the download; nothing replaced |
| `transcode_failed`   | preparation failed (`docs/transcoding.spec.md` `[CT-1]`)                            | retry (`[CT-7]`)                      |
| `import_failed`      | name conflict, missing naming template or another failure without a file diagnostic | retry (`[CT-7]`)                      |
| `import_file_failed` | an OS path or link error, shown unchanged                                           | retry (`[CT-7]`)                      |

### [CT-3] What still awaits import

Kind: schema · Anchor: `app/backend/internal/database/migrations/00017_import_activity.sql`, `app/backend/internal/core/activity/store.go#readLinks`

```sql
ALTER TABLE activity_links ADD COLUMN inspected_episode_ids integer[],
    ADD CHECK (inspected_episode_ids IS NULL OR series_id IS NOT NULL);
```

`readLinks` in `app/backend/internal/core/activity/store.go` adds an `effective` lateral beside `coverage` and computes `remaining` from it; movie coverage is unchanged:

```sql
CROSS JOIN LATERAL (SELECT ARRAY(
  SELECT id FROM episodes WHERE series_id = l.series_id
    AND id = ANY(COALESCE(l.inspected_episode_ids, l.episode_ids)) ORDER BY id
) AS episodes) effective
```

`Link.EpisodeIDs` stays the predicted `coverage`, because `app/backend/internal/core/activity/poll.go` compares it with a fresh identification and would otherwise re-attribute every inspected link. `remaining` feeds `Reservations` and removal decisions (`app/backend/internal/core/activity/removal.go`). `Link.Imported` becomes `remaining` empty and the movie set or `effective` nonempty, so an empty inspected set reserves nothing without reporting success. The import is the source of truth for what a download holds: `DownloadLink.coverage` shows `effective`, which is the grab's prediction only until a conclusive inspection, and the comment of `DownloadLink.imported` in `proto/armadarr/v1/download_activity.proto` becomes "all effective coverage imported". `episode_ids` keeps the grab's prediction for history and blocklisting.

| Inspection result               | `inspected_episode_ids` on this link                                                                                                        |
| ------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| No conclusive inspection yet    | `NULL`: fall back to the prediction. A failed reinspection leaves the last value intact.                                                    |
| Inspected E01, E02 and E04      | Store their catalog IDs, not the grab's list. A seeding pack no longer holds E03.                                                           |
| Conclusively no matches         | `'{}'`: release this hold without writing `imported` or marking it successfully imported. A movie link has no inspected set and stays held. |
| An unmatched or ambiguous video | Inconclusive: keep the last value, or the prediction, and add the episodes this pass matched.                                               |
| E05–E06 in one video            | Excluded: E05 and E06 can be grabbed elsewhere.                                                                                             |
| Not an upgrade                  | Kept: the target stays held until the item is removed, as Radarr and Sonarr keep it queued.                                                 |
| Proven hash alias or restart    | Preserve the set. A replacement attribution starts at `NULL`.                                                                               |

Update only under the same live link generation. For an automatic link, a catalog refresh that changes only its predicted episodes updates `episode_ids` in place: the same torrent, source name and linked title retain their generation, inspection, assignments and credit. A new attribution still resets them. A matched file awaiting retry keeps its hold. Back off transient failures that report no issue, such as a failed `Files` request; a file with an issue waits for the operator (`[CT-2]`).

### [CT-4] Recovering a publication

Kind: schema · Anchor: `app/backend/internal/database/migrations/00015_publications.sql`, `app/backend/internal/core/library/publication_install.go#Finish`, `app/backend/internal/core/library/publication_recovery.go#RecoverPublications`

Import, same-release transcoding and subtitle mutations share the library journal. A subtitle
deletion has a backup and no install. Recovery restores that backup only before catalog commit.
An empty plan is invalid. A recovery record must outlive a failed install; deleting its library root must not cascade it away.

```sql
CREATE TYPE publication_phase AS ENUM ('staging', 'prepared', 'committed');

CREATE TABLE file_publications (
    id             integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    root_folder_id integer NOT NULL REFERENCES root_folders(id),
    phase          publication_phase NOT NULL DEFAULT 'staging',
    manifest       text NOT NULL -- JSON owned by library, not a stored transcode verdict
);
CREATE INDEX file_publications_root ON file_publications (root_folder_id);
```

Removing a root folder with a journal row fails with `FailedPrecondition` instead of a foreign-key error. Deleting a title, removing one of its seasons, or publishing to it fails the same way while a journal row names its `TitleDir`, so a retained journal keeps every path recovery owns.

```go
type FileIdentity struct {
	Device, Inode      uint64
	SizeBytes, MTimeNS int64
}

type Rename struct {
	From, To string // relative to the recorded root
	Identity FileIdentity
}

type PublicationManifest struct {
	RootDevice, RootInode uint64
	TitleDir              string
	WorkDirs              []string // root-relative, under the root's .armadarr/ directory
	Backups, Installs     []Rename // old → backup; stage → final
}
```

```text
staging:   commit journal with private work dirs BEFORE creating scratch; prepare without catalog lock
prepared:  under catalog lock, recheck preconditions; fsync closed stage files, then each new
           directory's parent up to an existing ancestor
           commit manifest + phase BEFORE visible renames
           rename old → backup; fstat the backup and require Identity, else roll back
           fsync both parents; rename stage → final; fsync both parents
           renames never overwrite: an occupied target is a conflict
committed: commit catalog writes + optional import credit + phase in ONE database transaction
           remove backups and stages; fsync affected dirs; delete journal last
failure:   a failed rename or fsync rolls back before the catalog lock is released
           a commit error rereads the phase in a fresh transaction: committed → finish cleanup;
           prepared → roll back; unreadable → keep the journal for startup recovery
           a failed rollback keeps the journal; the scan skips a title with a journal row

recover at startup, before the task manager and RPCs start:
  unknown commit result       → lock and reread journal in a fresh transaction before acting
  missing mount/wrong identity → retain files and journal; report one issue
  staging                     → remove only this operation's scratch
  prepared                    → undo completed installs, then completed backups, in reverse order
  committed                   → finish cleanup only; never publish or credit twice
  recovered                   → fsync directories, then delete journal; safe to interrupt and repeat
  each step                   → done when To holds Identity and From is empty; not done when
                                From holds Identity, whatever To holds, such as the old video an
                                upgrade's install still targets; neither holding it stops recovery
                                and keeps the journal
```

Work dirs live under `<root>/.armadarr/<publication id>/`. The scan skips dot-prefixed names (`ignoredScanName` in `app/backend/internal/core/library/scan_fs.go`), so stages and backups there are never inventoried. Keep final stages and backups on the destination filesystem. Never overwrite an unrelated path or retire a shared video still needed by another episode. The scan and publisher use the same catalog lock (`docs/library/catalog.spec.md` `[KD-2]`).

### [CT-5] Naming and import mode

Kind: config · Anchor: `app/backend/internal/core/importing/naming.go#renderName`, `app/backend/internal/core/library/media_management.go#MediaManagement`

```json
{ "import_mode": "hardlink" }
```

This is the `library.media_management` setting (`docs/database_schema.spec.md` `[CT-3]`); an absent setting reads as shown. `import_mode` is `hardlink` or `copy`. `GetMediaManagement` and `UpdateMediaManagement` sit beside `GetLanguages` in `proto/armadarr/v1/library.proto`, and an Importing panel on `/settings/library` (`app/frontend/src/features/library-settings`) edits it. Empty-folder cleanup is not offered: import never removes a folder.

The operator selects the naming scheme on `/settings/profiles` (`docs/profiles.spec.md` `[CT-6]`). At publication time the importer reads the selected templates with `profiles.Store.Naming` and renders them. Without a stored guide index, or with a selected key the guide has dropped, the file fails with `import_failed`. Title folders keep the name the library gave them on add, and import never renames a folder. A series whose `season_folder` is false puts episodes directly in its title folder; otherwise the `season` template names the folder.

The renderer supports exactly the tokens the two guide files use, with Radarr's and Sonarr's syntax: literal prefix and suffix inside the braces (`{[Quality Full]}`, `{-Release Group}`), zero padding (`:00`, `:000`), `:90` truncation, and the `.`, `_` or space separator spelled inside the token (`{Movie.CleanTitle}`). Token names match case-insensitively, as the guide spells both `MediaInfo` and `Mediainfo`. An empty token drops its prefix and suffix. The output is sanitized as Sonarr does.

| Tokens                                                                                                                                   | Source                                                                                                    |
| ---------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------- |
| `Movie CleanTitle`, `Series CleanTitleWithoutYear`, `Series CleanTitleYear`, `Release Year`, `Series Year`, `ImdbId`, `TmdbId`, `TvdbId` | catalog title row                                                                                         |
| `season`, `episode`, `absolute`, `Air-Date`, `Episode CleanTitle`                                                                        | matched episode                                                                                           |
| `Quality Full`, `Release Group`, `Edition Tags`, `Original Title`                                                                        | parsed release name                                                                                       |
| `Custom Formats`                                                                                                                         | the release's custom formats with `include_in_rename`, evaluated as `docs/grabbing.spec.md` `[CT-3]` does |
| `MediaInfo` `3D`, `AudioCodec`, `AudioChannels`, `AudioLanguages`, `VideoCodec`, `VideoBitDepth`, `VideoDynamicRangeType`                | **output** snapshot                                                                                       |

### [CT-6] Assigning an unmatched file

Kind: api · Anchor: `proto/armadarr/v1/download_activity.proto#AssignImportFile`, `app/backend/internal/core/importing/actions.go#AssignImportFile`

```protobuf
service DownloadActivityService {
  rpc AssignImportFile(AssignImportFileRequest) returns (AssignImportFileResponse);
}

message AssignImportFileRequest {
  int32 client_id = 1;
  string item_id = 2;
  string file = 3; // relative to save_path, the issue's subject
  oneof target {
    bool movie = 4;       // the link's movie
    int32 episode_id = 5; // one episode of the link's series
  }
  int32 issue_id = 6; // required: instance ID from IssueService.ListIssues
}
```

```sql
CREATE TABLE import_assignments (
  client_id  integer NOT NULL,
  item_id    text    NOT NULL,
  file       text    NOT NULL,
  episode_id integer REFERENCES episodes ON DELETE CASCADE, -- NULL: the link's movie
  PRIMARY KEY (client_id, item_id, file),
  FOREIGN KEY (client_id, item_id) REFERENCES activity_links ON DELETE CASCADE ON UPDATE CASCADE
);
```

The action resolves `unmatched_file` and `ambiguous` only. Under the client gate, as `ConfirmIssue` does in `app/backend/internal/core/activity/decision.go`, it returns `FailedPrecondition` unless `issue_id` is a current `downloads.import` issue of that scope and subject with one of those reasons, the file is a video the item lists, and the target belongs to the link's title. A stale dialog therefore cannot assign a file of a replacement attribution. It requests a new pass over the item, which imports the file under every other rule of `[CT-2]`. An assignment never overrides `multi_episode_file` or `not_an_upgrade`. The Downloads page offers it on an item with such an issue. A replacement attribution starts without assignments.

Every `downloads.import` issue's fix link opens its item on the Downloads page, where the item offers Assign, Retry or Remove for that reason: one `downloads.import` row, for any reason, joins the fix links of `docs/tasks.spec.md` (`[KD-15]`).

### [CT-7] Retrying a failed import

Kind: api · Anchor: `proto/armadarr/v1/download_activity.proto#RetryImport`, `app/backend/internal/core/importing/actions.go#RetryImport`

```protobuf
service DownloadActivityService {
  rpc RetryImport(RetryImportRequest) returns (RetryImportResponse);
}

message RetryImportRequest {
  int32 client_id = 1;
  string item_id = 2;
  int32 issue_id = 3; // required: a current retryable issue of the item
}
```

Under the client gate, it returns `FailedPrecondition` unless `issue_id` is a current `downloads.import` issue of that item's scope with reason `transcode_failed`, `import_failed` or `import_file_failed`. It requests a new pass over the item that does not skip the issue's file. Requesting the pass does not clear the issue. A successful publication clears only that manifest subject's retryable failure in its credit transaction, so a crash after commit cannot leave the credited file waiting for Retry. The pass reconciles the rest of the scope as usual. No timer retries a failed file; a new session or a restart does not either.

### [CT-8] Removing a settled download

Kind: invariant · Anchor: `app/backend/internal/core/activity/removal.go#SettledImportCoverage`, `app/backend/internal/core/downloadclients/queue_actions.go#PrepareImportedRemoval`, `app/backend/internal/core/library/import_cleanup.go#ImportCopyProblems`

```text
After inspecting matched videos, under the client gate:
  reconcile the file issues
  in one database snapshot: require the live generation, its own full credit,
    and no downloads.import issue in its scope (including dismissed issues)
  preflight the client:
    absent → stop
    not Completed, identity changed, save path or manifest changed → retry a fresh pass
  under the catalog lock:
    require readable catalogued videos and sidecars outside the torrent's file list
    missing or changed library copy → retain the torrent; report a retryable file issue
  release the catalog lock, recheck the session and send Delete(item, deleteFiles=true)
    acknowledged → drop the link; no blocklist entry or download_failed history
    refused      → back off and retry without republishing credited targets
```

Identity includes the queue key, add time, torrent name and category. A priority change matters when it changes whether a file is wanted. The importer applies the same checks to completed downloads found at startup, including imports credited by older versions. A download that stays only for a `multi_episode_file` or `not_an_upgrade` issue leaves through manual removal, which blocklists its release (`docs/download_clients.spec.md` `[C-7.1]`).

## Acceptance

- `[VC-1]` A download promises E01–E03 but contains E01 and E02 videos, a separate E04 of the same series, an `S01E05E06` video and a sample named `Show.S01E03.sample.mkv`. After inspection, two completion polls and a restart, E01, E02 and E04 each have their own file and one `imported` row. The E05–E06 video is not published and keeps one `multi_episode_file` issue although every matched episode is credited. With no other downloads and the pack not removed, eligible single-episode releases for E03, E05 and E06 can be grabbed. The Downloads page lists E01, E02 and E04 as the item's coverage, imported. — demonstrates `[SO-1.1]`
- ~~`[VC-2]` Fail normalization of an upgrade, restart, then retry it with `RetryImport`, which succeeds. While normalization is blocked, the title folder holds only the old file and its sidecars. The restart starts no second normalization. `RetryImport` with an `unmatched_file` issue returns `FailedPrecondition`. Before retry, the old file and its catalog row remain, there is one `transcode_failed` issue and no credit for the upgrade. After retry the new file's name and snapshot describe the output; the client's original still has the same bytes. — demonstrates `[SO-2]`, `[SO-4]`~~
- `[VC-2.1]` Fail normalization of an upgrade, restart, then retry it with `RetryImport`, which succeeds. While normalization is blocked, the title folder holds only the old file and its sidecars. The restart starts no second normalization. `RetryImport` with an `unmatched_file` issue returns `FailedPrecondition`. Before retry, the original bytes, old library file and its catalog row remain. There is one `transcode_failed` issue and no credit for the upgrade. After retry the new library file's name and snapshot describe the output, and the download is removed with its source files (`[CT-8]`). — demonstrates `[SO-2.1]`, `[SO-4]`
- `[VC-3]` In separate runs: a flat two-file torrent, whose `content_path` is its save directory, shares that directory with another torrent whose unlisted video parses as a wanted episode, and lists one valid video and one video that is a symlink to a file outside the download root; a single-file torrent, whose `content_path` is the file itself; and a torrent whose `save_path` changes between the two `info` reads. Only the valid video and the single file are imported. The neighbor's video and the symlink target are unchanged and not imported. The moved torrent imports nothing on that pass. — demonstrates `[SO-2.1]`
- `[VC-4]` For a two-file same-name upgrade, stop the process during staging, after the `prepared` commit before the first rename, after the first stage → final rename, just after the catalog commit, and during a rollback, in separate runs. Restart before cleanup. The first run leaves no orphaned stage. The second, third and fifth restore the old video and sidecars with no new credit. The fourth keeps the new files with exactly one credit per matched episode. Assert files, catalog and credit before the client reconnects. A subsequent scan sees only the recovered release. A commit whose acknowledgement is lost after it succeeds keeps the new files and one credit. A process kill does not prove fsync durability; failed `fsync` is injected separately and must roll back. — demonstrates `[SO-2.1]`
- `[VC-5]` A movie download's video parses to another catalog movie, a second movie download's video names the linked title with another year, and a series pack contains an episode of another catalog series beside a matched E04 the grab did not predict. None of the three mismatched files is published or credited, each has one `unmatched_file` issue, and each link keeps its hold. E04 is reserved while the pack's unmatched file awaits assignment. — demonstrates `[SO-1.1]`
- `[VC-6]` At a pinned guide commit, render every movie `file`, `season` and `episodes` template for fixed fixtures: a movie with an edition, a proper and a custom format with `include_in_rename`; a standard, a daily and an anime episode with `{absolute:000}`; a DTS source transcoded to AAC. Each name equals the name Radarr v5 or Sonarr v4 gives the same release and output file, recorded from those apps; the DTS source renders AAC. Importing two movies with a different selected `movie` key between them names each with its key's template and leaves the first file's path unchanged. — demonstrates `[SO-3]`
- `[VC-7]` A movie download holds only `a1b2c3.mkv`. It gets one `unmatched_file` issue and the movie stays held. Assigning it to an episode, to a file the item does not list, with the ID of an issue the scope no longer holds, or assigning a `multi_episode_file` video, returns `FailedPrecondition`. Assigning it to the link's movie with the current issue imports it with one `imported` row and clears the issue. — demonstrates `[SO-4]`
- `[VC-8]` In separate runs, each with a conforming MP4 that needs no preparation: the episode's current file outranks the completed release under `docs/grabbing.spec.md` `[CT-3]`; hardlink mode with the download on another filesystem; hardlink mode on the same filesystem; and copy mode. The first leaves the current file and its row unchanged with one `not_an_upgrade` issue and the episode still held. The second publishes nothing, creates no copy, and reports one `import_file_failed` issue. The third's library file has the source's inode. The fourth's has another inode and the same bytes. In both, the library file survives removing the download with its files. — demonstrates `[SO-4]`
- `[VC-9]` For a native German movie, a completed MKV `X.mkv` with an embedded forced German SubRip track lists `X.en.srt`, `X.de.forced.srt`, `X.srt` and `Subs/X.it.srt`; an unlisted `X.fr.srt` sits in the same directory. The library holds `<stem>.en.srt` with origin `external` and the source's bytes, and `<stem>.de.forced.srt` with origin `extracted` and the embedded track's cues. No French, Italian or language-less subtitle is published, and none of them reports an issue. — demonstrates `[SO-5]`
- `[VC-10]` A movie download holds only an unmatched video. While its `unmatched_file` issue is open, the client receives no delete. Assigning the file imports it, and the same pass deletes the torrent with `deleteFiles=true`. The queue item and its link disappear, and the library file is still readable after the source is unlinked. `release_blocklist` and `download_failed` history stay empty. A partial pack kept by a `multi_episode_file` issue is never deleted. A catalog deletion that removes both the link and an open issue cannot authorize removal. A credited movie whose library copy is missing stays queued, even after a scan drops its file row. Repairing the copy and retrying permits cleanup without another credit. A changed manifest or brief `Checking` state defers removal. A refused delete retries without another publication. — demonstrates `[SO-6]`

## Caveats

- `[C-1]` Linux `fs.protected_hardlinks`, on by default on NixOS, allows a hardlink only to a file the service owns, or a regular file it can read and write ([`may_linkat`](https://github.com/torvalds/linux/blob/v6.12/fs/namei.c#L1140-L1214)). Hardlink mode therefore needs qBittorrent's files writable by the service, for example group-writable by a group it joins, on the library root's filesystem.
- `[C-2]` The NixOS unit sets `ProtectHome = true`, so `downloadRoot` cannot be under `/home`.
- `[C-3]` `Session.Files` amends `docs/download_clients.spec.md` `[CT-2]`. That spec changes in the same commit.
- `[C-4]` `grabbing.batch` and the submission recheck read the catalog and reservations in separate snapshots (`app/backend/internal/core/grabbing/assessment.go`, `submission.go`). An import committing between them can make an imported episode look missing and unreserved. Grabbing owns the fix: one snapshot for both reads. Still needed there: a barrier test that commits an import between the two reads and asserts no duplicate `Add`.
- `[C-5]` A hardlink shares the seeding inode. A write to either name, such as a repair by the client or another process, changes the library file too.
- `[C-6]` Naming depends on `docs/profiles.spec.md` `[CT-6]`, which lands first.
- `[C-7]` `docs/database_schema.spec.md` still lists a `library.naming` key and empty-folder cleanup under `library.media_management`. That spec changes in the same commit: naming comes from `profiles.trash_sync` (`docs/profiles.spec.md` `[CT-6]`) and `library.media_management` holds only `import_mode`.
- `[C-8]` The `downloads.import` fix-link row (`[CT-6]`) joins `docs/tasks.spec.md` and `fixLink` in `app/frontend/src/features/issues` in the same commit.
- ~~`[C-9]` The subtitles migration would queue torrent sidecars with `verdict = 'pending'`.~~
- `[C-9.1]` Check torrent sidecars for shape inline, never queue a check. Store the installed identity and `NULL` verdict for accepted torrent sidecars and unchecked extractions (`docs/subtitles/subtitles.spec.md` `[CT-1]`, `[C-2]`, `[C-6]`).
- `[C-10]` If a pending publication's root returns with a different device or inode, recovery retains the journal and reports the root unavailable. Scan and publication remain blocked for that root. Restore the original mount before restarting; deleting the journal is not a safe substitute for recovery.
- `[C-11]` For a normalized path, an extracted sidecar wins over a torrent sidecar. Among accepted torrent sidecars a plain file wins over a stripped `.sdh` file. Other collisions and overlong names fail publication without shortening or overwriting files.
- `[C-12]` qBittorrent deletes by hash. Its API cannot make the manifest and identity checks atomic with the delete request. An external edit after the final check can still race dispatch. Cleanup does not inspect other torrents for shared paths; cross-seeded torrents need distinct directory entries, not two references to the same name.
