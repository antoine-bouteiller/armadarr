---
title: Subtitle Translation
status: amended
author: Antoine Bouteiller
date: 2026-12-26
module:
  - app/backend/internal/core/subtitles/translate
  - app/backend/internal/core/settings
  - app/backend/internal/services/subtitletranslation
  - proto/armadarr/v1/subtitle_translation.proto
  - app/frontend/src/features/subtitle-translation
  - app/backend/internal/database/migrations/00030_translation_providers.sql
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

| Decision                   | Choice                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| -------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| ~~`[KD-1]` Source~~        | ~~Select a non-forced SubRip sidecar of the same video in another language. Exclude `invalid`, `inconclusive`, unreadable and unparseable files, and files with no cues after stripping. Among the eligible files, sort by `passed` ahead of `NULL`, native language first within each verdict, shorter path first, then lexical path. Do not use embedded tracks.~~                                                                                                                        |
| `[KD-1.1]` Source          | Select an eligible non-forced SubRip sidecar of the same video in a language other than the target, using the ranking below. Exclude embedded tracks, `invalid` or `inconclusive` rows, unreadable or unparseable files, and files with no cues after stripping. The configured native language adds no preference.                                                                                                                                                                         |
| `[KD-2]` Output            | The caller strips each source once under `docs/subtitles/subtitles.spec.md` `[KD-9]` and passes the selected stripped bytes to `File`. Translate only the surviving cue text. Publish under the umbrella file contract with origin `translated`, verdict `NULL` and no provider identity. Do not run the timing checker on the result.                                                                                                                                                      |
| `[KD-3]` Once              | A committed `subtitle_translated` event keys success by `(media_file_id, target language)`, with JSON data such as `{"media_file_id":42,"language":"en","source_path":"/media/X.fr.srt"}`. Publish the file, row and event together (`docs/subtitles/subtitles.spec.md` `[CT-3.2]`). Under the catalog lock, recheck that no success exists and that the source is still the same file, with the bytes read and an eligible row. A failed or stale attempt does not record success.         |
| ~~`[KD-4]` Engines~~       | ~~The operator sets both priorities on `/settings/subtitles`.~~                                                                                                                                                                                                                                                                                                                                                                                                                             |
| `[KD-4.1]` Providers       | Gemini (the Developer API) and Google Translate (the unofficial, keyless web endpoint) are two built-in providers with a fixed order: Gemini, then Google Translate. Each is enabled separately on `/settings/subtitles` (`[CT-4.1]`). Advance to the next provider only for quota, rate limit, an explicit Google web traffic challenge, or a provider in backoff.                                                                                                                         |
| `[KD-5]` Screen and health | Each provider has the subtitle provider controls (`docs/subtitles/providers.spec.md` `[KD-8.2]`): an Enable switch, Test, backoff and issue status, and call statistics for a selected 1-, 7-, 30- or 90-day period. Backoff, `Retry-After` and the second-consecutive-failure issue follow `docs/subtitles/providers.spec.md` `[KD-6]`. Unusable translated text is recorded as `invalid_response` but does not change backoff or the failure streak, because it depends on the cues sent. |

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
- ~~`[SO-1.1]` The result also preserved the line structure of the stripped source.~~
- `[SO-1.2]` Fallback uses the highest-ranked eligible sidecar of the same video without a native
  language preference. Its result preserves the stripped source's cue numbers and timing, but a cue
  can have a different line count. A stale source cannot publish. — demonstrated by `[VC-1.1]`,
  `[VC-2.2]`
- ~~`[SO-2]` Failed and deferred wants kept their issues unalerted.~~
- ~~`[SO-2.1]` The job attempted at most three wants per run.~~
- `[SO-2.2]` The job attempts every due want until all enabled providers are limited. Failed and
  deferred wants open no issue and can be retried next run. — demonstrated by `[VC-3.3]`
- ~~`[SO-3]` Translation started with the lowest-priority enabled engine.~~
- `[SO-3.1]` Translation starts with the first enabled provider that is neither limited this run nor in
  backoff. All of a subtitle's text comes from one provider. — demonstrated by `[VC-4.3]`, `[VC-5.4]`
- ~~`[SO-4]` With no engine enabled, a due want with a source enabled its issue's alert.~~
- ~~`[SO-4.1]` The operator enabled and ordered engines with priorities.~~
- `[SO-4.2]` The operator enables, tests and inspects each provider separately on `/settings/subtitles`,
  and the next run uses the change without a restart. The Gemini key never returns to the browser.
  With no provider enabled, fallback opens an issue for a due want. — demonstrated by `[VC-3.3]`, `[VC-6.1]`

