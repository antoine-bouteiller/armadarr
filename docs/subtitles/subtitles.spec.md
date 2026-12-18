---
title: Subtitles
kind: umbrella
status: amended
author: Antoine Bouteiller
date: 2026-12-14
module:
  - app/backend/internal/core/subtitles
  - app/backend/internal/services/subtitles
  - proto/armadarr/v1/subtitles.proto
  - app/backend/internal/database/migrations
  - app/backend/internal/core/importing
  - app/backend/internal/core/library
  - app/backend/internal/core/notifications
  - app/backend/internal/services/library
  - proto/armadarr/v1/library.proto
  - app/backend/cmd/armadarr
  - app/backend/internal/config
  - app/frontend/messages
  - app/frontend/src/features/subtitles
  - app/frontend/src/features/library
  - app/frontend/src/features/issues
  - app/frontend/src/features/home
  - app/frontend/src/routes/subtitles
related:
  - docs/database_schema.spec.md
  - docs/library/catalog.spec.md
  - docs/library/scan.spec.md
  - docs/importing.spec.md
  - docs/transcoding.spec.md
  - docs/tasks.spec.md
  - docs/notifications.spec.md
  - docs/home.spec.md
  - docs/indexers/indexers.spec.md
  - docs/indexers/byparr.spec.md
  - docs/authentication.spec.md
  - docs/library/library.spec.md
  - docs/styling.spec.md
  - docs/localization.spec.md
---

## Why

Bazarr downloads subtitles today, and Autoscan's subtitle scan checks them against the video's
speech, repairs drift, blocklists bad downloads and translates what no provider has. Armadarr
replaces both. The shared contracts are which subtitles a file wants
(`docs/database_schema.spec.md` `[KD-17]`), the tables (`[CT-9]`), history events (`[CT-8]`),
and the `/subtitles` screen and file-card actions (`docs/library/catalog.spec.md` `[CT-4.2]`).
This umbrella owns the wanted list, search job, issues, publication and screens. Its leaves own
provider access, checks and translation.

- `[G-1]` Compute each library file's wanted subtitles from its title's languages, and report each
  missing full subtitle as an issue that clears when one arrives.
- `[G-2]` Search the configured providers for each missing wanted subtitle, write the best match
  beside the video, and never download a blocklisted subtitle again.
- `[G-3]` Check every provider subtitle before it is written. Repair a constant offset or a linear
  drift. Never write an invalid provider subtitle, and blocklist it. Let the operator check any
  library file, and treat one found invalid as missing.
- `[G-4]` When a full subtitle has been missing for 3 days, translate it once from another
  subtitle of the same video. Alert only when no translation is possible.
- `[G-5]` Show missing subtitles on `/subtitles`. From a file card, let the operator search for a
  missing subtitle, request a check and delete a subtitle file. Configure providers, with their health figures,
  and translation engines on one settings screen.
- `[G-6]` Strip hearing-impaired annotations from every full SubRip subtitle Armadarr writes:
  provider downloads, translations and the subtitles a torrent brings.
- `[NG-1]` Embedded subtitle tracks. They meet a want but are never checked, extracted or
  rewritten here. Transcoding extracts them (`docs/transcoding.spec.md`).
- `[NG-2]` Scheduled re-checks of trusted subtitles (`docs/database_schema.spec.md` `[KD-22]`).
- `[NG-3]` An interactive search that lists provider candidates for the operator to pick. Search
  on a file card runs the automatic choice for that file.
- `[NG-4]` Removing sidecars a title does not want. A native title keeps a full subtitle in its
  native language if one exists. Autoscan deleted them through Bazarr.
- `[NG-5]` Telegram commands and buttons (`docs/notifications.spec.md` `[NG-2]`). Operator
  actions live on the file card and on Issues.
- `[NG-6]` Checking dialogue content or translation quality, and OCR of image subtitles such as
  PGS.
- `[NG-7]` Providers other than OpenSubtitles.com and Subvault (formerly Gestdown)
  (`docs/database_schema.spec.md` `[KD-18]`).
- `[NG-8]` Stripping forced subtitles, extracted sidecars, or files already in the library. A
  library `.sdh` file keeps its annotations until a write replaces it.

## Design

- `[PI-1]` Wants are computed, never stored. Each run derives them from the library, so a changed
  language setting or override applies at the next run.
- `[PI-2]` Armadarr owns subtitle files. Downloads, repairs, translations and deletions are writes
  by the subtitles domain under the library lock, each recorded in `history`.
- `[PI-3]` Weak timing evidence alone never drops or blocklists a subtitle. An inconclusive
  result goes to the operator. A check error is not a verdict (`[CT-3]`).
- `[PI-4]` A successful translation is never repeated for the same video ID and language.
  A recorded blocklist key applies across accounts of its driver (`[CT-1]`).
- `[PI-5]` A failing provider never fails a run. The run keeps what the other providers found.
- `[PI-6]` Check timing on provider downloads, not on import or translation. Import trusts the
  torrent's association with the video and checks only shape. Translation reuses a checked or
  trusted file's timing.

