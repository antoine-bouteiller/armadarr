---
title: Subtitle Providers
status: implemented
author: Antoine Bouteiller
date: 2026-12-14
module:
  - app/backend/internal/core/subtitles/providers
  - app/backend/internal/integrations/opensubtitlescom
  - app/backend/internal/integrations/gestdown
  - app/backend/internal/services/subtitleproviders
  - proto/armadarr/v1/subtitle_providers.proto
  - app/frontend/src/features/subtitle-providers
  - app/frontend/src/routes/settings/subtitles
related:
  - docs/subtitles/subtitles.spec.md
  - docs/database_schema.spec.md
  - docs/indexers/indexers.spec.md
  - docs/indexers/byparr.spec.md
  - docs/authentication.spec.md
  - docs/release_parsing.spec.md
  - docs/subtitles/translation.spec.md
  - docs/subtitles/checks.spec.md
  - docs/library/scan.spec.md
---

## Why

Armadarr searches OpenSubtitles.com and Subvault (formerly Gestdown) through compiled drivers.
This leaf owns provider accounts, candidate ranking and health. It returns a ranked list to
`docs/subtitles/subtitles.spec.md` `[CT-3]`, which decides which subtitle to publish. Keep
`gestdown` as the driver kind in `docs/database_schema.spec.md` `[KD-18]`; the screen says Subvault.

## Design

- `[PI-1]` Drivers translate, the domain decides, as for indexers
  (`docs/indexers/indexers.spec.md` `[PI-1]`). Ranking, blocklist filtering, backoff, quotas, call
  records and issues are the same for every driver.
- `[PI-2]` Credentials stay on the server (`docs/indexers/indexers.spec.md` `[PI-3]`).

| Decision                    | Choice                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| --------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `[KD-1]` Driver             | A driver opens a session from settings, secrets and the HTTP client supplied by the domain. Search returns candidates. Download uses the configured account that found the candidate, not any account of the same kind.                                                                                                                                                                                                                                                                                                                           |
| `[KD-2]` Query              | Use catalog IDs and the want. For a series use the sole linked episode's aired coordinates (`docs/library/scan.spec.md` `[CT-1.1]`). Use `media_files.scene_name` for release evidence, never a pack's `imported` history row. Without a scene name there is no release evidence.                                                                                                                                                                                                                                                                 |
| `[KD-3]` Ranking            | Drop a candidate if its language or forced flag differs from the want or its `(kind, ID)` is blocklisted. Sort by hash match, then number of matching release fields (`[CT-1]`), then ascending account priority, ascending account ID and provider response order. Hearing impairment is not a ranking factor.                                                                                                                                                                                                                                   |
| `[KD-4]` Format             | Bound both the subtitle body and its decoded UTF-8 representation to 2 MiB inclusive. A malformed, empty or oversize download is a candidate `invalid_response`, not a timing verdict. It consumes one attempt without changing the blocklist, backoff or health streak. Invalid search JSON is an account failure.                                                                                                                                                                                                                               |
| `[KD-5]` Quota              | An OpenSubtitles.com download refused for confirmed exhaustion records `quota_exceeded`. HTTP 406 alone is insufficient. A last allowed download is still a success if its content fetch succeeds. Remember a deadline per account only from a qualified exhaustion signal and reset instant (`[C-1]`). Skip that account's searches and downloads while `now < deadline`, including file-card Search. A skip makes no request and writes no call row. A restart clears the deadline. Without a qualified deadline do not invent a skip interval. |
| `[KD-6]` Backoff and issues | Reuse the in-memory backoff, `Retry-After` and second-consecutive-failure rules of `docs/indexers/indexers.spec.md` `[KD-6]` and `[KD-10]`. A file-card search bypasses ordinary backoff, not an active quota deadline. `rate_limited` counts as an account failure. Quota and bad subtitle bodies leave backoff and the health streak unchanged.                                                                                                                                                                                                 |
| ~~`[KD-7]` Byparr~~         | ~~Use the configured Byparr client for Subvault.~~                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `[KD-7.1]` Transport        | Only Subvault accepts a separate HTTP client. The server uses direct HTTPS for both providers. OpenSubtitles.com never uses Byparr (`docs/indexers/byparr.spec.md` `[KD-1.1]`).                                                                                                                                                                                                                                                                                                                                                                   |
| `[KD-8]` Screen             | `/settings/subtitles` lists accounts with Enable, Test, priority, credentials and call statistics for 1, 7, 30 and 90 days. Add picks a provider kind. Do not seed accounts. Below the accounts, the page renders the translation section owned by `docs/subtitles/translation.spec.md` `[CT-4]`.                                                                                                                                                                                                                                                 |