## Contracts

### [CT-1.1] Translator

~~`[CT-1]` A translated cue needed the same line count as its source.~~

Kind: api · Anchor: `app/backend/internal/core/subtitles/translate/translate.go#File`

```go
// app/backend/internal/core/subtitles/translate/translate.go
// File translates the stripped SubRip into the target language ([KD-2]).
func File(ctx context.Context, e Engine, stripped []byte, from, to string) ([]byte, error)
```

Use the complete-document grammar of `docs/subtitles/checks.spec.md` `[KD-2]`, not the shape
thresholds. `File` passes the engine one ordered slice of cue texts with LF between lines.
Do not send cue numbers, timestamps or paths. Reject malformed or empty input before the call.
Reassemble with the stripped source's cue numbers and intervals. Accept a
different line count within a cue, but reject a CR, an empty cue or a blank line. Reparse the entire
output. Any error returns no artifact.

~~`[CT-2]` Fallback required an unalerted issue at least 72 hours old and could enable its alert.~~

~~`[CT-2.1]` Fallback did not check whether transcoding was pending.~~

~~`[CT-2.2]` A budget deferred every want after the third attempt of a run.~~

### [CT-2.3] Search fallback

Kind: invariant · Anchor: `app/backend/internal/core/subtitles/translation.go#fallback`

Only the `subtitles.search` job enters this table, after provider exhaustion without a publication
attempt. Require a subtitle-ready video and a still-missing full want (`docs/subtitles/subtitles.spec.md`
`[CT-2.2]`), no open issue for it (including dismissed rows), and
`now >= media_files.added_at + 72h` (`docs/subtitles/subtitles.spec.md` `[KD-5.1]`, `[CT-4.3]`).
An open issue on a ready video does not stop provider search, but its want does not re-enter
fallback. Evaluate top to bottom.

| Condition                                                                             | Result                                                                                                                                                           |
| ------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A committed success exists for this media ID and target, or no eligible source exists | Open the issue, even if settings are unreadable or every provider is limited.                                                                                    |
| Settings could not be read, opened or validated                                       | Open no issue. Log once per run. Do not treat a configuration error as disabled.                                                                                 |
| No engine enabled, including an absent setting                                        | Open the issue.                                                                                                                                                  |
| Every enabled provider was limited earlier this run                                   | Defer without opening an issue.                                                                                                                                  |
| Otherwise                                                                             | Call `File`. A limit, error, stale result or failed publication writes no success and opens no issue. Success publishes and reconciles without opening an issue. |

A still-missing want deferred or failed here can be retried next run. The
number of wants per run has no other cap, so on a paid Gemini key only the project's own limits
bound the cost.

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

### [CT-3.5] Providers and failover

~~`[CT-3]` Priorities ordered the engines, and priority zero disabled one.~~

~~`[CT-3.1]` Gemini cues were matched by position, and no failed request was repeated.~~

~~`[CT-3.2]` Gemini received batches of 20 cues without spacing between requests.~~

~~`[CT-3.3]` A missing reply failed the want after 30 s, and one outage ended the provider's run.~~

~~`[CT-3.4]` A changed line count split the batch, only HTTP 503 was retried, once, and failed Gemini
requests were not logged.~~

Kind: api · Anchor: `app/backend/internal/core/subtitles/translate/chain.go#builtins`, `app/backend/internal/core/subtitles/translate/providers.go#Providers`

```go
type Engine interface {
	Translate(ctx context.Context, from, to string, texts []string) ([]string, error)
}

// Chain snapshots the enabled providers for one run.
func (p *Providers) Chain(ctx context.Context) (*Chain, error)
```

| Provider, in order | Needs to be enabled or tested | Request and ordered result                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                | Signals that advance the chain                                                                                                               |
| ------------------ | ----------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------- |
| Gemini             | API key and model ID          | `POST https://generativelanguage.googleapis.com/v1beta/models/{model}:generateContent` with `x-goog-api-key`. Send batches of at most 100 cues, and start requests at least 5 s apart across the run (`[C-6]`). Send cues as `{index, text}` data with `responseMimeType: "application/json"` and `responseSchema` for an array of the same objects (`[C-2]`). Set `thinkingConfig.thinkingLevel` to `MINIMAL` (`[C-7]`). Accept a reply only if every index appears exactly once, and place the texts by index. Ask for at most two lines per cue, but do not enforce it. Reject an incomplete response. | HTTP 429                                                                                                                                     |
| Google Translate   | Nothing                       | `GET https://translate.google.com/m` with `sl`, `tl` and `q`, once per nonempty cue line. Read the result container; rejoin the lines in cue order.                                                                                                                                                                                                                                                                                                                                                                                                                                                       | HTTP 429, an HTTPS redirect to `www.google.com/sorry/…`, or a `captcha-form` in a successful response. Do not follow or solve the challenge. |

