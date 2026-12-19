---
title: Transcoding downloads and library files
status: amended
author: Antoine Bouteiller
date: 2026-12-09
module:
  - app/backend/internal/core/transcoding
  - app/backend/internal/core/library
  - app/backend/internal/database/migrations
  - app/backend/cmd/armadarr
  - app/backend/internal/integrations/ffprobe
  - app/backend/internal/integrations/ffmpeg
related:
  - docs/importing.spec.md
  - docs/library/library.spec.md
  - docs/library/catalog.spec.md
  - docs/library/scan.spec.md
  - docs/database_schema.spec.md
  - docs/tasks.spec.md
---

## Why

Autoscan normalizes media after Radarr or Sonarr imports it. Armadarr needs the same media
preparation **before** import: copy playable streams into MP4, convert only the audio that needs
it, and extract selected subtitles. The download stays intact for seeding or retry. Existing
library files need the same rules, but the library scan has already inspected their streams.

- `[G-1]` Give the importer either an unchanged conforming file or validated outputs it may publish.
- ~~`[G-2]` Normalize existing library files in a separate daily task. Use the probe data already in the database to decide what needs work.~~
- `[G-2.1]` Normalize existing library files in a separate daily task. Use the probe data already in the database to decide what needs work, and record whether transcoding is pending.
- `[NG-1]` This does not require Autoscan's arr webhooks, Telegram command, Plex traversal, rename calls or passed-path registry. Subtitle quality checks are not part of transcoding.

## Design

