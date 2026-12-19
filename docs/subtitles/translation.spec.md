---
title: Subtitle Translation
status: amended
author: Antoine Bouteiller
date: 2026-12-14
module:
  - app/backend/internal/core/subtitles/translate
  - app/backend/internal/core/settings
  - app/backend/internal/services/subtitletranslation
  - proto/armadarr/v1/subtitle_translation.proto
  - app/frontend/src/features/subtitle-translation
related:
  - docs/subtitles/subtitles.spec.md
  - docs/subtitles/providers.spec.md
  - docs/database_schema.spec.md
  - docs/authentication.spec.md
  - docs/project_foundation.spec.md
  - docs/localization.spec.md
  - docs/subtitles/checks.spec.md
---

## Why

Some videos have no provider result in the wanted language but have a sidecar in another
language. A translation reuses that sidecar's timing. It must not inherit an invalid or unverified
fit, and a failed attempt must not consume the one successful translation allowed for a video
and target language.

## Design

| Decision            | Choice                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| ------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| ~~`[KD-1]` Source~~ | ~~Select a non-forced SubRip sidecar of the same video in another language. Exclude `invalid`, `inconclusive`, unreadable and unparseable files, and files with no cues after stripping. Among the eligible files, sort by `passed` ahead of `NULL`, native language first within each verdict, shorter path first, then lexical path. Do not use embedded tracks.~~                                                                                                                |
| `[KD-1.1]` Source   | Select an eligible non-forced SubRip sidecar of the same video in a language other than the target, using the ranking below. Exclude embedded tracks, `invalid` or `inconclusive` rows, unreadable or unparseable files, and files with no cues after stripping. The configured native language adds no preference.                                                                                                                                                                 |
| `[KD-2]` Output     | The caller strips each source once under `docs/subtitles/subtitles.spec.md` `[KD-9]` and passes the selected stripped bytes to `File`. Translate only the surviving cue text. Publish under the umbrella file contract with origin `translated`, verdict `NULL` and no provider identity. Do not run the timing checker on the result.                                                                                                                                              |
| `[KD-3]` Once       | A committed `subtitle_translated` event keys success by `(media_file_id, target language)`, with JSON data such as `{"media_file_id":42,"language":"en","source_path":"/media/X.fr.srt"}`. Publish the file, row and event together (`docs/subtitles/subtitles.spec.md` `[CT-3.2]`). Under the catalog lock, recheck that no success exists and that the source is still the same file, with the bytes read and an eligible row. A failed or stale attempt does not record success. |
| `[KD-4]` Engines    | Google Translate web (unofficial and keyless) and the Gemini Developer API. The operator sets both priorities and the Gemini model and key on `/settings/subtitles` (`[CT-4]`). Advance to the other engine only for quota, rate limit or an explicit Google web traffic challenge.                                                                                                                                                                                                 |

Source ranking in `[KD-1.1]` (apply each row only when earlier rows tie):

| Priority | Prefer                                                                                                                     |
| -------- | -------------------------------------------------------------------------------------------------------------------------- |
| 1        | `passed` over trusted or unchecked (`NULL`)                                                                                |
| 2        | The title's effective original language, including a configured title override (`docs/library/catalog.spec.md` `[KD-9.1]`) |
| 3        | Any origin other than `translated` over `translated`; do not infer machine translation from other signals                  |
| 4        | Shorter path, then lexical path                                                                                            |

## Outcome

- ~~`[SO-1]` Fallback uses an eligible sidecar of the same video. Its result preserves the timing
  and line structure of the stripped source. A stale source cannot publish.~~
- `[SO-1.1]` Fallback uses the highest-ranked eligible sidecar of the same video without a native
  language preference. Its result preserves the stripped source's timing and line structure. A
  stale source cannot publish. — demonstrated by `[VC-1]`, `[VC-2.2]`
- ~~`[SO-2]` Failed and deferred wants kept their issues unalerted.~~
- `[SO-2.1]` The job attempts translation for at most three wants per run. Failed and deferred
  wants open no issue and can be retried next run. — demonstrated by `[VC-3.1]`