The job supplies distinct ISO 639-1 base codes, not region preferences. A rejected language
pair is a non-limit error. Do not substitute an unrequested dialect.

No provider is enabled by default. The `subtitles.search` job takes one snapshot of `[CT-4.1]` at the
start of each run, so a saved change applies at the next run.

```text
for provider in Gemini, Google Translate, excluding disabled ones and ones limited earlier in this run:
  in backoff when the run starts → mark limited for this run, try next
  translate all cue text for this want
  accepted output → return it
  limit           → discard partial output, mark limited for this run, try next
  other error     → fail the want; do not send its text to another provider
                    mark limited for this run, except for unusable text, a rejected Google web URL
                    or a first consecutive outage
no enabled provider             → return ErrNoEngines
all enabled providers limited   → return ErrLimit
```

An outage is an `unreachable` failure. Any other result of a call resets the count. Log once when a
provider is marked limited, with its kind and the recorded category, or `backoff`.

The chain is run-local and used sequentially. Any output with the wrong cue count, an empty cue,
a blank line or a CR is a non-limit error. Reject invalid lines, and batches that are still unusable
after recovery, before a later line or batch can mask the error with a rate limit. If the client
has no timeout, use 2 minutes per Gemini request and 30 seconds per Google web request. Bound each
successful response to 2 MiB and a Google web request URL to 8,192 bytes. Exceeding either bound is
not a limit signal for failover. Do not follow redirects or assume a quota reset time.
A canceled request must not start a retry or a fallback request. Keep secrets, cue text, request URLs
and upstream bodies out of diagnostics.

Recover only as follows, then report the last failure:

| Failure                                                          | Recovery                                                                                                          |
| ---------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------- |
| Gemini: incomplete candidate, wrong indexes or unusable cue text | Halve the batch and send each half, at most five levels deep. A limit during recovery advances the chain.         |
| Gemini: timeout or connection failure                            | Halve the batch in the same way.                                                                                  |
| Gemini: HTTP 5xx                                                 | Repeat the request up to three times, after 5, 15 and 45 s.                                                       |
| Google Translate: HTTP 429, HTTP 5xx or a traffic challenge      | Repeat the line up to five times, after 1, 2, 4, 8 and 16 s. Stop if `Retry-After` is longer than the next delay. |

Log every failed Gemini request except a limit, with its cue count, recorded category, HTTP status and
error. The error can name Gemini's finish reason.

Each Google web request carries a desktop browser `User-Agent` picked at random from a fixed list.

Write one `translation_provider_calls` row per translated want and provider, and per test
(`docs/database_schema.spec.md` `[CT-9]`). A canceled call, a skipped provider and a rejected
Google web URL write no row. The daily job deletes rows older than 90 days.

| Response or failure                                                           | Recorded category                                                         |
| ----------------------------------------------------------------------------- | ------------------------------------------------------------------------- |
| HTTP 429                                                                      | `rate_limited`; preserve `Retry-After`                                    |
| Google web traffic challenge                                                  | `blocked`                                                                 |
| HTTP 401 or 403, or Gemini's HTTP 400 with reason `API_KEY_INVALID` (`[C-5]`) | `unauthorized`                                                            |
| HTTP 5xx, timeout or transport failure                                        | `unreachable`                                                             |
| Other unexpected response or an oversize body                                 | `invalid_response`                                                        |
| Incomplete Gemini candidate, or unusable cue text                             | `invalid_response`; exempt from backoff and the failure streak (`[KD-5]`) |

An outcome changes the health of a provider only if it is still enabled when the call ends. A success
or a disable clears its backoff and issue. The issue has source `subtitles.translation`, scope
`provider/gemini` or `provider/google_translate`, the kind as subject, reason
`subtitle_provider_failing`, and `name` and `failure` params. Its fix link is in `docs/tasks.spec.md`
`[CT-5]`. Backoff is in memory, so a restart clears it.