## Outcome

- `[SO-1]` A search ranks compatible results across configured accounts and downloads from the
  account that found the selected file. — demonstrated by `[VC-1]`–`[VC-3]`
- `[SO-2]` The operator can configure, test and inspect accounts without their secrets coming
  back to the browser. Quota and individual bad uploads do not raise account health issues.
  — demonstrated by `[VC-4]`, `[VC-5]` and `[VC-6.1]`

## Contracts

### [CT-1] Driver interface

Kind: api · Anchor: `app/backend/internal/core/subtitles/providers/driver.go#Driver`, `app/backend/internal/core/subtitles/providers/search.go#Candidates`

```go
// app/backend/internal/core/subtitles/providers/driver.go
type Driver interface {
	Kind() Kind // a subtitle_provider_kind value
	MinInterval() time.Duration // minimum spacing between upstream requests
	MediaKinds() []MediaKind
	Open(settings, secrets json.RawMessage, client *http.Client) (Session, error) // validates without I/O
}

type Session interface {
	Test(ctx context.Context) error // check the account without consuming a subtitle download
	Search(ctx context.Context, q Query) ([]Candidate, error)
	Download(ctx context.Context, c Candidate) ([]byte, error) // SubRip, UTF-8
}

type Query struct {
	Interactive bool   // file-card search; never bypasses quota
	MediaKind   MediaKind
	Title       string
	Year        int
	TMDBID      int32
	TVDBID      int32  // series ID; 0 when unknown
	IMDbID      string // movie's IMDb ID or, for an episode, its series' IMDb ID
	Season      int    // episodes only; 0 is Specials, not unknown
	Episode     int    // catalog episode number; unused for movies
	Language    string
	Forced      bool
	MovieHash   string // empty when unavailable
	SceneName   string // empty when the catalog has none
}

type Candidate struct {
	ProviderID      int32  // configured account; assigned by the domain
	Kind            Kind
	ID              string // upstream file identity used in the blocklist
	Language        string // normalized ISO 639-1
	Forced          bool
	HearingImpaired bool
	ReleaseName     string
	HashMatch       bool
	DownloadURI     string // Subvault path for this result only, not its identity
}

// Account failures are recorded and other accounts' results are kept.
func (p *Providers) Candidates(ctx context.Context, q Query) ([]Candidate, error)

// Download uses the selected account and checks the payload before the timing checker sees it.
func (p *Providers) Download(ctx context.Context, c Candidate) (srt []byte, attempted bool, err error)
```

The caller supplies at most one hash per file search, computed from the validated descriptor
outside the catalog lock when an eligible account requests it. Pass a copy of the query per
account. Clear `MovieHash` unless that account enables it. Ignore a response's hash claim if
the request sent no hash. Bind each result to its finding account, driver and download locator.
Do not look up a locator by release name or reuse one from a different search.

Use the error shape in `docs/indexers/indexers.spec.md` `[CT-2.1]` with subtitle failure values
from `docs/database_schema.spec.md` `[CT-9]`. A quota error may also carry the qualified reset
instant. The domain supplies a client that spaces requests and honors cancellation, including
for hops inside a logical call. Write one `subtitle_provider_calls` row per attempted logical
search, download, auth or test. A download that obtains a signed link and
fetches it is one attempt, including an authenticated API retry. Count from the first outbound
request on behalf of the operation, including a required login. Record login separately as
`auth` for statistics. Only the final search, download or test outcome affects account health:
a failed login cannot count twice and a successful refresh cannot erase a failure streak.
A multi-hop Subvault search is one call. A non-404 lookup failure discards that account's
partial list.
The daily job asks this subsystem to prune rows older than 90 days. Do not put credentials,
bearer tokens or signed links in diagnostics or call records.