| Leaf                                 | Modules owned                                                                                                                                                                                                                                                                                                                                      |
| ------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `docs/subtitles/providers.spec.md`   | `app/backend/internal/core/subtitles/providers`, `app/backend/internal/integrations/opensubtitlescom`, `app/backend/internal/integrations/gestdown`, `app/backend/internal/services/subtitleproviders`, `proto/armadarr/v1/subtitle_providers.proto`, `app/frontend/src/features/subtitle-providers`, `app/frontend/src/routes/settings/subtitles` |
| `docs/subtitles/checks.spec.md`      | `app/backend/internal/core/subtitles/check`, `app/backend/internal/core/transcoding/srt.go`, `app/backend/internal/integrations/ffmpeg`, `app/backend/internal/integrations/ffprobe`, `app/backend/internal/integrations/vad`, `flake.nix`, `README.md`                                                                                            |
| `docs/subtitles/translation.spec.md` | `app/backend/internal/core/subtitles/translate`, `app/backend/internal/core/settings`, `app/backend/internal/services/subtitletranslation`, `proto/armadarr/v1/subtitle_translation.proto`, `app/frontend/src/features/subtitle-translation`                                                                                                       |

| Decision                 | Choice                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| ------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `[KD-1]` Jobs            | `subtitles.search` uses `0 5 * * *` in server local time (`docs/tasks.spec.md` `[KD-2.1]`, including first run and retries). It reconciles wants, searches providers and runs translation fallback. Provider checks and Validate run inline, not as jobs (`docs/subtitles/checks.spec.md` `[KD-1]`).                                                                                                                                                                         |
| `[KD-2]` Want met        | An embedded track or a `subtitle_files` row matching both language and forced flag meets the want unless the row is `invalid`. A full want accepts either hearing-impaired flag.                                                                                                                                                                                                                                                                                             |
| `[KD-3]` Candidates      | Search tries ranked candidates in order with a budget of three download attempts per want. It writes the first `passed` candidate or falls back as specified in `[CT-3]`.                                                                                                                                                                                                                                                                                                    |
| `[KD-4]` Invalid outcome | Never write an invalid provider candidate. Insert its `(provider, provider_subtitle_id)` into `subtitle_blocklist`, with its release name as `title`, and record `subtitle_blocklisted` in the same transaction, once per insertion. Validate or Reject stores `invalid` on an existing row and applies the same blocklist rule to provider rows, with the sidecar's file name as `title`. The file stays until a write replaces it at that path or the operator deletes it. |
| `[KD-5]` Missing wait    | A full want starts with `alert: "false"`. On a `subtitles.search` run at least 72 hours after `first_seen_at`, try providers first, then apply the fallback in `docs/subtitles/translation.spec.md` `[CT-2]`. Only that fallback can change the issue to `alert: "true"`.                                                                                                                                                                                                    |
| `[KD-6]` File names      | Downloaded and translated files use `<video stem>.<language>[.forced].srt` without `.sdh`. An occupied destination is replaceable only when an `invalid` row of the same video owns that exact path and the regular file matches the identity stored with that verdict (`[CT-1]`). Check before planning the backup, then give the journal the full observed `library.FileIdentity` to check again at backup time. An invalid file at another path is left alone.            |
| ~~`[KD-7]` Screens~~     | ~~`/subtitles` listed one row per missing full want.~~                                                                                                                                                                                                                                                                                                                                                                                                                       |
| `[KD-7.1]` Screens       | `/subtitles` lists each file with an open missing full want once, naming all its missing languages, and links to the movie or expanded episode card. The card offers Search for missing wants, Validate and Delete for subtitle files, and Accept and Reject for `inconclusive` files. Delete confirms with the full path.                                                                                                                                                   |
| `[KD-8]` Unverified      | An `inconclusive` row meets its want and raises `unverified_subtitle`. Accept stores `passed`. Reject applies `[KD-4]`. Validate uses the latest result (`docs/subtitles/checks.spec.md` `[CT-2]`). Any new verdict other than `inconclusive` clears the issue.                                                                                                                                                                                                              |
| `[KD-9]` SDH strip       | Apply `[CT-6]` to a full SubRip provider candidate before checking, to a full SubRip translation source before translation, and to a full SubRip torrent sidecar before its shape check. These paths write full SubRip with `hearing_impaired = false`. Validate repairs timing only and keeps the name and flags. Forced and non-SubRip bytes are not stripped.                                                                                                             |

## Outcome

- `[SO-1]` Reconciled missing full wants appear on `/subtitles`, on their file cards and on
  Issues. They clear after a replacement is committed and reconciled. A missing forced want is
  shown only on its file card. — demonstrated by `[VC-1]`
- `[SO-2]` A passed provider candidate ends search and is published. An invalid candidate is
  blocklisted and search continues within the three-attempt budget. — demonstrated by `[VC-2]`, `docs/subtitles/providers.spec.md`
  `[VC-3]`
- `[SO-3]` Invalid provider candidates and shape-invalid torrent sidecars never reach the
  library. Validate can expose a missing want without deleting the existing subtitle. A replacement
  at that path publishes only if the destination still matches the invalid row. — demonstrated by
  `[VC-2]`, `[VC-3]`, `[VC-6]`, `[VC-9]`, `[VC-10]`
- `[SO-4]` After 72 hours, search can translate a still-missing full subtitle at most once per
  video and language. Only a fallback with no eligible source, no enabled engine or a prior
  successful translation enables Telegram reminders. — demonstrated by `[VC-4]` and
  `docs/subtitles/translation.spec.md` `[VC-3]`