### [CT-4.1] Translation provider settings

~~`[CT-4]` One document held both priorities, and one form replaced them together.~~

Kind: config · Anchor: `app/backend/internal/core/settings/translation.go#Update`, `proto/armadarr/v1/subtitle_translation.proto`

```json
{
  "gemini": { "enabled": true, "model": "<model ID>", "api_key": "…" },
  "google_translate": { "enabled": false }
}
```

The settings store must read and write the raw sealed envelope in `settings.value`.
`settings.JSON` would quote it and fail the database check.
The plaintext is the entire JSON document and the aad is `settings.value:subtitles.translation`
(`docs/database_schema.spec.md` `[CT-3]`, `docs/project_foundation.spec.md` `[CT-11]`).
An absent setting enables no provider. An unreadable envelope is an error, not an absent setting.

A SQL migration cannot open the envelope. When reading, treat a positive `google_web_priority` or
`gemini.priority` from the former format as enabled and keep the model and key. The next update
writes the current format. The former relative order is not kept.

```proto
// proto/armadarr/v1/subtitle_translation.proto
service SubtitleTranslationService {
  rpc ListTranslationProviders(ListTranslationProvidersRequest) returns (ListTranslationProvidersResponse);
  rpc UpdateTranslationProvider(UpdateTranslationProviderRequest) returns (UpdateTranslationProviderResponse);
  rpc TestTranslationProvider(TestTranslationProviderRequest) returns (TestTranslationProviderResponse);
  rpc GetTranslationProviderStats(GetTranslationProviderStatsRequest) returns (GetTranslationProviderStatsResponse);
}

message TranslationProvider {
  TranslationProviderKind kind = 1;
  string name = 2;
  bool enabled = 3;
  string model = 4;     // Gemini only
  bool has_api_key = 5; // Gemini only
  google.protobuf.Timestamp backoff_until = 6;
}

message UpdateTranslationProviderRequest {
  TranslationProviderKind kind = 1;
  optional bool enabled = 2;
  optional string model = 3; // Gemini only
  oneof api_key_change {
    string api_key = 4;                      // Gemini only
    google.protobuf.Empty clear_api_key = 5; // also disables Gemini
  }
}
```

Private surface only (`docs/authentication.spec.md` `[CT-1]`). Responses never carry the Gemini key.
An update changes only the supplied fields of one provider. Serialize its read, merge and
replacement. Errors carry an `ErrorDetail` (`docs/localization.spec.md` `[CT-4]`) and save nothing.
Enabling or testing Gemini without a key and a model returns `FailedPrecondition`. A blank key or
model, or a key or model for Google Translate, returns `InvalidArgument`. Saving a key does not
enable Gemini.

Test translates `Bonjour` from `fr` to `en` with the saved settings. It ignores the enabled state and
backoff. A Gemini test can incur charges. `GetTranslationProviderStats` accepts 1, 7, 30 or 90 days
and returns `InvalidArgument` otherwise. It counts translations, failures of translations and tests,
and the mean response of successful calls.

`/settings/subtitles` shows both providers in a section from
`app/frontend/src/features/subtitle-translation` under the subtitle providers
(`docs/subtitles/providers.spec.md` `[KD-8.2]`). Only Gemini has an Advanced dialog, with its model,
a write-only key field and a button that clears the key immediately.

## Acceptance

- ~~`[VC-1]` The scenario rejected a different line count per cue.~~
- `[VC-1.1]` Run fallback with a French source whose second cue contains only `[music]`. The engine
  sees only the other three texts, in order. It returns distinctive strings, including a
  two-line cue. Reparse the result and assert each translated cue's number and exact interval
  against the stripped source. For input line counts `[1, 2, 1]`, accept `[2, 1, 1]`.
  Two outputs for three inputs, a CR or a whitespace-only
  line return no artifact. A malformed final cue or all-annotation input makes no engine
  request. — demonstrates `[SO-1.2]`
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
  — demonstrates `[SO-1.2]`

- ~~`[VC-3]` The scenarios asserted alert flags on existing issues for failure, deferral and
  fallback without translation.~~