- `[SO-3]` Translation starts with the first enabled engine not limited this run. Only a limit
  permits failover. All of a subtitle's text comes from one engine. — demonstrated by `[VC-4]`, `[VC-5]`
- ~~`[SO-4]` With no engine enabled, a due want with a source enabled its issue's alert.~~
- `[SO-4.1]` The operator enables and orders engines on `/settings/subtitles`, and the next run
  uses them without a restart. The Gemini key never returns to the browser. With no engine enabled,
  fallback opens an issue for a due want. — demonstrated by `[VC-3.1]`, `[VC-6]`

## Contracts

### [CT-1] Translator

Kind: api · Anchor: `app/backend/internal/core/subtitles/translate/translate.go#File`

```go
// app/backend/internal/core/subtitles/translate/translate.go
// File translates the stripped SubRip into the target language ([KD-2]).
func File(ctx context.Context, e Engine, stripped []byte, from, to string) ([]byte, error)
```

Use the complete-document grammar of `docs/subtitles/checks.spec.md` `[KD-2]`, not the shape
thresholds. `File` passes the engine one ordered slice of cue texts with LF between lines.
Do not send cue numbers, timestamps or paths. Reject malformed or empty input before the call.
Reassemble with the stripped source's cue numbers and intervals. Require the same line count
**per cue**, no CR and no blank lines. Reparse the entire output. Any error returns no artifact.

~~`[CT-2]` Fallback required an unalerted issue at least 72 hours old and could enable its alert.~~

~~`[CT-2.1]` Fallback did not check whether transcoding was pending.~~

### [CT-2.2] Search fallback

Kind: invariant · Anchor: `app/backend/internal/core/subtitles/translation.go#fallback`

Only the `subtitles.search` job enters this table, after provider exhaustion without a publication
attempt. Require a subtitle-ready video and a still-missing full want (`docs/subtitles/subtitles.spec.md`
`[CT-2.2]`), no open issue for it (including dismissed rows), and
`now >= media_files.added_at + 72h` (`docs/subtitles/subtitles.spec.md` `[KD-5.1]`, `[CT-4.3]`).
An open issue on a ready video does not stop provider search, but its want does not re-enter
fallback. Evaluate top to bottom.

| Condition                                                                             | Result                                                                                                                                                                                     |
| ------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| A committed success exists for this media ID and target, or no eligible source exists | Open the issue without charging an attempt, even if settings are unreadable or the budget is spent.                                                                                        |
| Settings could not be read, opened or validated                                       | Open no issue. Log once per run. Do not treat a configuration error as disabled.                                                                                                           |
| No engine enabled, including an absent setting                                        | Open the issue without charging an attempt.                                                                                                                                                |
| Three wants already attempted this run                                                | Defer without opening an issue.                                                                                                                                                            |
| Otherwise                                                                             | Charge one want before calling `File`. A limit, error, stale result or failed publication writes no success and opens no issue. Success publishes and reconciles without opening an issue. |

A still-missing want deferred or failed here can be retried next run. The budget belongs to
the job, not the title, account or engine. A chain restart on another engine costs no extra want.

Before opening an issue or publishing under the catalog lock, recheck the current video,
subtitle readiness, missing want, absence of an open issue, file age and committed success for
this media ID and target. To open, confirm translation is still impossible: if there is neither a prior success
nor a disabled engine configuration in the run's snapshot, recheck that no eligible source
has appeared. Open by writing that one issue under the same lock, with a new `first_seen_at`.
A row left at the same subject for another video is replaced as a new problem, which clears
its dismissal and notification. Later reconciliations keep the issue
(`docs/subtitles/subtitles.spec.md` `[CT-4.3]`).
For publication, recheck `[KD-3]` against the **original**, unstripped source bytes, file
identity and eligible catalog row. A catalog read failure proves neither absence of history nor
absence of a source.

### [CT-3] Engine configuration and failover

Kind: config · Anchor: `app/backend/internal/core/subtitles/translate/chain.go#NewChain`

```go
type Engine interface {
	Translate(ctx context.Context, from, to string, texts []string) ([]string, error)
}

func NewChain(cfg Config, client *http.Client) (*Chain, error)
```