- `[PI-1]` Decide from the actual streams, not the extension alone, the release name or a previous file at the same path.
- `[KD-1]` Follow the [Autoscan implementation at `49ad6f7`](https://github.com/antoine-bouteiller/autoscan/tree/49ad6f7d12d3bce9a369f56c0437ae2bcd411011/src/features/transcoding/services): copy video, select audio, extract subtitles, validate output. Use the title's original language and Armadarr's configured native and foreign languages (`docs/library/catalog.spec.md` `[CT-10]`), not hard-coded French and English. Intentional differences from Autoscan: an unlabelled track must still meet its codec tier, so an unlabelled AAC beats an earlier unlabelled DTS; subtitles are classified by title **and** probe disposition; an input with no eligible video fails; the container, not only the extension, decides `unchanged`; every selected audio track gets an explicit language tag; commentary is excluded; `mov_text` subtitles are extracted like SubRip and ASS.
- `[KD-2]` Run one FFmpeg job at a time and coalesce duplicate submissions with the same source identity and language rules. Compute the verdict from a normalized probe snapshot. A download has no catalog row yet; probe it without inserting one. For a library file, a missing snapshot means undecided, never passed (`docs/database_schema.spec.md` `[KD-21.1]`).

## Outcome

- `[SO-1]` Conforming MP4s need no rewrite. Other eligible inputs produce a probed MP4 and selected SRT sidecars without re-encoding the video. — demonstrated by `[VC-1]`, `[VC-2]`
- `[SO-2]` Failed preparation leaves the download available for retry and hands nothing to the importer for publication. — demonstrated by `[VC-3]`, `[VC-6]`
- ~~`[SO-3]` The daily task finds nonconforming library files without running `ffprobe` across the library. Successful normalization keeps the catalog file's identity. — demonstrated by `[VC-4]`, `[VC-5]`~~
- `[SO-3.1]` The daily task finds nonconforming library files and records whether transcoding is pending without running `ffprobe` across the library. Successful normalization clears pending and keeps the catalog file's identity. — demonstrated by `[VC-4.1]`, `[VC-5]`
- `[SO-4]` A failed library rewrite is one issue until a rewrite succeeds or its catalog row is gone. — demonstrated by `[VC-7]`

## Contracts

### [CT-1] Prepare one matched video

Kind: boundary · Anchor: `app/backend/internal/core/transcoding/prepare.go#Prepare`, `app/backend/internal/core/transcoding/worker.go#Submit`

`transcoding` API. An error returns no publishable result.

```go
type Sidecar struct {
	Path, Language          string
	Forced, HearingImpaired bool
}

type Prepared struct {
	StagedMP4 string // empty: publish the unchanged source
	Snapshot  ffprobe.Snapshot
	Sidecars  []Sidecar
}

func (p *Preparer) Prepare(ctx context.Context, src *os.File, snapshot ffprobe.Snapshot, plan StreamPlan, stage *os.Root) (Prepared, error)
```

```text
cmd/armadarr → one worker, first in first out, for imports and daily library submissions
queue key    = (logical source, expected (device, inode, size, mtime_ns), original/native/foreign languages)
enqueue      → coalesce identical work until its terminal outcome; queue descriptors, not open files
               a coalesced submitter gets the preparation outcome, never another publisher's stages,
               and publishes nothing; its own next pass rechecks credit and retries a failed install
dequeue      → open confined, seekable source; reject changed identity
               library file: re-probe the open file and recompute the plan before any work
unchanged    → return source snapshot; no FFmpeg
rewrite      → create operation-owned stages; run plan; validate outputs (below)
success      → pass output paths and output snapshot to publisher; queue admission is not success
shutdown     → cancel and reap FFmpeg; discard preparation scratch, not a pending install
restart      → rediscover downloads from queue snapshot, library candidates on next daily run
```

Output validation: the probed MP4 has exactly the planned video and audio tracks, in plan order, with the planned codecs and normalized languages, and its duration is within 1 s of the source's. A missing duration on either side fails. Every planned SRT exists, parses and has at least one cue. Anything else fails preparation.

Imports use `docs/importing.spec.md` `[CT-2]`. Library rewrites use `[CT-3.1]`. Both leave filesystem recovery to `docs/importing.spec.md` `[CT-4]`.

### [CT-2] Stream selection and FFmpeg mapping

Kind: type · Anchor: `app/backend/internal/core/transcoding/select.go#Select`, `app/backend/internal/integrations/ffmpeg/ffmpeg.go#Write`

```go
type AudioMap struct {
	Input    int    // absolute input stream index
	Codec    string // "copy" or "aac"
	Language string // output tag for the selected track
}

type SubtitleMap struct {
	Input                   int
	Language                string
	Forced, HearingImpaired bool
}

type StreamPlan struct {
	Rewrite   bool
	Video     []int // input indices, all copied
	Audio     []AudioMap
	Subtitles []SubtitleMap // each produces a separate SRT
}

func Select(ext string, snapshot ffprobe.Snapshot, original string, languages library.Languages) (StreamPlan, error)
```

```text
languages := normalize ISO 639-1 and 639-2/B or /T (de = ger = deu); missing or und := unlabelled
             other unrecognized tags := neither original nor a configured language
video     := input video tracks except MJPEG, PNG, GIF; fail if empty
audio     := exclude tracks titled as commentary; compatible := AAC | AC-3 | E-AC-3
  original track: first match in highest nonempty tier, in input order
    original compatible > unlabelled compatible > original other > unlabelled other
  dubs: for each distinct native/foreign language other than original, tagged compatible > tagged other
  copy compatible tracks; encode other selections to AAC; fail if none selected
  tag every selected audio track with its normalized language's ISO 639-2/B code (-metadata:s:a:N)
  an unlabelled selection takes the original language

subtitles := SubRip, ASS or mov_text; use titles and probe flags for forced/SDH
  original == native: one forced native track, if present
  otherwise: one full track per distinct foreign/native language; non-SDH > SDH
             unlabelled text is the last fallback for foreign
  extracted SRT: forced if flagged, or if duration > 0 and (cues/min < 3 or screen time/runtime < 0.15)
                 this names the sidecar only; selection never reads it (Autoscan behavior)

unchanged := extension .mp4 AND container is mov,mp4,m4a,3gp,3g2,mj2 AND no extraction
             AND every video and audio track is kept and copied
             AND every audio tag already is its selected language's ISO 639-2/B code
rewrite   := otherwise; map only selected video and audio to MP4; fail if muxer rejects a stream
```

FFmpeg reports QuickTime and MP4 as the same `format_name`, so a QuickTime file named `.mp4` counts as MP4. Normalize tags with the scan's sidecar rule (`sidecarLanguage` in `app/backend/internal/core/library/scan_fs.go`) rather than a second table. Unselected subtitles alone do not force a rewrite. Extracted sidecars get origin `extracted` (`docs/database_schema.spec.md` `[CT-9]`); extraction does not change subtitle wants. Commentary exclusion belongs to Armadarr (`docs/library/library.spec.md` `[NG-5]`).

Example: `original=ja`, `native=de`, `foreign=it`.

```text
input    0 H.264 | 1 Japanese commentary AAC | 2 German AC-3 | 3 Japanese DTS | 4 German ASS
MP4 argv -map 0:0 -map 0:3 -map 0:2 -c copy -c:a:0 aac -metadata:s:a:0 language=jpn -metadata:s:a:1 language=ger
SRT argv -map 0:4 -c:s srt
output   H.264 (copy) | a:0 Japanese AAC | a:1 German AC-3 (copy) | separate German SRT
```

`-map` addresses **input** indices; codec and language options address **output** ordinals. `Track.Index` is the absolute input index because `integrations/ffprobe` keeps it while dropping attachment and data streams. Resolve `ffmpeg` on PATH at startup, as `cmd/armadarr` does for `ffprobe`. `integrations/ffmpeg` and `integrations/ffprobe` bind the validated descriptor to stdin, rewind it before each pass, and read it as input `fd:` with the input option `-protocol_whitelist fd`, so a demuxer cannot open any other path. `integrations/ffprobe` moves from `-protocol_whitelist file -i /dev/stdin` to the same form. Outputs are named after the input and keep the `file` protocol. FFmpeg disables keyboard interaction for that input name. Exit zero alone does not validate the stages.

~~`[CT-3]` Daily discovery queued rewrites without storing a transcode decision.~~

### [CT-3.1] Daily library task

Kind: boundary · Anchor: `app/backend/internal/core/transcoding/library.go#discover`, `app/backend/internal/core/library/transcode_publish.go#FinishTranscode`

```sql
ALTER TYPE task_name ADD VALUE IF NOT EXISTS 'transcoding.library';
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'transcoding.library';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'transcode_failed';
```

```go
manager.Register(tasks.Job{Name: "transcoding.library", Schedule: "30 4 * * *", Run: s.discover})
```

Discovery query (no episode join or input probes; include already decided files):

```sql
SELECT f.id, f.path, f.size_bytes, f.modified_at, f.media_info,
       COALESCE(m.original_language_override, m.original_language,
                s.original_language_override, s.original_language) AS original_language
FROM media_files AS f
LEFT JOIN movies AS m ON m.id = f.movie_id
LEFT JOIN series AS s ON s.id = f.series_id
WHERE f.media_info IS NOT NULL
ORDER BY f.id;
```

Discovery `lstat`s each row's path beneath its root to capture the expected identity; it opens no file. A path that is missing or no longer matches the row's size and modification time is left to `library.scan`.

Issues use source `transcoding.library`, scope the decimal `media_files.id`, subject the file path and reason `transcode_failed` (`docs/tasks.spec.md` `[KD-7]`). Discovery writes through its run's `Report`. The worker writes through a `Reporter` bound to the same source, under the catalog lock, and only while the row exists.

Under the catalog lock, discovery rechecks the row (`checkTranscodeRow`) and file identity as
in `ReconcileTranscodeDecision`. It stores `transcode_pending` only if the value changes.

| Per visited file                                 | Pending after discovery | Discovery issue and queue action             | Worker outcome                               |
| ------------------------------------------------ | ----------------------- | -------------------------------------------- | -------------------------------------------- |
| `Select` fails                                   | `false`                 | reconcile the scope to that one issue        | —                                            |
| `plan.Rewrite` is false                          | `false`                 | reconcile the scope empty                    | —                                            |
| `plan.Rewrite` is true                           | `true`                  | enqueue; leave the scope to the worker       | success: reconcile empty; failure: one issue |
| Stored scope whose row no longer exists          | —                       | `Handle.Clear` the scope at the end of a run | —                                            |
| Row skipped: `NULL` snapshot or changed identity | unchanged               | leave the scope untouched                    | —                                            |

Enqueueing is admission only: discovery opens no file and starts no encode. `NULL` snapshots stay undecided for `library.scan`. The worker checks the selected row, path and stat before using a snapshot. Under the catalog lock it rechecks identity and languages, installs the validated stages via `docs/importing.spec.md` `[CT-4]`, and attaches extracted sidecars in the transaction below. It never writes through a hardlinked inode or records `imported`.

```sql
UPDATE media_files
SET path = $2, size_bytes = $3, modified_at = $4, media_info = $5, transcode_pending = false
WHERE id = $1 AND path = $6 AND size_bytes = $7 AND modified_at = $8
RETURNING id;
```

`FinishTranscode` and `SaveUnchangedTranscode` both use `UpdateTranscodedFile`. A worker failure
leaves the flag untouched. Require one updated row or roll back. Keeping `id` preserves episode links. The rewrite changes only the extension and never rerenders the stem, so existing sidecar paths stay valid. An extracted sidecar replaces an existing sidecar of the same file at the same name, through the journal's backups. Its `subtitle_files` row is updated in place to origin `extracted`, with its language, flags, size and modification time; once the subtitles migration adds them (`docs/database_schema.spec.md` `[CT-9]`), this write also clears the provider fields and `verdict`. ~~This should not occur: the subtitles feature wants no subtitle that an embedded track already covers.~~ Subtitle work is held while a rewrite is pending (`docs/subtitles/subtitles.spec.md` `[CT-2.2]`). A rewrite can still replace a sidecar already on disk. Compare stored mtimes at PostgreSQL precision (`docs/library/scan.spec.md` `[C-7]`). The schedule uses server local time (`docs/tasks.spec.md` `[KD-2.1]`).

## Acceptance

- `[VC-1]` A Japanese MKV contains H.264, an MJPEG video stream (a cover), Japanese DTS, an AAC track titled `German Commentary` (`ger`), German AC-3 tagged `de`, Italian AAC, English AAC and Italian ASS. With `native=de` and `foreign=it`, the staged MP4 has the same H.264 packet payloads, then Japanese AAC, German AC-3 and Italian AAC in that order, tagged `jpn`, `ger` and `ita`. The cover, commentary and English audio are absent. The Italian subtitles are a separate SRT whose cue text and timestamps match the source's. The source remains byte-identical. In another run, a stream the snapshot drops precedes the selected audio, and the MP4 holds the same tracks. — demonstrates `[SO-1]`
- `[VC-2]` A native German title with German AAC tagged `ger` and no subtitles in an MP4 returns `unchanged` without starting FFmpeg. The same video and audio in MKV with a forced German SubRip track and a full Italian track yield only the German forced sidecar. Matroska bytes named `.mp4` are rewritten. A Japanese title with `native=foreign=de`, Japanese AAC, German AC-3, a full German SDH SubRip track and a full German SubRip track yields one German dub and one non-SDH full German sidecar. A Japanese title with Japanese DTS before an unlabelled AAC copies the AAC, tagged `jpn`, and drops the DTS. An extracted SRT just below 3 cues per minute is named forced; one at exactly 3 cues per minute and 15 % screen time is not. — demonstrates `[SO-1]`
- `[VC-3]` Have FFmpeg exit successfully, in separate runs, with output containing video but no audio, with output holding only the first 10 s, with the planned audio tracks swapped, with an audio language tag missing, with an extra audio track, and with an empty planned SRT. Each preparation fails, returns no publishable files, and leaves the source unchanged. A subsequent submission can retry it. — demonstrates `[SO-2]`
- ~~`[VC-4]` Run the daily task with a conforming MP4, a file with no snapshot, and a nonconforming MKV shared by two episodes. Only the MKV enters the worker, once. Discovery invokes `ffprobe` zero times. Right after the commit, before any scan, the MP4 has replaced the MKV, its file ID, both episode links and its sidecars are unchanged, and its row holds the output's size, modification time and snapshot. A library scan then leaves that row unchanged. No `imported` event is written. A second daily run, with no scan in between, queues nothing. — demonstrates `[SO-3]`~~
- `[VC-4.1]` Run the daily task with a conforming MP4, a file with no snapshot, a file whose `Select` fails, and a nonconforming MKV shared by two episodes. Start all four pending. Discovery invokes `ffprobe` zero times. It clears pending for the conforming MP4 and the `Select` failure and leaves it set for the unprobed file and the MKV. Only the MKV enters the worker, once. Right after the commit, before any scan, the MP4 has replaced the MKV, its file ID, both episode links and its sidecars are unchanged, and its row holds the output's size, modification time and snapshot with pending cleared. A library scan then leaves that row unchanged. No `imported` event is written. A second daily run, with no scan or rule change in between, queues nothing and updates no file rows. Change the language rules so discovery finds a rewrite on a previously decided file; discovery sets pending again. — demonstrates `[SO-3.1]`
- `[VC-5]` In separate runs, after discovery but before dequeue, while the worker is staging output, and between the worker's last identity check and the backup rename, replace the selected MKV at the same path with a different file of the same size and modification time. The worker does not install against the new file or save the stale snapshot, the new file stays at the path, and the row keeps its path, size, time and snapshot. — demonstrates `[SO-3.1]`
- `[VC-6]` Submit the same nonconforming file twice while its worker is active, then interrupt FFmpeg after it creates a partial MP4. Only one preparation starts. Neither submission publishes the partial file. Rediscovering the unchanged source after restart can complete preparation. In another run the first preparation finishes: the duplicate receives its outcome without a second FFmpeg run and installs nothing, and the file is installed once. In a third run the install after a successful preparation fails; the next submission prepares and installs it. — demonstrates `[SO-2]`
- `[VC-7]` Library rewrites of A, B and C fail, so each has one `transcode_failed` issue. A second discovery run requeues A and keeps its issue until the worker succeeds, which clears it. Delete B; after the next scan and discovery run, B has no issue. C's snapshot becomes `NULL` after a failed probe; after the next discovery run, C's issue remains. A file whose `Select` fails has one issue after discovery, and a conforming file has none. — demonstrates `[SO-4]`

## Caveats

- ~~`[C-1]` `docs/library/scan.spec.md` `[CT-2]` stores stream metadata but not duration. Duration is not needed to decide whether the file needs work. `integrations/ffprobe` gains a read of `format=duration`, which `Prepare` calls on the source and output of every rewrite for output validation and SRT classification; `Snapshot` and `media_info` do not gain the field. Do not add a persisted pass flag.~~
- `[C-1.1]` `docs/library/scan.spec.md` `[CT-2]` stores stream metadata but not duration. Duration is not needed to decide whether the file needs work. `integrations/ffprobe` gains a read of `format=duration`, which `Prepare` calls on the source and output of every rewrite for output validation and SRT classification; `Snapshot` and `media_info` do not gain the field. The persisted pending flag records the last decision; it does not replace stream selection.
- `[C-2]` One worker serves imports and library rewrites in arrival order. A completed download queued behind a daily backlog waits for that backlog to finish.
- `[C-3]` Output validation compares container durations. An input whose dropped streams run more than 1 s past every selected stream fails preparation and stays one `transcode_failed` issue.
- `[C-4]` With FFmpeg 9.0.2, `-protocol_whitelist fd -i fd:` reads a seekable MP4 whose `moov` follows its media, refuses an `ffconcat` input's nested open, and leaves the output on the `file` protocol. Without explicit `-metadata:s:a:N language=…`, copying an MKV track tagged `de` into MP4 drops its language. Both were observed in a local run; `[VC-1]` and `[VC-3]` keep them true.
- `[C-5]` A library rewrite keeps the stem, so a name rendered from MediaInfo tokens before the rewrite, such as `DTS`, stays stale. Imports render from the prepared output (`docs/importing.spec.md` `[CT-5]`).
- `[C-6]` An occupied extraction destination is replaceable only if a sidecar row for that video owns the path and the regular file matches its stored identity (`docs/subtitles/subtitles.spec.md` `[CT-1]`). The journal rechecks the full observed identity before backup. The `[CT-3.1]` update records the installed sidecar's identity and clears `provider`, `provider_subtitle_id` and `verdict`.
- ~~`[C-7]` A rewrite drops every embedded subtitle track; the selected text tracks survive as extracted sidecars. Image-based tracks such as PGS cannot become SRT, so a subtitle want they met (`docs/database_schema.spec.md` `[KD-17]`) reads as missing after the rewrite and goes to the subtitles job.~~
- `[C-7.1]` A rewrite drops every embedded subtitle track; the selected text tracks survive as extracted sidecars. Embedded tracks, including image-based tracks such as PGS, never meet a want, even in a file that needs no rewrite (`docs/subtitles/subtitles.spec.md` `[KD-2.1]`).