- ~~`[VC-3.1]` The second engine failed with a server error and stayed available to later wants.~~
- ~~`[VC-3.2]` The run attempted three of five due wants.~~
- `[VC-3.3]` Give a run five due wants across five titles, each with an eligible source and no
  prior success. On the first want let Gemini hit a limit and Google Translate return blank text.
  The run attempts all five wants and writes four success events. It opens no issues. After a
  restart clears the backoff, the next run attempts only the failed want. A publication rollback leaves no output, success event or
  issue and remains eligible on the next run. With no provider enabled, four due wants with a
  source all get an issue in one run and no provider is called. With all enabled providers limited
  on the first of four wants, the others send no request, the limit is logged once and no issue opens. With unreadable settings, expect no requests, one diagnostic and no issues
  for those four wants. In separate runs, place a want with no eligible source and a want with
  a prior success after every provider is limited, or run both with unreadable settings.
  Both open issues without an engine call in either case.
  With a prior `en` success on video 42, restart and change its path without changing the ID.
  A due `en` want opens an issue without an engine call. A due `de` want on 42 and an `en` want
  on a replacement video 43 at the same path can each translate. Assert the exact ID, target
  and source path in each committed event. — demonstrates `[SO-2.2]`, `[SO-4.2]`
- ~~`[VC-4]` The scenario reversed the priorities so that Google web ran first.~~
- ~~`[VC-4.1]` Gemini hit its limit after a first batch of 20 cues.~~
- ~~`[VC-4.2]` A single outage ended the provider's run.~~
- `[VC-4.3]` Replay Gemini 429 followed by a successful Google web translation. The next want goes
  directly to Google web. The next run within 5 minutes also skips Gemini, and a run after that calls
  Gemini again. Let Gemini translate a first batch of 100 cues and hit its limit on the second.
  Google web receives all 101 original cues and supplies every output. If Google web also returns
  429, the chain returns `ErrLimit` without partial text. A second consecutive Gemini limit opens
  one issue with scope `provider/gemini`. The next Gemini success clears it. Two incomplete Gemini
  candidates in a row are recorded without backoff or an issue. In one run, an outage, a success and
  two outages each send a request, and the next want sends none. After HTTP 403, the next want sends
  none either. — demonstrates `[SO-3.1]`
- ~~`[VC-5]` No failure was retried, and a malformed Gemini batch failed the want at once.~~
- ~~`[VC-5.1]` Recovery split batches of 20 cues three levels deep, without spacing requests.~~
- ~~`[VC-5.2]` Every request had a default timeout of 30 s, and a timeout was not recovered.~~
- ~~`[VC-5.3]` An added line split the batch, HTTP 500 was not retried, and a second 503 failed the want.~~
- `[VC-5.4]` Replay Gemini 404: the want fails without returning text, retrying or contacting Google
  web. After 500, 503 and 504, a valid fourth reply succeeds with requests at 0, 5, 20 and 65 s. A
  fourth 503 fails the want as `unreachable` without contacting Google web.
  Of 205 cues, corrupt every reply of more than five cues that contains cue 120, separately
  with a missing cue, an extra cue, a repeated, unknown or negative index, and a blank line. Expect all 205
  translations in order from batches of 100, 100, 50, 25, 12, 13, 6, 7, 3, 4, 25, 50 and 5. Accept a complete reply in reverse order. A cue
  that is always malformed fails after batches of 100, 50, 25, 12, 6 and 3, without a later batch. Each
  request logs its cue count and reason, without the key or cue text.
  Translate 101 cues, then one more want in the same run, with 3 s replies: the three requests start
  at 0, 5 and 10 s. Cancel during the next wait: no request follows. Leave
  100 cues unanswered until batches reach 25: after 2 minutes per timeout, all 100 translations return
  in order from batches of 100, 50, 25, 25, 50, 25 and 25. If nothing answers, the want fails with a
  timeout after batches of 100, 50, 25, 12, 6 and 3. Challenge
  the second Google line twice: it succeeds after 1 and 2 s without repeating the first line. A
  persistent challenge returns `ErrLimit` after five retries. If cancellation happens during a limited request, no fallback request starts. Replay
  distinct fixtures for each engine's wire contract, with two distinguishable cues and a multi-line
  cue. Assert the output order and reject malformed results without leaking their content.
  For each engine, accept a valid 2 MiB response and reject one extra byte without failover.
  Send a Google URL of 8,192 encoded bytes. At 8,193 send no request. Observe
  the default timeouts of 30 s for Google and 2 minutes for Gemini and keep an explicit 5 s timeout without mutating the caller's
  client. Use transport fixtures in `app/backend/internal/core/subtitles/translate`.
  — demonstrates `[SO-3.1]`