| Engine               | Configuration when enabled     | Request and ordered result                                                                                                                                                                                                                                                               | Signals that advance the chain                                                                                                               |
| -------------------- | ------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------- |
| Google Translate web | Priority                       | `GET https://translate.google.com/m` with `sl`, `tl` and `q`, once per nonempty cue line. Read the result container; rejoin the lines in cue order.                                                                                                                                      | HTTP 429, an HTTPS redirect to `www.google.com/sorry/…`, or a `captcha-form` in a successful response. Do not follow or solve the challenge. |
| Gemini Developer API | Priority, API key and model ID | `POST https://generativelanguage.googleapis.com/v1beta/models/{model}:generateContent` with `x-goog-api-key`. Send batches of at most 20 cues as data with `responseMimeType: "application/json"` and `responseSchema` for an array of strings (`[C-2]`). Reject an incomplete response. | HTTP 429                                                                                                                                     |

The job supplies distinct ISO 639-1 base codes, not region preferences. A rejected language
pair is a non-limit error. Do not substitute an unrequested dialect.

Priority zero disables an engine. Enabled priorities are distinct positive integers. Lower
numbers run first. No engine is enabled by default. The `subtitles.search` job reads `[CT-4]`
once at the start of each run and passes it with the HTTP client to `NewChain`, so a saved change
applies at the next run. The chain itself loads no settings and starts no job.

```text
for engine in ascending priority, excluding engines limited earlier in this run:
  translate all cue text for this want
  accepted output → return it
  limit           → discard partial output, mark engine limited for this run, try next
  other error     → fail the want; do not send text to another engine
no enabled engines           → return ErrNoEngines
all enabled engines limited  → return ErrLimit
```

The chain is run-local and used sequentially. An engine limited in one run is eligible again at
the next run. Any engine output with the wrong cue count, a blank line or a changed line count
is a non-limit error. Reject invalid lines or batches before another request can mask the
error with a rate limit. The client uses a 30-second timeout if none is set. Bound each successful
response to 2 MiB and a Google web request URL to 8,192 bytes. Exceeding either bound is not a
limit signal for failover. Do not retry inline, follow redirects or assume a quota reset time.
A canceled request must not start a fallback request. Keep secrets, cue text, request URLs
and upstream bodies out of diagnostics.

### [CT-4] Translation settings

Kind: config · Anchor: `app/backend/internal/core/settings/translation.go#Update`, `proto/armadarr/v1/subtitle_translation.proto`

```json
{
  "google_web_priority": 0,
  "gemini": { "priority": 1, "model": "<model ID>", "api_key": "…" }
}
```

Map these JSON names explicitly to `Config` in `[CT-3]`. Its Go fields do not declare snake-case
JSON tags. The settings store must read and write the raw sealed envelope in `settings.value`.
`settings.JSON` would quote it and fail the database check.
The plaintext is the entire JSON document and the aad is `settings.value:subtitles.translation`
(`docs/database_schema.spec.md` `[CT-3]`, `docs/project_foundation.spec.md` `[CT-11]`).
An absent setting enables no engine. An unreadable envelope is an error, not an absent setting.

```proto
// proto/armadarr/v1/subtitle_translation.proto
service SubtitleTranslationService {
  rpc GetTranslationSettings(GetTranslationSettingsRequest) returns (GetTranslationSettingsResponse);
  rpc UpdateTranslationSettings(UpdateTranslationSettingsRequest) returns (UpdateTranslationSettingsResponse);
}

message TranslationSettings {
  int32 google_web_priority = 1;
  int32 gemini_priority = 2;
  string gemini_model = 3;
  bool gemini_api_key_set = 4;
}

message UpdateTranslationSettingsRequest {
  int32 google_web_priority = 1;
  int32 gemini_priority = 2;
  string gemini_model = 3;
  optional string gemini_api_key = 4; // unset keeps the saved key; "" clears it
}
```