- `[SO-5]` From a file card, the operator searches for a missing subtitle, requests a check and
  deletes a subtitle file. A stale confirmation cannot delete its replacement.
  — demonstrated by `[VC-5]`, `[VC-9]`
- `[SO-6]` When search has neither a pass nor a check error, it keeps the highest-ranked
  inconclusive candidate, if any, using its repaired bytes. Issues and the file card show it for
  review. — demonstrated by `[VC-7]`
- `[SO-7]` Full SubRip files written by search, translation or import omit the annotations matched
  by `[CT-6]` and use no `.sdh` suffix. Forced files are not stripped. — demonstrated by `[VC-8]`
  and `docs/subtitles/translation.spec.md` `[VC-1]`

## Contracts

### [CT-1] Schema

Kind: schema · Anchor: `app/backend/internal/database/migrations/00024_subtitles.sql`

The `subtitles` migration creates the tables and columns of `docs/database_schema.spec.md`
`[CT-9]`. It adds `subtitles.search` to `task_name` and `issue_source`, `subtitles.providers` and
`subtitles.check` to `issue_source`, and `missing_subtitle` and `unverified_subtitle` to
`issue_reason`. Include the provider health reasons from `docs/subtitles/providers.spec.md`
`[CT-4]`. The `subtitle_*` history event values already exist in
`app/backend/internal/database/migrations/00012_activity.sql`. Extend `setting_key` with
`subtitles.translation`. Keep `plex.link` sealed when extending the `settings` check
(`docs/database_schema.spec.md` `[CT-3]`). Compare `key::text` in the replacement check if adding
the enum value in the same transaction. [PostgreSQL](https://www.postgresql.org/docs/18/sql-altertype.html)
cannot use the new enum literal until commit.

The catalog identity is `(device, inode, size_bytes, modified_at)` from `library.IdentifyFile`.
Preserve both unsigned identifiers' 64-bit patterns in signed `bigint` columns. Truncate mtime
only for catalog comparisons and storage, to microseconds. The journal uses nanoseconds.

| Observation                                         | Catalog rule                                                                                                                                                                                 |
| --------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Row predates migration                              | Both new columns are `NULL`. Unknown identity never authorizes replacement, Review or Delete.                                                                                                |
| Scan finds a regular file                           | Store all four fields on discovery or change. Backfill a missing pair on the next complete scan, even when size and mtime match. Respect frozen rows (`docs/library/scan.spec.md` `[CT-3]`). |
| Import, extraction, download, translation or repair | Store the installed file's identity with the row in the publication transaction, not the identity of a source file.                                                                          |
| Verdict without an install                          | Store the identity of the file judged in the verdict transaction.                                                                                                                            |

A missing pair is not a wildcard. Never populate it from the occupant while planning a backup.
A remount can change the device number. Treat a mismatch in **any** field as a file change
(`[C-5]`), even if the path and row ID are unchanged.

`subtitle_blocklist` is keyed globally by driver kind and upstream file ID. As defined by
`docs/database_schema.spec.md` `[CT-9]`, deleting an account does not remove the key. Deleting
its owning movie or series cascades the row.

### [CT-2.1] Wants

~~`[CT-2]` A foreign title wanted only `{foreign}`.~~

Kind: api · Anchor: `app/backend/internal/core/subtitles/wants.go#Wanted`, `app/backend/internal/core/subtitles/wants.go#Missing`

```go
// app/backend/internal/core/subtitles/wants.go
type Want struct {
	Language string // ISO 639-1
	Forced   bool   // a native title's forced want; false: full, hearing impaired or not
}

// Wanted returns what a file of a title in originalLanguage wants at now.
func Wanted(languages library.Languages, originalLanguage string, fileAddedAt, now time.Time) []Want

// Missing returns the wants that no embedded track or subtitle file meets ([KD-2]).
func Missing(wants []Want, snapshot *ffprobe.Snapshot, files []library.SubtitleFile) []Want
```

Use the effective original language from `docs/library/catalog.spec.md` `[CT-10]`. A native
title wants `{native, Forced}` strictly before `fileAddedAt + 7 × 24h`, then nothing. A foreign
title wants `{foreign}` then `{native}`, or one want when they are equal. Match embedded subtitle streams by `library.NormalizeLanguage` and
their `forced` flag. Unknown language tags do not match. `library.SubtitleFile` carries the row's
verdict so `Missing` can skip `invalid` rows. A missing snapshot is undecided, not a snapshot with zero
tracks. A series video requires exactly one linked episode (`docs/library/scan.spec.md` `[CT-1.1]`).
Ignore shared rows. Never pick the first episode or search once per link. A shared file card
shows the sidecars without management actions.

### [CT-3] Search run

Kind: boundary · Anchor: `app/backend/internal/core/subtitles/subtitles.go#run`, `app/backend/internal/core/subtitles/search.go#search`, `app/backend/internal/core/subtitles/publication.go#publish`

```text
for each current title:
  for each eligible media file with a probe snapshot:
    for each Missing(Wanted(...)):
      for each ranked candidate, until three downloads have been attempted:
        Download reports not attempted → continue without using the budget
        Download reports attempted    → consume one attempt, continue on error
        StripHearingImpaired if full, then check (reuse speech for this video)
        invalid       → commit blocklist entry and event, then continue
        inconclusive  → keep the first such result, continue
        passed        → attempt publication, stop this want
        check error   → log, attempt publication of the stripped, unrepaired bytes with NULL verdict,
                        stop this want
      candidates exhausted or budget spent, no publication attempted:
        kept result   → attempt publication of its returned bytes as inconclusive
        no result     → job only, full want only: apply docs/subtitles/translation.spec.md [CT-2]
  reconcile the title from its committed catalog state ([CT-4])
```

Without a probe snapshot, do not compute wants, search or evaluate fallback. Carry any open
missing issue for the current path unchanged. Download attempts and provider failures follow
`docs/subtitles/providers.spec.md` `[CT-1]`. A malformed download stops at that boundary. A
parseable full download stripped to zero cues reaches Shape and is invalid. A local failure to
read the catalog, rank safely or persist a blocklist entry is not an empty provider result.
Neither that failure nor a failed publication enters fallback. Stop this want and log the failure.

The `subtitles.search` job and file-card Search use the same loop and serialize searches for the
same media file. After acquiring that slot, reread the file and recompute wants. Search and
Validate measure presentation runtime (`docs/subtitles/checks.spec.md` `[CT-1]`) on the same
validated video descriptor used for hashing or sampling. `ffprobe.Prober.Duration` alone is
insufficient for nonzero presentation starts.
Do not hold the catalog lock during remote calls or sampling. Recheck under the lock:

| Operation              | Must still match                                                                                             |
| ---------------------- | ------------------------------------------------------------------------------------------------------------ |
| All mutations          | Registered root, title, media ID and path, full observed video identity and, for series, the episode queried |
| Search result or alert | Current snapshot and missing `(language, forced)` at commit time, including forced expiry                    |
| Provider install       | Driver key still absent from the blocklist, destination allowed by `[KD-6]`                                  |
| Timing verdict         | Effective original language and sampled inputs (`docs/subtitles/checks.spec.md` `[PI-2]`)                    |
| Translation or alert   | Current issue and fallback guards (`docs/subtitles/translation.spec.md` `[CT-2]`)                            |

Drop stale results without trying a different candidate or fallback. Only the transaction that
inserts a blocklist key emits the event, even when two searches race.
A canceled operation must not start another attempt or mutation. Journal recovery still resolves
an interrupted install or an unknown commit outcome.

Use the confined staging, exclusive install and recovery of `docs/importing.spec.md` `[CT-4]`
for installs, repairs and deletions. A deletion is a publication with one backup and no install
(`[C-4]`). Commit the sidecar row change and history with the journal's commit marker. Store the
final stat for every install. Resolve an ambiguous commit from the journal before reporting
failure or considering another write. The job asks the provider domain to prune its call records.

| Mutation                                                        | History event                                                                            | `source_title`      |
| --------------------------------------------------------------- | ---------------------------------------------------------------------------------------- | ------------------- |
| Provider install, including a repaired candidate or replacement | `subtitle_downloaded` once, no separate repair event                                     | Release name        |
| Translation                                                     | `subtitle_translated` (`docs/subtitles/translation.spec.md` `[KD-3]`)                    | Installed file name |
| Validate rewriting a file                                       | `subtitle_repaired`                                                                      | Sidecar file name   |
| Delete                                                          | `subtitle_deleted`                                                                       | Sidecar file name   |
| New blocklist key                                               | `subtitle_blocklisted` with driver, upstream ID and checker reason or operator rejection | `[KD-4]` title      |

Use the owning movie or series and its episode for series files (`docs/database_schema.spec.md`
`[CT-8]`). Verdict-only changes emit no file event.

### [CT-4.1] Issues

~~`[CT-4]` A missing subtitle issue used the video path as subject.~~

Kind: schema · Anchor: `app/backend/internal/core/subtitles/issues.go#reconcile`, `app/backend/internal/core/notifications/notifier.go#due`

| Source             | Scope                         | Subject       | Reason                | String params                                                           |
| ------------------ | ----------------------------- | ------------- | --------------------- | ----------------------------------------------------------------------- |
| `subtitles.search` | `movie/<id>` or `series/<id>` | Sidecar path  | `missing_subtitle`    | `tmdb_id`, `media_file_id`, `language`, `alert` (`"false"` or `"true"`) |
| `subtitles.check`  | `movie/<id>` or `series/<id>` | Subtitle path | `unverified_subtitle` | `tmdb_id`, `media_file_id`, `language`, `reason`                        |

Scopes use library IDs. Encode IDs as decimal strings. A missing subtitle's sidecar path is the
`[KD-6]` file name of its want, so one video can hold one issue per missing language.
The fix link uses the TMDB route and selects the current card by media ID, never by parsing the
subject path (`docs/library/catalog.spec.md` `[CT-4.2]`).

`subtitles.search` reports only missing full wants. `/subtitles` reads that issue set. Dismissal
hides an issue from default Issues and notifications, not from reconciliation, provider search
or fallback (`docs/tasks.spec.md` `[KD-10]`). The card also computes missing forced wants.
Reconciliation replaces the **entire title scope** for its source even after a one-file action
(`docs/tasks.spec.md` `[KD-8]`). Reconcile after each
subtitle mutation from the current catalog state under the catalog lock. Scheduled reconciliation
also catches changes made by scanning or publication outside this domain. Search admission and
fallback recheck one video and its issue. Enabling a due alert updates that issue alone. The job
reconciles searches without an install once per title, not once per episode. Title or root removal
clears both scopes and fences in-flight work (`docs/tasks.spec.md` `[C-3]`). Season removal drops
both sources' issues for the videos and sidecars whose rows it deleted. The scheduled run
also clears both sources' orphaned title scopes, never the manager's `run` scope.

Read the whole scope including dismissed rows under the catalog lock. Reconcile a changed
language before testing fallback eligibility (`[C-3.1]`). Otherwise preserve `alert` for a retained
issue of the same `media_file_id` except when fallback enables it (`[KD-5]`). Keep the reason of an unchanged
unverified issue. A newly written `inconclusive` verdict supplies its checker reason.
Reconciliation after interruption sends `reason: ""` for an inconclusive row with none recorded,
because a reason always sends the same params (`docs/localization.spec.md` `[CT-4]`). Each new
source gets an `issues_source_<source>` label and each reason an `issue_<source>_<reason>`
message in both locales. Replace dots with underscores. The notifier reads the English entries.

Telegram sends `missing_subtitle` only with `alert == "true"`, then uses its existing reminder
schedule. The pre-send check must use the current row's alert flag, not only its id and
`first_seen_at` (`docs/notifications.spec.md` `[CT-2]`). Changing params preserves issue identity,
dismissal and notification state (`docs/tasks.spec.md` `[KD-9]`).

### [CT-5] Subtitles service

Kind: api · Anchor: `proto/armadarr/v1/subtitles.proto`, `app/backend/internal/services/subtitles/service.go#Register`

```proto
// proto/armadarr/v1/subtitles.proto
service SubtitlesService {
  rpc ListMissingSubtitles(ListMissingSubtitlesRequest) returns (ListMissingSubtitlesResponse);
  // Searches providers for one video and returns the sidecar rows it wrote.
  rpc SearchSubtitles(SearchSubtitlesRequest) returns (SearchSubtitlesResponse);
  // Validates one catalogued sidecar and returns its stored verdict and checker reason.
  rpc CheckSubtitle(CheckSubtitleRequest) returns (CheckSubtitleResponse);
  // Stores the operator's verdict on an inconclusive file: accept is passed, reject is invalid ([KD-8]).
  rpc ReviewSubtitle(ReviewSubtitleRequest) returns (ReviewSubtitleResponse);
  // Deletes the file and its row under the library lock; history subtitle_deleted.
  rpc DeleteSubtitle(DeleteSubtitleRequest) returns (DeleteSubtitleResponse);
}
```

Private surface only (`docs/authentication.spec.md` `[CT-1]`). Preserve its public-listener
allowlist check (`[VC-2]` in that spec). `SearchSubtitles` takes a `media_file_id`. It never runs
translation or enables an alert. Validate, Review and Delete take a `subtitle_file_id`; each
resolves its sidecar and owning video from the catalog, never from a caller-supplied path.
`CheckSubtitle` checks the current bytes and returns the persisted verdict or an error.

`GetMovie` and `GetSeries` carry each file's missing wants and, per sidecar, its `id`, verdict and
generation. Return the full `library.FileIdentity` from a fresh stat only if the regular file
matches the row's catalog identity (`[CT-1]`). Otherwise omit the generation. Review and Delete
require the displayed generation. Keep all 64 bits across the browser round trip, including
nanosecond mtime. Do not convert those fields to JavaScript `number`. Under the catalog lock,
the current file must still match both the row and that generation. Review also requires the
row still `inconclusive`. Delete passes the generation to the journal as its backup identity.
A stale action changes neither bytes, row, history nor issues. See `[CT-4.1]` for `/subtitles` data.

### [CT-6] Hearing-impaired strip

Kind: api · Anchor: `app/backend/internal/core/subtitles/sdh.go#StripHearingImpaired`

```go
// app/backend/internal/core/subtitles/sdh.go

// StripHearingImpaired removes hearing-impaired annotations from a full SubRip subtitle ([KD-9]).
// It returns srt unchanged when it cannot parse it.
func StripHearingImpaired(srt []byte) []byte
```

Formatting tags `<i>`, `<b>`, `<u>` and `<font>` are ignored when matching, and a tag left empty is
removed.

- A span in square brackets is removed anywhere in a line.
- A line wholly in parentheses, after an optional dialogue dash, is removed. Parentheses inside a
  line stay.
- A line made only of `♪`, `♫`, `#` and whitespace is removed. A lyric between them stays.
- A speaker label at the start of a line is removed with its colon. A label holds at least two
  capital letters and only capitals, digits, spaces, `'`, `.` and `-`, and its colon is followed by
  a space.
- An empty line is dropped. A cue that lost a line and keeps one drops that line's dialogue dash.
- A cue left without text is dropped. The others are renumbered from 1 with their timings unchanged.
  If no cues survive, return zero bytes.

## Acceptance

- ~~`[VC-1]` A foreign file wanted only a full `foreign` subtitle.~~
- `[VC-1.1]` With `{native: fr, foreign: en}` and a fixed clock, assert the file-card wants and the
  missing-subtitle issue set for these files. Use a Japanese metadata title overridden to French
  for the first two rows.

  | Current file                                                  | Missing on card    | `missing_subtitle` issues, all `alert: "false"` |
  | ------------------------------------------------------------- | ------------------ | ----------------------------------------------- |
  | Native at 7 days minus 1 second, no forced track              | `fr` forced        | None                                            |
  | Same file at exactly 7 days                                   | None               | None                                            |
  | Foreign with embedded full `eng`                              | `fr` full          | `X.fr.srt`                                      |
  | Foreign with only `X.en.forced.srt`                           | `en` and `fr` full | `X.en.srt` and `X.fr.srt`                       |
  | Foreign with a hearing-impaired `X.en.sdh.srt` and `X.fr.srt` | None               | None                                            |
  | Foreign with only an invalid `X.en.srt`                       | `en` and `fr` full | `X.en.srt` and `X.fr.srt`                       |

  With `{native: en, foreign: en}`, a foreign file with no subtitle wants only `en` full.
  The overview lists each file with an issue once, with all its missing languages. Add a full
  `X.en.srt` to the fourth file, scan and rerun. Its `en` issue and card want disappear. Its
  `X.fr.srt` issue keeps its ID and age. Give the last file an eligible `X.fr.srt`, remove its
  probe snapshot and run the job 72 hours after first detection. Preserve both issue IDs, ages
  and `alert: "false"` without calling a provider or translator for them.
  Give a series library ID `7`, TMDB ID `600` and two missing files. The overview and Issues
  links for the second file open `/tv/600` with that file expanded. Home shows one Missing
  subtitles row linking to `/subtitles`, not two individual issues, and counts a video with two
  missing languages once. Seed a legacy video linked
  to E02 and E03. Neither the job nor a card search makes a provider request for that file.
  It contributes no missing issue or translation attempt. — demonstrates `[SO-1]`

- `[VC-2]` A stub provider and checker produce these traces for a missing `en` want:

  | Ranked outcomes                                                                           | Download attempts | File and row                                            |
  | ----------------------------------------------------------------------------------------- | ----------------- | ------------------------------------------------------- |
  | C1 invalid, C2 inconclusive, C3 passes with repair, C4 passes                             | C1, C2, C3        | C3's repaired bytes, origin `provider`, C3 id, `passed` |
  | C1 discovers quota during download, C2 and C3 from another account are invalid, C4 passes | C1, C2, C3        | None. Issue stays open.                                 |
  | C1 inconclusive, C2 check errors, C3 passes                                               | C1, C2            | C2's unrepaired bytes, origin `provider`, C2 id, `NULL` |

  In the first trace, insert the same driver key as C1 between C1 and C2 under another account.
  It is skipped without consuming an attempt. Only invalid candidates enter the blocklist, with
  one `subtitle_blocklisted` event per insertion. A publication writes one `subtitle_downloaded`
  event. The error row raises no unverified issue. In a search with two full candidates reaching
  timing, assert one detector batch across both. A search where every candidate fails Shape
  never starts the detector. Race two invalid verdicts for one key on different videos. Expect
  one blocklist row and one event. In a separate run, block the key after download but before
  a passing install. Expect no installation or download event. Start file-card Search while the
  job is checking a passing candidate for the same video. After the job installs it, the waiting
  Search makes no second provider call. — demonstrates `[SO-2]`, `[SO-3]` and
  `docs/subtitles/checks.spec.md` `[SO-1]`

- `[VC-3]` In a series, let a job alert on E01's missing subtitle (72 hours, no source).
  Validate E02's external `X.en.srt` as invalid. Its bytes remain and both issues are open.
  Run Search for E02 only. The new bytes and provider row replace the invalid one.
  The E01 issue keeps its id, `first_seen_at` and
  `alert: "true"`. Repeat with that sibling dismissed and already notified. Its dismissal and
  notification timestamps survive and Telegram sends nothing for it. Validate the provider row
  as invalid and check its provider key is now blocked. Separately, replace a provider sidecar
  with a different inode of identical size and mtime. Scan before Validate in one run and
  Validate directly in another. Both store `external` with no provider key. An `invalid` verdict never blocks the old key. Edit an external sidecar after
  a scan, Validate it as invalid, then scan: the verdict and the missing want persist.
  — demonstrates `[SO-3]`
- ~~`[VC-4]` A foreign-language switch kept the alerted issue's ID and reset its alert.~~
- `[VC-4.1]` At 72 hours minus 1 second from first detection, the job neither translates nor alerts.
  At 72 hours, a provider hit still wins over a usable source. For a different file with no hit,
  a successful translation writes a trusted row and clears the issue. Delete only the translated
  sidecar. The new issue starts with `alert: "false"` even though translation history exists.
  At 72 hours, Search on the file card neither translates nor enables the alert, and Telegram
  still sends nothing.
  At the first scheduled run at or after 72 hours, the translator is not called again and the
  job sets `alert: "true"`. A due want with no source follows the same
  alert path, preserving its issue id and `first_seen_at`. Telegram sends each on the next poll
  and follows its existing reminder schedule. In the queued-send harness, set the stored `alert`
  of a queued missing-subtitle issue to `"false"` during an earlier send without changing its ID
  or `first_seen_at`. Telegram neither sends nor marks the queued issue notified. Change only its
  `language` instead: the queued message names the new language. With native `en`, switch the
  foreign language from `en` to `de` on an alerted `en` issue whose video has a French source.
  The `en` issue keeps its id and `alert: "true"`. A new `de` issue starts with
  `alert: "false"`, and once due the job translates `de` without retrying `en`.
  — demonstrates `[SO-4]`
- `[VC-5]` In the file-card browser test, clicking Search calls the service for that file and shows
  its returned row. Validate shows the returned verdict. An `inconclusive` row shows Accept and
  Reject. Delete displays the full path and sends no request until confirmed. Use inode
  `9007199254740993` and mtime `1700000000000000001` ns. The request preserves both exactly.
  After success, the card shows the missing want instead of the deleted row. — demonstrates `[SO-5]`
- `[VC-6]` A completed download of a Japanese movie holds `X.mkv`, `X.en.srt` with 12 cues over a
  2-hour runtime, and `X.de.srt` with a full shape. The import publishes the video and
  `<stem>.de.srt` with verdict `NULL`, does not publish `X.en.srt`, and calls no speech sampler.
  The video is not held for Retry, and the next search reports `en` missing. — demonstrates
  `[SO-3]`
- `[VC-7]` A stub checker returns `inconclusive` for C2 with a drift repair, `inconclusive` for C3
  and C4 without a fit, and `passed` for C5. A search run downloads C2, C3 and C4, writes C2's
  repaired bytes as `<stem>.en.srt` with verdict `inconclusive`, blocklists nothing, clears the
  `missing_subtitle` issue and reports one `unverified_subtitle` issue naming the subtitle path.
  `ReviewSubtitle` accept stores `passed` and clears it. For a second movie in the same state,
  reject stores `invalid`, adds C2 to `subtitle_blocklist`, reopens `missing_subtitle`, and the
  next search writes C5 over the file with verdict `passed`. — demonstrates `[SO-6]`
- `[VC-8]` A unit test of `StripHearingImpaired` removes the cue `[DOOR SLAMS]`, the cue
  `<i>[music playing]</i>` and the cue `♪ ♪`. It turns `JOHN: Get down!` into `Get down!` and the
  cue `- (gasps)` / `- Who's there?` into `Who's there?`. It keeps `I (sort of) know` and
  `♪ Hey Jude ♪`, renumbers the cues from 1 and keeps every timing. A search run whose candidate is
  hearing impaired passes the stripped bytes to the stub checker, and writes them as
  `<stem>.en.srt` with `hearing_impaired = false`. In hardlink mode on one filesystem, import
  `X.en.sdh.srt` with annotations. The stripped `<stem>.en.srt` has a different inode. The source
  keeps its bytes. With a plain `X.en.srt` beside it, publish only the plain file. `X.de.forced.srt`
  holding `[SIGN: Exit]` retains its bytes and inode. With an extracted plain `en` track and a
  torrent `X.en.sdh.srt`, the video and the extracted `<stem>.en.srt` publish without a Retry
  issue. — demonstrates `[SO-7]`
- `[VC-9]` Start a provider search at file age 7 days minus 1 second for a forced want. Advance
  the clock to exactly 7 days before the result returns. Neither a pass nor an invalid result
  writes a file, blocklist key, event or issue.
  Pause Search after checking a candidate. In separate runs, replace the video before
  resuming with a `passed` or an `invalid` verdict. No stale sidecar, row, history or blocklist
  entry is written. Remove the title while its search is paused before staging. The removed
  title's issue scopes are not recreated. Interrupt another removal after its catalog delete. The
  next scheduled run clears both of its scopes. With the video unchanged, swap an invalid
  destination for another inode of identical size and mtime. Do this once after Validate but
  before backup planning and once after planning. In both cases the new occupant survives and
  no download history is written. Inject a failed catalog commit after an install over a matching
  invalid destination, for a want 72 hours old with an eligible translation source. The journal
  restores the previous bytes and row and no download history remains. The run calls no
  translator and leaves `alert: "false"`. Confirm Delete, and Accept on an `inconclusive` row,
  from an old card after the sidecar is replaced at the same path with the same row ID, size and
  mtime. Both reject the request and preserve the replacement and its row. For
  a current confirmation, inject a failed delete commit and assert the sidecar is restored and
  no delete event is written. Crash after the backup rename and restart, once before catalog
  commit and once after commit but before cleanup. The first recovery restores the file and
  row without an event. The second leaves both absent with exactly one delete event. A second
  restart changes neither result. — demonstrates `[SO-3]`, `[SO-5]`
- `[VC-10]` Apply the migration on PostgreSQL with an existing sidecar and a sealed `plex.link`.
  The existing value survives. Plain JSON fails the database check for both credential keys.
  The sidecar's device and inode start `NULL` and
  the card has no generation. Scan without changing size or mtime. Both columns now match the
  file and the card returns its generation. After marking the file `invalid`, change only the
  stored device to simulate a remount. Search cannot replace it. The next complete scan records
  the current device and clears `invalid`. In a separate detail read, pause after reading the row
  and install a different inode with the same size and mtime before the stat. The old row must
  not carry the new generation. — demonstrates `[SO-3]`, `[SO-5]`

- `[VC-11]` Start the server with a local detector and fixture HTTP responses. With an enabled
  account, file-card Search reaches the provider. Age the missing issue past 72 hours and enable
  Google web. The job searches again and installs the translation after an empty result.
  Validate on the original sidecar invokes the detector with the configured model.
  — demonstrates `[SO-1]`, `[SO-4]` and `[SO-5]`

## Caveats

- `[C-1]` Implementation updates the notifier's due and pre-send predicates and amends
  `docs/notifications.spec.md` `[CT-2]` and `[NG-3]` alongside them. Keep `TestIssueReminderTrace`
  and `TestQueuedIssueDismissedDuringEarlierSendIsNotSent` passing. Render the message from the
  same fresh row the gate reads. `[VC-4]` proves the new gate.
- `[C-2]` Import strips full SubRip bytes and calls Shape after media preparation and before the
  client gate (`docs/importing.spec.md` `[CT-2]`). Measure presentation runtime under
  `docs/subtitles/checks.spec.md` `[CT-1]` on the staged MP4 after a rewrite and the validated
  input otherwise. `transcoding.Prepared` does not carry duration.
  Log and skip a shape-invalid sidecar without holding its video. A runtime read error follows
  the preparation failure path, not the invalid verdict path. Published torrent sidecars keep
  origin `external` and verdict `NULL`. A shape check does not establish sync.
- ~~`[C-3]` Changing the foreign language changes `params.language` on an open issue for the same
  path and resets `alert` to `"false"`. Its age, dismissal and notification state are retained
  (`docs/tasks.spec.md` `[KD-9]`, `TestReconcileReplacesIssueParams`). Translation history is still
  keyed by video ID and target language, not by the issue.~~
- `[C-3.1]` Each missing full want has its own issue, keyed by the sidecar path it awaits. Changing
  the foreign language deletes the old language's issue unless that language is still wanted, and
  opens one for the new language with a new `first_seen_at` and `alert: "false"`. A retained issue
  keeps `alert` only while its `media_file_id` is unchanged. Translation history is still keyed by
  video ID and target language, not by the issue.
- `[C-4]` The following contracts share subtitle behavior.

  | Owner                                                  | Required follow-through                                                                                                                    |
  | ------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------ |
  | `docs/library/library.spec.md` `[NG-4.1]`              | Invalid files do not raise a separate issue.                                                                                               |
  | `docs/library/scan.spec.md` `[CT-3]`                   | Backfill identity and detect changes per `[CT-1]` and `[C-5]`.                                                                             |
  | `docs/importing.spec.md` `[CT-2]`, `[C-9.1]`, `[C-11]` | Apply `[C-2]` and `[C-6]` in staging and store installed identities (`[CT-1]`).                                                            |
  | `docs/importing.spec.md` `[CT-4]`                      | A deletion has backups but no installs. `[VC-9]` exercises rollback and recovery.                                                          |
  | `docs/transcoding.spec.md` `[C-6]`                     | Check catalog identity before backing up an occupied sidecar. Store the extracted file's identity and clear provider identity and verdict. |
  | `docs/tasks.spec.md` `[CT-5]`                          | Add both subtitle fix links.                                                                                                               |
  | `docs/home.spec.md` `[KD-12]`, `[C-6]`                 | Collapse `missing_subtitle` issues into the Missing subtitles row and drop `[C-6]`.                                                        |
  | `docs/mockups/index.html`                              | Show Accept and Reject before building the card (`docs/styling.spec.md`).                                                                  |

- `[C-5]` On an external identity change (`[CT-1]`), scan resets `verdict` to `NULL`.
  Both scan and Validate discard the old provider key and set a changed `provider` row to
  `external` before attributing any verdict. Validate stores the new verdict only if its inputs
  remain unchanged (`docs/subtitles/checks.spec.md` `[PI-2]`). Keep
  `TestPublicationRollsBackCommitRejectedByPostgres` and
  `TestPublicationNeverReplacesAnUnplannedDestination` passing.
- `[C-6]` Stage changed torrent bytes as a new file even in hardlink mode. For unchanged bytes,
  retain the existing import mode. An extracted sidecar wins over a torrent sidecar whose
  normalized path matches its own, so a stripped `.sdh` file never collides with it. Among
  torrent sidecars that pass the import filter, a plain file wins over `.sdh` normalized to its
  path. Other collisions still fail as in `docs/importing.spec.md` `[C-11]`.

- ~~`[C-7]` The daily job only reconciles wants locally until external checks pass.~~
- `[C-7.1]` The server uses saved provider and engine settings. No provider account is seeded
  and both engine priorities default to zero. An enabled provider can receive scheduled and
  file-card searches. Only scheduled fallback sends cue text to enabled translation engines.
  An unregistered driver is not an empty search. Missing speech tooling is a check error, not
  a verdict. See `docs/subtitles/providers.spec.md` `[C-1]` and `[C-2]`,
  `docs/subtitles/checks.spec.md` `[C-5.1]` and `docs/subtitles/translation.spec.md` `[C-1]`
  and `[C-2]` for deployment checks.