Recheck the account and blocklist before starting a download. A disabled or removed account,
quota skip or already-blocklisted key returns `attempted = false` without a download call row.
Keep duplicate IDs from different accounts ranked: one account hitting quota does not bar the
other. Only a persisted blocklist key excludes both.
A request that hits quota or returns bad bytes is already an attempt. For quota shared by
concurrent searches, order the account's quota check and download admission so a recorded
exhaustion with a qualified deadline prevents new attempts. It does not undo requests in flight.

Drivers decode only qualified encodings and reject undecodable bytes. Before returning success,
require at least one complete cue and a valid **whole** SubRip document under
`docs/subtitles/checks.spec.md` `[KD-2]`. Do not strip, judge density or sample speech here.

Use `ParseMovie` or `ParseEpisode` from `docs/release_parsing.spec.md` `[CT-1.1]` to read group,
source and resolution from `SceneName` and OpenSubtitles.com `ReleaseName`. Count a field only
if it is known on both sides and matches. Compare group names case-insensitively. For Subvault,
compare the parsed scene group against each trimmed `version` entry, split on commas. Match
only a whole group or a suffix preceded by a space, dot, underscore or hyphen. Compare the
entire group, including internal hyphens. Do not parse `version` as an episode title or award
source and resolution points for it or `qualities`.

### [CT-2] Settings and secrets

Kind: config · Anchor: `app/backend/internal/core/subtitles/providers/store.go#Change`, `proto/armadarr/v1/subtitle_providers.proto`

| Kind               | `settings`           | `secrets` (sealed, aad `subtitle_providers.secrets:<id>`) |
| ------------------ | -------------------- | --------------------------------------------------------- |
| `opensubtitlescom` | `{"use_hash": true}` | `{"api_key":"…","username":"…","password":"…"}`           |
| `gestdown`         | `{}`                 | none                                                      |

The provider service is private (`docs/authentication.spec.md` `[CT-1]`). Credentials are
write-only. Account, test and statistics responses never return them. The screen's four rolling
windows aggregate recorded logical calls, not candidates or individual HTTP hops (`[CT-1]`).
New accounts default to disabled. Validate priority 1–50 and unique account names (`docs/database_schema.spec.md` `[CT-9]`).
An edit that omits credentials keeps the sealed value. Test uses the saved account and records
a `test` outcome, not a synthetic successful search or download. Qualify its non-download
exchange per driver under `[C-1]` and `[C-2]`.

### [CT-3] Provider exchanges

Kind: boundary · Anchor: `app/backend/internal/integrations/opensubtitlescom/search.go#Search`, `app/backend/internal/integrations/gestdown/gestdown.go#SearchEpisode`