Private surface only (`docs/authentication.spec.md` `[CT-1]`). Responses carry
`TranslationSettings`, never the Gemini key. Resolve an omitted key against the latest saved document
before validating with the same rules as `NewChain`. Serialize that read, merge and replacement
as one update. Return `InvalidArgument` with an `ErrorDetail` (`docs/localization.spec.md`
`[CT-4]`) and save nothing for negative priorities, duplicate enabled priorities, or an enabled
Gemini with a blank key or model after trimming whitespace. `/settings/subtitles` shows a section from
`app/frontend/src/features/subtitle-translation` under the provider accounts
(`docs/subtitles/providers.spec.md` `[KD-8.2]`). Each row has a priority. Only Gemini has a
model and a write-only key field.

## Acceptance

- `[VC-1]` Run fallback with a French source whose second cue contains only `[music]`. The engine
  sees only the other three texts, in order. It returns distinctive strings, including a
  two-line cue. Reparse the result and assert each translated cue's number, exact interval and
  line structure against the stripped source. For input line counts `[1, 2, 1]`, reject
  `[2, 1, 1]` despite the equal total. Two outputs for three inputs, a CR or a whitespace-only
  line return no artifact. A malformed final cue or all-annotation input makes no engine
  request. — demonstrates `[SO-1.1]`
- ~~`[VC-2]` For an `en` want, prefer a `passed` German source to a trusted native French source.
  With no passed candidate, prefer a trusted native source over a shorter trusted Italian source.
  Tie verdict and language. A shorter path beats a lexically earlier longer one, then lexical
  order breaks equal lengths. When the apparent alternatives are an invalid row, an inconclusive
  row, a forced file, an all-annotation file, a malformed SubRip file, an embedded track and a
  valid sidecar of another video, return no source.
  Pause an eligible translation during the engine request. Replace its source at the same path
  and with the same size and mtime. Separately, change only an annotation in place and restore
  mtime, mark the unchanged source `invalid`, or resolve and reopen the missing issue. None
  publishes or writes success history. Add a valid source between a no-source decision and
  its alert recheck. The issue stays unalerted.~~
- ~~`[VC-2.1]` The ranking scenarios used the old issue-identity and alert recheck gates.~~
- `[VC-2.2]` Run due fallback with native `fr`, target `en`, and metadata original `ja`. In each
  pair, give the sources distinct cue text and assert the mocked engine receives the winning cue
  and its language, with `en` still the target:
  - A longer `passed` German source of origin `translated` beats an unchecked Japanese source.
  - At equal verdict, a longer Japanese source of origin `translated` beats a shorter native
    French source that is not known to be translated.
  - With an Italian override, a longer Italian source beats the Japanese source at equal verdict
    and provenance.
  - At equal verdict in the same language, an external source beats a shorter `translated` one.
  - With neither source in the original language and verdict and provenance tied, a shorter
    Italian path beats a lexically earlier native French path. At equal lengths, a lexically
    earlier native French path of origin `extracted` beats a later Italian path of origin
    `external`; neither gets a language or provenance preference.

  When all alternatives are ineligible, expect an issue and no engine call. Pause an eligible
  translation during the engine request. Separately replace its source, change only an annotation
  and restore mtime, mark the source invalid, or open an issue for the want. No attempt publishes
  or records success or opens an issue. Add an eligible source between the no-source decision
  and the locked recheck: no issue opens; the next run can translate.
  — demonstrates `[SO-1.1]`

- ~~`[VC-3]` The scenarios asserted alert flags on existing issues for failure, deferral and
  fallback without translation.~~
- `[VC-3.1]` Give a run five due wants across five titles, each with an eligible source and no
  prior success. On the first want let one engine hit a limit and the next fail once. The run
  attempts three distinct wants and writes two success events. It opens no issues. The next run
  attempts all three remaining wants. A publication rollback leaves no output, success event or
  issue and remains eligible on the next run. With no engine enabled, four due wants with a
  source all get an issue in one run and no engine is called. With all enabled engines limited,
  no issue opens. With unreadable settings, expect no requests, one diagnostic and no issues
  for those four wants. In separate runs, place a want with no eligible source and a want with
  a prior success after the third translation attempt, or run both with unreadable settings.
  Both open issues without an engine call in either case.
  With a prior `en` success on video 42, restart and change its path without changing the ID.
  A due `en` want opens an issue without an engine call. A due `de` want on 42 and an `en` want
  on a replacement video 43 at the same path can each translate. Assert the exact ID, target
  and source path in each committed event. — demonstrates `[SO-2.1]`, `[SO-4.1]`