- ~~`[VC-6]` The scenario enabled and swapped engines by priority.~~
- `[VC-6.1]` A fresh installation lists Gemini then Google Translate, both disabled. Enabling or
  testing Gemini returns `FailedPrecondition`. Save a model and key `g-secret`: Gemini stays disabled.
  Enable and disable each provider and assert the other one does not change. No response, stored
  `settings` row or log contains the plaintext key. Run the job with two due wants. During the first
  Gemini request, change the model without submitting the key and enable Google Translate. Both wants
  use the first model with `x-goog-api-key: g-secret`. The next run uses the new model and the saved
  key. Disable Gemini: the next run contacts only Google Translate, without the key. A blank model or
  key, or a key for Google Translate, returns `InvalidArgument` and changes nothing. Clearing the key
  disables Gemini. Disabling a provider while its call fails leaves no issue or backoff.
  Load a sealed document in the former format with priorities 1 and 2, 0 and 3, and 0 and 0. A positive
  priority loads as enabled with the same model and key, and disabling Gemini persists.
  Replay Gemini's HTTP 400 with reason `API_KEY_INVALID` through Test: expect `unauthorized` with the
  elapsed time, one `test` row, and no issue while disabled. Seed calls aged 1 hour, 2, 89 and 91
  days and check the counts for 1, 7 and 90 days. The story shows the statistics, backoff, issue and
  Test result, and omits an untouched key. `?focus=gemini` focuses Gemini.
  — demonstrates `[SO-4.2]`

## Caveats

- `[C-1]` Google web uses the unofficial `/m` exchange in [deep-translator 1.11.4](https://github.com/nidhaloff/deep-translator/blob/v1.11.4/deep_translator/google.py).
  The local French-to-English check returned HTTP 302 to `https://www.google.com/sorry/…`
  on the first synthetic line. The client did not follow the redirect or send the second line.
  This confirms the challenge branch only. To check ordinary delivery on the deployment
  network, request two distinct lines using the configured `sl` and `tl` codes. Expect both
  translations in order. On 2026-12-24 the adapter ran from the deployment server with `[CT-3.4]`'s
  retries and browser agents. All six attempts at the first line failed with a limit.
- `[C-2]` On 2026-12-16 the Go adapter translated 21 synthetic French cues into English with
  `gemini-3.5-flash-lite` using the array-of-strings schema of `[CT-3.1]`. Both batches (20 and 1) returned HTTP
  200 and `STOP`. All 21 results contained the expected English markers in order and preserved
  their line counts, including two two-line cues. This was a separate run after earlier 503s,
  not an inline retry. `gemini-2.5-flash-lite` advertised generation but returned 404.
  On 2026-12-24 the deployed 100-cue batches failed on their first subtitle. The call lasted 38 s,
  consistent with one request reaching the former 30 s timeout. Qualify `[CT-3.5]` by translating a real
  subtitle of more than 100 cues. Expect every cue in order, and
  each translation under the number of its source cue.

  Check [project limits](https://ai.google.dev/gemini-api/docs/rate-limits) and charges before
  enabling Gemini. Repeat the same check for other models or language pairs and on schema
  changes. The [v1beta discovery document](https://generativelanguage.googleapis.com/$discovery/rest?version=v1beta)
  (revision `20261216`) marks `responseSchema` deprecated. Use transport fixtures in CI.

- `[C-3]` Implementation adds the translation section of `/settings/subtitles` to
  `docs/mockups/index.html` before building it (`docs/styling.spec.md`).
- `[C-4]` The scheduled job uses the server's HTTP client. Enabling a provider opts
  into sending cue text to it. Gemini usage may incur charges. Neither provider runs
  on file-card Search.
- `[C-5]` On 2026-12-24 `generateContent` with an unknown key returned HTTP 400, status
  `INVALID_ARGUMENT` and an `ErrorInfo` detail with reason `API_KEY_INVALID`, not 401.
- `[C-6]` On 2026-12-24 the operator's project allowed `gemini-3.5-flash-lite` 15 requests per minute,
  250,000 tokens per minute and 500 requests per day. Requests 5 s apart reach at most 13 in any
  minute. A daily limit during a want discards its finished batches.
- `[C-7]` On 2026-12-25 the [thinking guide](https://ai.google.dev/gemini-api/docs/thinking#thinking-levels)
  listed `minimal` for `gemini-3.5-flash-lite`, `gemini-3.6-flash` and `gemini-helium`, but not for
  `gemini-3.8-flash`, `gemini-4-carbon`, `gemini-4-neon` or `gemini-4-hydrogen`. Test a model before
  enabling it.