| Operation         | OpenSubtitles.com                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | Subvault (`gestdown`)                                                                                                                                                                                                                                                                        |
| ----------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Eligibility       | Movie or episode with a supported language. Use the movie or series IMDb ID when available. Otherwise require the corresponding TMDB ID and the identity checks below (`[C-1]`).                                                                                                                                                                                                                                                                                                                                                                    | Episode with a TVDB series ID and a supported language. Skip forced wants: upstream does not expose a forced flag.                                                                                                                                                                           |
| Search            | `GET /api/v1/subtitles` with `languages` and optional `moviehash`. Use `imdb_id` for a movie or `parent_imdb_id` for an episode. Strip `tt` and leading zeros. Send both `season_number` and `episode_number` for episodes only, preserving zero. Sort keys and lowercase values per the [canonical query](https://github.com/opensubtitles/mcp.opensubtitles.com/blob/7ca679fdbf00bf38ac7f4de19795ef8328faaf38/src/api/client.ts#L85-L102). For TMDB fallback substitute `tmdb_id` or `parent_tmdb_id` respectively. Do not send a TVDB parameter. | `GET /shows/external/tvdb/{id}` then `GET /subtitles/get/{showId}/{season}/{episode}/{LanguageName}` for each returned show with the requested `tvDbId`. `showId` is the returned `id`, not `tvDbId`. A 404 or an empty `matchingSubtitles` array contributes no candidates for that lookup. |
| Candidate mapping | Require one file with `file_id` and no evidence of multiple discs (`nb_cd > 1` or `cd_number > 1`). Skip multipart releases, never rank parts as alternatives. Use the inner file ID, not the outer subtitle ID. Normalize `language`. Keep `foreign_parts_only`, `hearing_impaired`, `release` and `moviehash_match` distinct.                                                                                                                                                                                                                     | Use a completed `matchingSubtitles` entry's `subtitleId`. Normalize `language` and keep `hearingImpaired`. `version` provides group evidence, not a resolution or source when those are unknown. Never claim a hash match.                                                                   |
| Download          | Authorize `POST /api/v1/download` with `file_id` and `sub_format: "srt"`. Fetch the returned `link` without API credentials.                                                                                                                                                                                                                                                                                                                                                                                                                        | Resolve `downloadUri` as a path on `https://api.subvault.tv`. Only the direct HTTPS origin is qualified (`[C-2]`). Never retry a 423 inline.                                                                                                                                                 |

Both drivers currently search for English only. Skip unsupported languages and incomplete
catalog identities before looking up a session, requesting a hash or deciding a provider is
unavailable. A skipped account does not prevent scheduled fallback.

OpenSubtitles.com search accepts the application `Api-Key` and a non-default `User-Agent`
without a user login. Check returned `feature_details` before ranking: require the queried ID
and, for an episode, both coordinates. For a movie queried by TMDB ID alone, also require a
known matching year. A matching TMDB ID alone can return unrelated films (`[C-1]`).

For account operations authenticate via `POST /api/v1/login` with `username` and `password`.
Test checks the saved credentials with a fresh login and `GET /api/v1/infos/user` on the
qualified account origin. Send the application key and the returned bearer token. Do not
request a download. Downloads cache the login only within the finding account. Test neither
uses nor replaces that login. On a 401 from a bearer-authenticated
API call, reacquire a token and retry once. If auth still fails, record `unauthorized`. Never
apply that retry to login itself or to the signed content hop.

Credentialed requests, signed content links and Subvault redirects use only their respective
qualified HTTPS origins (`[C-1]`, `[C-2]`). Validate the origin before each hop, including when an
API response supplies the host. Send neither API credentials nor account cookies on the signed
content hop. A failed content fetch ends the attempt.

For an authenticated download, recognize HTTP 406 exhaustion only when the entire message
matches `You have downloaded your allowed <digits> subtitles for 24h.` On success, numeric
`remaining: 0` with a valid signed link indicates the final allowance. In either case, use only
a valid RFC 3339 `reset_time_utc` with a zone as the deadline. It affects **later** requests
even if the current signed fetch fails. Never suppress that fetch. A skipped lookup writes
no call row.

| Response or failure                                                                                  | Recorded category                                                                                |
| ---------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------ |
| OpenSubtitles.com download refusal with qualified quota evidence                                     | `quota_exceeded` (`[KD-5]`)                                                                      |
| Download API 406 without qualified quota evidence                                                    | `invalid_response`, no quota deadline                                                            |
| Login refusal for bad username, API 401 after the permitted refresh, or API 403 refusing credentials | `unauthorized`                                                                                   |
| HTTP 429, or Subvault 423 under the policy in `[C-2]`                                                | `rate_limited`; preserve `Retry-After`                                                           |
| Unresolved transport challenge (`docs/indexers/byparr.spec.md` `[CT-2]`)                             | `blocked` with the transport's `Retry-After`                                                     |
| Expired signed link (410), HTTP 5xx, timeout or transport failure                                    | `unreachable`                                                                                    |
| Other unexpected response, malformed search JSON or rejected subtitle payload                        | `invalid_response`; only a rejected subtitle payload is exempt from the health streak (`[KD-4]`) |

For Subvault, use a fixed map from supported base language codes to accepted path names (`[C-2]`).
Skip unmapped wants rather than guessing a name. Do not read a region or script preference from an
ISO 639-1 want. Normalize returned language variants to their qualified base code before ranking.

Compute `moviehash` as the byte size plus the little-endian 64-bit words from the first and
last 64 KiB, modulo 2⁶⁴, encoded as 16 lowercase hex digits. Omit it below 128 KiB or when
disabled. Also omit it on a short read, if either chunk repeats a single 8-byte word throughout,
or if the result equals the file size ([OSHash 2.0.0](https://github.com/opensubtitles/oshash/blob/086233a816f8433dd02b138d0b1a0c03e3bea175/implementations/go/oshash.go)).
This is ranking evidence, not a byte-for-byte identity check.

### [CT-4] Account health issues

Kind: schema · Anchor: `app/backend/internal/core/subtitles/providers/state.go#reconcile`

| Source                | Scope and subject                          | Reason                                                                   |
| --------------------- | ------------------------------------------ | ------------------------------------------------------------------------ |
| `subtitles.providers` | `provider/<account ID>` and the account ID | `subtitle_provider_failing` after the second consecutive account failure |
| `subtitles.providers` | Same                                       | `subtitle_provider_misconfigured` if the session cannot open             |

Apply `[KD-6]` only to completed operations for an enabled account. Caller cancellation, skips,
quota, rejected subtitle payloads and nested auth calls neither advance nor reset the streak.
A success, disable or removal clears the issue (`docs/indexers/indexers.spec.md` `[CT-5]`).
A disabled account's test records the network attempt without backoff or issues. Report
`name` and `failure` as string params, not upstream diagnostics.

## Acceptance

- `[VC-1]` Replay scrubbed OpenSubtitles.com exchanges. Assert the app `User-Agent` and `Api-Key`.
  With hashing disabled, movie `tt0133093` and language `en` send exactly
  `imdb_id=133093&languages=en`. A series query for a Special sends
  `parent_imdb_id`, `season_number=0` and the exact `episode_number`, without copying the series ID
  into `imdb_id`. Search without a bearer token. For a movie with no IMDb ID and TMDB ID 841,
  return two rows both claiming 841: a hash hit from 2010 and a weaker match from 1984. For
  catalog year 1984 rank only the latter. Without a catalog year rank neither. For a series
  with no IMDb ID, query `parent_tmdb_id=19885` and exclude a different episode or season
  even when it reports a hash match. Without either usable ID, send no request.
  Give the same video to accounts with opposite hash settings. Only the opted-in
  request sends the hash and only its result can earn a hash match. Return a hash-matched
  two-disc release with file IDs 40 and 41, then a single-file release with outer ID 90 and
  inner ID 42. Only 42 is ranked. The POST sends `file_id: 42` and `sub_format: "srt"`.
  The next GET uses the returned link. The byte host sees no API key, token or account cookie.
  Return redirects from the authenticated API and byte host to unqualified origins. Neither
  target receives a request. A second API 401 after one refresh becomes `unauthorized`.

  For the hash, use a 131,080-byte zero-filled fixture with little-endian words 3, 7 and 5 at byte
  offsets 0, 65,536 and 131,072. Expect `0000000000020010`. A 131,072-byte fixture with only a 3 at
  offset 0 and a 5 in the last word hashes to `0000000000020008`. Omit the hash at 131,071 bytes
  and when disabled. In the 131,072-byte fixture, replace the last word with 2⁶⁴ − 3, then
  separately fill just the first chunk with one repeated word. Neither sends a hash.
  — demonstrates `[SO-1]`

- `[VC-2]` Replay a Subvault lookup with two shows, only one with the requested TVDB ID.
  The episode URL uses that show's `id` (distinct from its `tvDbId`) and a qualified path name,
  such as `English` for `en`. Return an incomplete result and two completed results with
  distinct IDs and URIs. Download the second completed result by its URI, block by its ID.
  HTML, one valid cue followed by a broken cue, and a valid document one byte over 2 MiB
  record `invalid_response`. A valid 2 MiB UTF-8 document succeeds. A missing show returns no
  candidates. A movie, missing TVDB ID, unsupported language or forced want makes no call.
  For two matching shows, return 404, 200 with `matchingSubtitles: []`, or 423 on the
  second lookup in separate runs. Only the first two keep the first result. The 423 records
  one `rate_limited` search without retry and preserves another account's results. — demonstrates `[SO-1]`
- `[VC-3]` Give two accounts of one kind different priorities, and conflicting pack and per-file
  release names. A hash hit beats a better release-name match. Without a hash hit, match a
  per-file `WEB-DL`, `720p`, group A against a conflicting import-history pack tagged `BluRay`,
  `1080p`, group B. The per-file match wins. With an unparseable `SceneName`, two missing fields
  do not earn a match. With equal evidence, the lower priority number wins and the download
  uses that account. Tie priorities and reverse account enumeration: lower account ID wins,
  then response order, not file ID. For Subvault and scene group `REWARD`, give one point
  each to `BluRay REWARD`, `BDRip.XviD-REWARD` and `OTHER, reward`. Give `NOTREWARD` and
  `REWARD2` zero even with matching `qualities`. Remove the scene name and only the account
  tiebreakers remain. A compatible hearing-impaired result stays eligible. A wrong forced flag, wrong
  language and a blocklisted key from either account are excluded. — demonstrates `[SO-1]`
  and `docs/subtitles/subtitles.spec.md` `[SO-2]`
- `[VC-4]` Give one account a health-eligible failure, a malformed download of an already-ranked
  candidate on the interactive path, then a second health-eligible failure. Only the second
  failure opens an issue. The bad download records `invalid_response` without adding a blocklist
  key or resetting the streak. Repeat with a rate limit as the second account failure and a
  `Retry-After` later than the ordinary deadline. Automatic search skips until that later time.
  File-card Search can bypass ordinary backoff. Replay a 406 for an invalid file ID and a 406
  for exhaustion. Both consume an attempt. Only the second records `quota_exceeded`. In a
  separate trace, let the last allowed POST report zero remaining with a qualified deadline.
  Fetch its content once and record success before checking the next download. Neither search
  mode calls the exhausted account just before a qualified reset, even for an already-ranked
  candidate. Skips write no call rows. Another
  account still works. At reset, or after restart, that account is eligible subject to ordinary
  backoff. A quota response with missing or malformed reset data writes `quota_exceeded` but
  does not suppress the next eligible attempt. Quota neither opens nor clears a health issue.
  The next health-eligible success clears it. In a fresh account, fail a required login:
  one auth row and one failed operation, no issue. On the next interactive operation, succeed
  at login and fail the API request. Expect one failing issue. Disable the account between
  ranking and download. The issue clears and the download makes no request or call row.
  A failed Test while disabled records a test row but does not reopen the issue. An enabled
  account that cannot open reports misconfiguration without network I/O. — demonstrates `[SO-2]`
- `[VC-5]` On `/settings/subtitles`, add, test and enable an OpenSubtitles.com account and add a
  Subvault account without credentials. In the statistics test, seed one call at each of ages
  12 hours, 2 days, 8 days and 31 days. The account's 1-, 7-, 30- and 90-day counts are 1, 2, 3
  and 4. Add a row older than 90 days and prune. Only that extra row disappears. Display the
  four counts in the screen test. Change priority without supplying secrets and test again.
  Expect a fresh login with the saved credentials, then `infos/user` with the returned token,
  never a download. A refused login stops before `infos/user`. Neither list nor test replies
  return credentials or tokens.
  — demonstrates `[SO-2]`
- ~~`[VC-6]` A challenged Subvault lookup reaches the configured Byparr instance.~~
- `[VC-6.1]` Supply separate transports in the harness. Only Subvault uses the second one.
  An explicit refusal from the transport records `blocked` and preserves `Retry-After`.
  — demonstrates `[SO-2]`

## Caveats

- `[C-1]` Live `GET /api/v1/subtitles` searches with an application key and no user token
  returned HTTP 200. Observations below are for the first English page, not stable counts for CI.

  | Query                                    | Observed `feature_details` and file mapping                                                                                                                          |
  | ---------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
  | `imdb_id=133093`                         | All 50 matched. Two results listed multiple files. Every first `file_id` differed from the outer ID.                                                                 |
  | `tmdb_id=841` and `tmdb_id=438631`       | All 47 rows for 841 echoed 841, but only 43 matched 1984 and IMDb 87182. Four claimed 2010 and a different IMDb ID. All 18 for 438631 matched 2021 and IMDb 1160419. |
  | `parent_tmdb_id=19885` S01E01 and S01E02 | Each returned 23 results matching the parent and requested coordinates.                                                                                              |
  | `parent_imdb_id=436992` S01E01           | All 22 matched the parent and coordinates.                                                                                                                           |
  | S00E01 for both series above             | Both returned empty lists, not S01E01. A positive special remains unconfirmed.                                                                                       |

  On 2026-12-16, an application-key-only download for IMDb 63350 returned 401 before anonymous
  mode was enabled. The same request succeeded afterward. No account login was involved.

  | Anonymous exchange                                                                                | Observed result                                                                                                                |
  | ------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------ |
  | `POST https://api.opensubtitles.com/api/v1/download` with inner `file_id` and `sub_format: "srt"` | HTTP 200 without redirect. `requests: 2`, `remaining: 98`, `reset_time` present, `reset_time_utc: "2026-12-16T23:59:59.000Z"`. |
  | `GET` returned link on `https://www.opensubtitles.com` with no API key, bearer token or cookies   | HTTP 200 without redirect. All 934 cue blocks parsed in 72,818 bytes of UTF-8 SubRip.                                          |

  A separate account check returned HTTP 200 for both login and `infos/user` on
  `https://api.opensubtitles.com` without redirects. Both responses identified the same account.
  `data.allowed_downloads` and `data.remaining_downloads` were 20 and `data.downloads_count`
  was 0. These are observations, not defaults. The anonymous counters are not account counters.
  The [published 406 example](https://github.com/opensubtitles/mcp.opensubtitles.com/blob/7ca679fdbf00bf38ac7f4de19795ef8328faaf38/test/unit.test.ts#L101-L103)
  and [download schema](https://github.com/opensubtitles/mcp.opensubtitles.com/blob/7ca679fdbf00bf38ac7f4de19795ef8328faaf38/src/tools/download-subtitle.ts#L44-L49)
  inform the quota rules in `[CT-3]`. Account download and reset tests use fixture transports.
  On the deployment, check signed delivery, the last allowance, the refusal and the first
  successful download at or after the reset. For specials, confirm a known positive result
  reports season zero and the requested episode.

- `[C-2]` The [pinned Bazarr Subvault driver](https://github.com/morpheus65535/bazarr/blob/5406d98d5efa630f7f491216133d81905a819431/custom_libs/subliminal_patch/providers/subvault.py)
  and unauthenticated `api.subvault.tv` lookups establish the TVDB show and episode-list shapes.
  Test can check metadata reachability only: the TVDB 81189 lookup was served from cache.
  On 2026-12-16, one anonymous GET of a completed English result's `downloadUri` on
  `https://api.subvault.tv` returned HTTP 200 without a redirect. The `text/srt` body had no
  declared charset. All 414 blocks parsed from 33,780 ASCII bytes, valid UTF-8. This sample
  does not establish a non-ASCII encoding or any other allowed origin. Require a non-ASCII
  fixture before adding a decoder beyond UTF-8. The [crawler rules](https://api.subvault.tv/robots.txt)
  exclude `/subtitles/download/`. A successful GET establishes delivery, not permission for
  recurring automated downloads.

  Require a nonempty matching response for every accepted language path and returned spelling.
  An empty 200 cannot distinguish an unsupported name from a missing episode. A 423 without
  `Retry-After` occurred for one language while others succeeded. The `rate_limited` mapping
  is a conservative backoff policy, not proof of account-wide quota exhaustion. Do not enable
  a path on that evidence.

- `[C-3]` Implementation adds `/settings/subtitles` to `docs/mockups/index.html` and updates
  `docs/indexers/byparr.spec.md` `[KD-1.1]` and `[VC-1.1]` to name the subtitle-provider boundary
  in `[KD-7.1]`.
- `[C-4]` Rejected payloads have no durable blocklist key. The same bad upload can consume
  another attempt on a later run or through a second account (`[KD-4]`).