- `[VC-4]` Replay Gemini 429 followed by a successful Google web translation. The next want goes
  directly to Google web. A new run tries Gemini again. Reverse the priorities and let Google
  web translate the first cue and hit its limit on the second. Gemini receives both original
  cues and supplies both outputs, with a different first result. If Gemini also returns 429,
  the chain returns `ErrLimit` without partial text.
  — demonstrates `[SO-3]`
- `[VC-5]` Replay Gemini 404 and 503 separately. Each fails the want without returning text,
  retrying or contacting Google web. If cancellation happens during a limited request, no fallback request starts. Replay
  distinct fixtures for each engine's wire contract, with two distinguishable cues and a multi-line
  cue. Assert the output order and reject malformed results without leaking their content.
  For each engine, accept a valid 2 MiB response and reject one extra byte without failover.
  Send a Google URL of 8,192 encoded bytes. At 8,193 send no request to any engine. Observe
  a 30 s timeout by default and keep an explicit 5 s timeout without mutating the caller's
  client. Use transport fixtures in `app/backend/internal/core/subtitles/translate`.
  — demonstrates `[SO-3]`
- `[VC-6]` Through `UpdateTranslationSettings`, enable Gemini at priority 1 with a model and
  key `g-secret`, and Google web at priority 2. `GetTranslationSettings` reports the key set.
  Neither response, the stored `settings` row nor logs contain the plaintext key. Run the job
  with two due wants against stub engines. Pause the first Gemini request and swap priorities
  without submitting the key. Both wants still use Gemini with `x-goog-api-key: g-secret`.
  Without restarting, run with a new due want. Google web receives the first request without
  the key. Return 429 and assert Gemini still receives the saved key. Duplicate priorities,
  whitespace-only required fields or clearing an enabled Gemini key return `InvalidArgument`
  without changing the key or priorities. Disable Gemini and explicitly clear the key:
  `gemini_api_key_set` is false. The screen omits an untouched key. — demonstrates `[SO-4.1]`

## Caveats

- `[C-1]` Google web uses the unofficial `/m` exchange in [deep-translator 1.11.4](https://github.com/nidhaloff/deep-translator/blob/v1.11.4/deep_translator/google.py).
  The local French-to-English check returned HTTP 302 to `https://www.google.com/sorry/…`
  on the first synthetic line. The client did not follow the redirect or send the second line.
  This confirms the challenge branch only. To check ordinary delivery on the deployment
  network, request two distinct lines using the configured `sl` and `tl` codes. Expect both
  translations in order. Stop at a challenge.
- `[C-2]` On 2026-12-16 the Go adapter translated 21 synthetic French cues into English with
  `gemini-3.5-flash-lite` using `[CT-3]`'s exact schema. Both batches (20 and 1) returned HTTP
  200 and `STOP`. All 21 results contained the expected English markers in order and preserved
  their line counts, including two two-line cues. This was a separate run after earlier 503s,
  not an inline retry. `gemini-2.5-flash-lite` advertised generation but returned 404.

  Check [project limits](https://ai.google.dev/gemini-api/docs/rate-limits) and charges before
  enabling Gemini. Repeat the same check for other models or language pairs and on schema
  changes. The [v1beta discovery document](https://generativelanguage.googleapis.com/$discovery/rest?version=v1beta)
  (revision `20261216`) marks `responseSchema` deprecated. Use transport fixtures in CI.

- `[C-3]` Implementation adds the translation section of `/settings/subtitles` to
  `docs/mockups/index.html` before building it (`docs/styling.spec.md`).
- `[C-4]` The scheduled job uses the server's HTTP client. Setting a positive priority opts
  into sending cue text to that engine. Gemini usage may incur charges. Neither engine runs
  on file-card Search.
