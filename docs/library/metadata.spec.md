---
title: Library Metadata and Refresh
status: amended
author: Antoine Bouteiller
date: 2026-12-08
module:
  - app/backend/internal/config
  - app/backend/internal/core/library
  - app/backend/internal/integrations/tmdb
  - app/backend/internal/integrations/tvdb
related:
  - docs/library/library.spec.md
  - docs/library/catalog.spec.md
  - docs/library/scan.spec.md
  - docs/database_schema.spec.md
  - docs/tasks.spec.md
  - docs/localization.spec.md
---

## Why

Resolve stable title and episode identities from TMDB and TVDB. Refresh metadata without
losing the episode-file associations or settings the operator already has.

## Design

The providers follow `docs/library/library.spec.md` `[PI-3]`. Catalog deployment wires their
credentials into the service (`docs/library/catalog.spec.md` `[CT-7]`).

| Decision                         | Choice                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       | Rationale                                                                                                                                                                                                                                                         |
| -------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| ~~`[KD-1]` Metadata refresh~~    | ~~`library.refresh` runs every 24 h. Its scheduled runs and `RunTask` requests use `[CT-3]`. `RefreshTitle` bypasses it for one title. Refresh updates one title atomically, updates `original_language`, and retains episode rows and file links by `tvdb_id`. Drop only episodes with no file and no match in TVDB. Keep seasons with retained episodes. On a reused episode number that conflicts with a retained file, keep the previous mapping and report the conflict (`[CT-3]`). Only add and successful refresh set `refreshed_at`. Apply the season selection rules in `docs/library/catalog.spec.md` `[CT-5]`.~~                                  | ~~`RunTask` starts the same job (`docs/tasks.spec.md` `[CT-4.1]`). The backstop revisits settled titles without refreshing them on every run.~~                                                                                                                   |
| `[KD-1.1]` Metadata refresh      | `library.refresh` runs daily at 04:00, on the schedule `0 4 * * *`. Its scheduled runs and `RunTask` requests use `[CT-3.1]`. `RefreshTitle` bypasses it for one title. Refresh updates one title atomically, updates `original_language`, and retains episode rows and file links by `tvdb_id`. Drop only episodes with no file and no match in TVDB. Keep seasons with retained episodes. On a reused episode number that conflicts with a retained file, keep the previous mapping and report the conflict (`[CT-3.1]`). Only add and successful refresh set `refreshed_at`. Apply the season selection rules in `docs/library/catalog.spec.md` `[CT-5]`. | `RunTask` starts the same job (`docs/tasks.spec.md` `[CT-4.1]`). The backstop revisits settled titles without refreshing them on every run.                                                                                                                       |
| `[KD-2]` Credentials             | `TMDB_API_TOKEN`, `TVDB_API_KEY` and the optional `TVDB_PIN`, from the environment or their `_FILE` variables (`[CT-2]`).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    | One account per provider, set at deploy time, like the encryption key.                                                                                                                                                                                            |
| ~~`[KD-3]` Metadata language~~   | ~~TMDB requests use `language=en-US`, and TVDB episode lists are requested in `eng`. Alternate titles come from TMDB's alternative titles.~~                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 | The existing folder names are English titles, and release names mostly are.                                                                                                                                                                                       |
| ~~`[KD-3.1]` Metadata language~~ | ~~A title's metadata language is `native` for a native title and `foreign` for any other (`docs/library/catalog.spec.md` `[KD-9]`, `[CT-10]`). TMDB details and the TVDB episode list are requested in it, and `metadata_language` records it. When the answer's `original_language` gives another metadata language, the TMDB request is repeated in that language before TVDB is called. A refresh first asks in the language its stored `original_language` gives, and every other call first asks in `foreign`. Search asks in `foreign`.~~                                                                                                              | ~~A refresh knows the original language, so it makes one call. Add, scan and folder matching learn it from the first answer, so a native title costs them a second call.~~                                                                                        |
| `[KD-3.2]` Metadata language     | A title's metadata language is `native` for a native title and `foreign` for any other (`docs/library/catalog.spec.md` `[KD-9.1]`, `[CT-10]`). TMDB details and the TVDB episode list are requested in it, and `metadata_language` records it. When the answer's `original_language` gives another metadata language, the TMDB request is repeated in that language before TVDB is called. A refresh first asks in the language its stored effective original language gives, and every other call first asks in `foreign`. A refresh of a title with an `original_language_override` never repeats the request. Search asks in `foreign`.                   | A refresh knows the original language, so it makes one call. Add, scan and folder matching learn it from the first answer, so a native title costs them a second call. TMDB's answer cannot change an overridden title's metadata language.                       |
| `[KD-4]` Episode source          | A series' seasons and episodes come from TVDB's `official` (aired) order. Its `tvdb_id` comes from a resolved TVDB token during automatic scan, else from TMDB's external ids (`docs/library/scan.spec.md` `[KD-1]`, `[CT-5]`). A series without one is not added.                                                                                                                                                                                                                                                                                                                                                                                           | Sonarr named the existing files in this order, and scene numbering is TVDB's with corrections. TMDB's own order differs for anime, split seasons and double-length episodes. Sonarr also requires a TVDB id.                                                      |
| `[KD-5]` Series type             | Detected when a scan, `MatchFolder` or `Add` adds the series: `anime` when TVDB lists the genre with slug `anime`, `daily` when every regular season of TVDB's official order is numbered as a year (1900 or later), `standard` otherwise. A refresh never changes it. The operator overrides it on the series page.                                                                                                                                                                                                                                                                                                                                         | The type decides how files and releases match episodes: absolute numbers for anime, air dates for daily shows (`docs/release_parsing.spec.md` `[KD-6]`). Sonarr detects only daily shows, from a list its own servers publish. TVDB's record needs no extra call. |

## Outcome

- `[SO-1]` TVDB supplies the complete aired-order episode list and the data used to detect a
  series type. The operator's override survives refresh. — demonstrated by `[VC-2]`, `[VC-4]`
- `[SO-2]` Scheduled refresh applies the refresh policy. An on-demand refresh can bypass it.
  Refresh preserves episode-file associations and reports numbering conflicts. — demonstrated
  by `[VC-1]`, `[VC-3]`
- `[SO-3]` A title's stored title, overview and episode names are in its metadata language, and a
  release carrying the title in the other configured language still matches it. A changed
  setting or original language reaches the stored metadata with the next refresh run. —
  demonstrated by `[VC-5]`

## Contracts

### [CT-1] Metadata clients

Kind: api · Anchor: `app/backend/internal/core/library/metadata.go`, `app/backend/internal/integrations/tmdb/client.go`, `app/backend/internal/integrations/tvdb/client.go`

```go
// app/backend/internal/core/library/metadata.go
// language is a metadata language code of docs/library/catalog.spec.md [CT-10].
type Metadata interface {
	Movie(ctx context.Context, tmdbID int, language string) (MovieMetadata, error)
	// Series returns the series without episodes. TVDBID is 0 when TMDB links none.
	Series(ctx context.Context, tmdbID int, language string) (SeriesMetadata, error)
	// Search filters by release or first-air year unless year is 0.
	Search(ctx context.Context, kind MediaKind, query string, year int, language string) ([]SearchResult, error)
	// Find returns the TMDB ids of the titles of kind that TMDB links to an IMDb or TVDB id.
	Find(ctx context.Context, kind MediaKind, source ExternalSource, id string) ([]int, error)
}

type EpisodeSource interface {
	// Series returns the season numbers in TVDB aired order, including seasons with no episodes,
	// and the series' genre slugs.
	Series(ctx context.Context, tvdbID int) (TVDBSeries, error)
	// Episodes returns every episode of the series in TVDB aired order, specials included.
	Episodes(ctx context.Context, tvdbID int, language string) ([]EpisodeMetadata, error)
}

// TitleMetadata gains the titles of TMDB's translations, keyed by ISO 639-1 code.
type TitleMetadata struct {
	// …existing fields
	TranslatedTitles map[string]string
}

type ExternalSource int // IMDb or TVDB

var ErrMetadataNotFound = errors.New("metadata not found")
```

`app/backend/internal/integrations/tmdb` calls `/movie/{id}` with
`append_to_response=alternative_titles,release_dates,external_ids,translations`, `/tv/{id}` with
`alternative_titles,external_ids,translations`, `/search/movie` with `year`, `/search/tv` with
`first_air_date_year`, and `/find/{id}` with `external_source` `imdb_id` or `tvdb_id`, and returns
TMDB's own types. Details and search calls pass the caller's TMDB `language`
(`docs/library/catalog.spec.md` `[CT-10]`). A translation carries `iso_639_1` and `data.title`
for a movie or `data.name` for a series, empty when it keeps the original title.

`app/backend/internal/integrations/tvdb` calls the v4 API and returns TVDB's own types:

- `POST /login` with `apikey` and, when set, `pin` returns a bearer token valid for a month. The
  client keeps it in memory, logs in once for concurrent callers, and on a `401` logs in again and
  retries the request once.
- `GET /series/{id}/extended?short=true` for `seasons`, keeping `type.type == "official"`, and
  `genres[].slug`.
- `GET /series/{id}/episodes/official/{lang}?page=N` from page 0, with the caller's TVDB language
  (`docs/library/catalog.spec.md` `[CT-10]`), following `links.next` until it is `null`. A page
  holds at most 500 episodes.

Provider response types live in the integration packages.
`app/backend/internal/core/library/metadata.go` maps those responses to the domain types in the
interfaces above. Tests inject domain stubs through the interfaces or point `TMDB_API_URL` and
`TVDB_API_URL` at HTTP stubs to exercise the real clients.

### [CT-2] Configuration

Kind: config · Anchor: `app/backend/internal/config/config.go#Load`

| Variable         | Required | Meaning                                                                                  |
| ---------------- | -------- | ---------------------------------------------------------------------------------------- |
| `TMDB_API_TOKEN` | yes      | TMDB read access token. Read from `TMDB_API_TOKEN_FILE` when that is set.                |
| `TMDB_API_URL`   | no       | Defaults to `https://api.themoviedb.org/3`. Tests point it at a stub.                    |
| `TVDB_API_KEY`   | yes      | TVDB v4 project API key. Read from `TVDB_API_KEY_FILE` when that is set.                 |
| `TVDB_PIN`       | no       | TVDB subscriber PIN, sent at login when set. Read from `TVDB_PIN_FILE` when that is set. |
| `TVDB_API_URL`   | no       | Defaults to `https://api4.thetvdb.com/v4`. Tests point it at a stub.                     |

### [CT-3.1] Metadata refresh policy

~~`[CT-3]` did not refresh a title for missing interface-locale overviews.~~

Kind: invariant · Anchor: `app/backend/internal/core/library/refresh.go`

`app/backend/internal/core/library/refresh.go` provides the task manager entry point and the
single-title operation called by the private RPC:

```go
func (l *Library) refresh(ctx context.Context, report *tasks.Report) error
func (l *Library) RefreshTitle(ctx context.Context, kind MediaKind, id int32) error
```

Both paths use the same per-title update. Only the scheduled job applies the eligibility
policy below. It uses the first row that matches a title. A `NULL` `refreshed_at` counts as
more than 30 days ago.

| Title                                                                                                                               | Refreshed |
| ----------------------------------------------------------------------------------------------------------------------------------- | --------- |
| `metadata_language` differs from the metadata language that the current setting gives its stored `original_language`                | yes       |
| no `movie_overviews` or `series_overviews` row for an interface locale (`docs/localization.spec.md` `[CT-3]`)                       | yes       |
| `refreshed_at` less than 12 h ago                                                                                                   | no        |
| `refreshed_at` more than 30 days ago                                                                                                | yes       |
| movie without `digital_release_on` and `physical_release_on`, or whose earlier of the two is less than 30 days ago or in the future | yes       |
| series whose `status` is not `ended`, or with an episode whose `aired_at` is less than 30 days ago                                  | yes       |
| any other title                                                                                                                     | no        |

An episode is identified by its TVDB episode id. Its season and episode numbers can change
independently of that id. Refresh can move or swap numbers among episodes still present in
TVDB. A conflict occurs only when an episode dropped by TVDB still has a file and another TVDB
episode now uses its season and episode number. A conflicting refresh leaves the series,
episode-to-file links and `refreshed_at` unchanged.

The `library.refresh` job reports issues under the scope `movie/<id>` or `series/<id>`:

- `episode_number_conflict` with the season and episode number as subject. Its message names
  both TVDB episode ids.
- `metadata_unavailable`, `tmdb_not_found` or `tvdb_not_found` with the provider as subject when
  a provider fails or no longer knows the title.
- `unsupported_language` with `tmdb` as subject for an `original_language` outside `language`.

A failed title keeps its rows and `refreshed_at`, and the job continues with other titles. A
successful refresh reconciles the title's scope empty. Removing the title, directly or by
removing its root, clears that scope through the job's handle (`docs/tasks.spec.md` `[KD-8]`).
A manual `RefreshTitle` returns the failure to the caller instead of writing a background issue.

### [CT-4.1] Metadata mapping

~~`[CT-4]` stored a title's overview only in its metadata language.~~

Kind: invariant · Anchor: `app/backend/internal/core/library/metadata.go`, `app/backend/internal/core/library/store.go`

| Column                                                       | Catalog value                                                                                                                                                                                   |
| ------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `original_language`                                          | TMDB's `original_language`, with `cn` stored as `zh`. A title whose code is outside `language` is not added or refreshed (`unsupported_language`)                                               |
| `metadata_language`                                          | the language of the stored title, overview and episode names (`[KD-3.2]`)                                                                                                                       |
| `title`, `overview`                                          | TMDB's `title` or `name` and `overview` in the metadata language                                                                                                                                |
| `movie_overviews`, `series_overviews`                        | one overview per interface locale, from the same response and its translations (`docs/localization.spec.md` `[CT-3]`)                                                                           |
| alternate titles                                             | TMDB's alternative titles, and the translated titles in `native` and `foreign`, each kept when its clean title differs from the stored title's                                                  |
| `tmdb_rating`, `tmdb_votes`                                  | TMDB's `vote_average` and `vote_count`, both `NULL` when `vote_count` is 0. Add and refresh update them, so a settled title's rating can be up to 30 days old (`[CT-3.1]`)                      |
| `in_cinemas_on`, `digital_release_on`, `physical_release_on` | the earliest TMDB release date of type 3, 4 and 5, across countries                                                                                                                             |
| `series.status`                                              | `Returning Series` → `continuing`. `Ended`, `Canceled` → `ended`. Anything else → `upcoming`.                                                                                                   |
| `series.series_type`                                         | detected on add (`[KD-5]`), then edited by the operator                                                                                                                                         |
| `series.tvdb_id`                                             | the TVDB token resolved by an automatic scan (`docs/library/scan.spec.md` `[KD-1]`), else TMDB's `external_ids.tvdb_id`                                                                         |
| `seasons`                                                    | TVDB's official season numbers, including seasons without episodes, plus season numbers from the official episode list                                                                          |
| `episodes`                                                   | TVDB's official episode list in the metadata language: `seasonNumber`, `number`, `absoluteNumber` (store `NULL` when it is 0), `name`, `overview`, `runtime`, and the episode `id` as `tvdb_id` |
| `episodes.aired_at`                                          | the end of TVDB's `aired` date in UTC−12, the earliest time it is over everywhere: `2026-01-05` becomes `2026-01-06T12:00:00Z`                                                                  |

## Acceptance

- `[VC-1]` Under a fixed clock, request `library.refresh` through `RunTask`. It calls the stubs
  for exactly the titles marked yes below. `RefreshTitle` on movie D bypasses the policy and sets
  `refreshed_at`. When TMDB changes `original_language` from `hi` to `ja`, a refresh stores `ja`.
  For a series whose TVDB stub drops E2 without a file and E3 with
  one, moves TVDB id `104` from S01E04 to S02E01, and inserts `105` at S01E04: refresh deletes E2,
  keeps E3, and preserves the row and file of `104`. A rescan of `Show - S01E04.mkv` leaves that
  file on `104` and `105` without a file. If TVDB then swaps the episode numbers of `104` and
  `105`, both rows keep their ids and `104` keeps its file. — demonstrates `[SO-2]`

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

- `[VC-2]` Given a TVDB stub that accepts only the token it issued for key `k-test` and PIN
  `p-test`, and serves a series' episodes on three pages: two concurrent `Episodes` calls log in
  once and each return the episodes of all three pages. After the stub revokes the token, the next
  call logs in again and succeeds. A stub that answers `401` after a fresh login fails the call
  after one retry. — demonstrates `[SO-1]`
- `[VC-3]` Given a series in which TVDB episode `104` has a local file at `S01E04`, refresh
  with a response that drops `104`, puts `205` at `S01E04` and changes the series title.
  The scheduled job reports `episode_number_conflict` naming both ids, still refreshes another
  eligible title, and leaves the first series' title, episode rows, file links and `refreshed_at`
  unchanged. A third eligible movie whose TMDB stub answers 404 gets `tmdb_not_found` and keeps
  its `refreshed_at`. `RefreshTitle` on that series returns `FailedPrecondition`. When TVDB restores
  `104` at `S01E04` and reports `205` at `S01E05`, a successful refresh records `205`
  and clears the issue. — demonstrates `[SO-2]`
- `[VC-4]` Given TVDB stubs for series A with genres `drama` and `anime`, B with official
  seasons 0, 2023 and 2024, and C with seasons 1 and 2 and genre `drama`, a scan adds A as
  `anime`, B as `daily` and C as `standard`. After `UpdateSeries` sets C to `anime`, a refresh
  keeps `anime`. — demonstrates `[SO-1]`
- `[VC-5]` Given the setting `fr` and `en` and a TMDB stub where movie M has `original_language`
  `fr`, title `Intouchables` in `fr-FR` and `The Intouchables` in `en-US`, with an `en`
  translation titled `The Intouchables`: `Add` of M asks in `en-US` then `fr-FR`, stores
  `Intouchables`, `metadata_language` `fr` and the alternate title `The Intouchables`, and creates
  the folder `Intouchables (2011) {tmdb-77338}`. An English-original movie gets one `en-US` call
  and stores `en`. A series with `original_language` `fr` requests its TVDB episodes with `fra`
  and stores their French names. `RefreshTitle` on M makes one `fr-FR` call. After
  `UpdateLanguages` with `en` and `en`, the requested `library.refresh` run refreshes M although
  it was just refreshed, stores `The Intouchables` and `en`, and does not ask for the
  English-original movie. — demonstrates `[SO-3]`

## Caveats

- `[C-1]` TVDB's `aired` is a date without a time. Storing the end of that date in UTC−12 means an
  episode never counts as aired early, but it can count as aired up to about two days late. A
  later evolution can take exact air times from TVmaze, which needs no key, as HolyArrs does.
- ~~`[C-2]` Only English metadata is stored (`[KD-3]`). Titles show in English even when the
  operator searches in French.~~
- `[C-3]` TVDB licenses its API: a project key and, for some projects, a subscriber PIN, which
  TVDB sells at $11.99 a year. The deployment's project key logged in without a PIN on
  2026-12-02.
- `[C-4]` On 2026-12-02 the live API answered as `[CT-1]` describes, unlike TVDB's
  `swagger.yml`, which documents the `/{lang}` episode list without episodes. The `eng` list
  returns English names where the list without a language returns the original ones, Japanese for
  One Piece. The token lifetime of a month comes from the same file and was not observed.
- `[C-5]` A series TVDB does not list cannot be added (`[KD-4]`). Sonarr has the same limit.
- `[C-6]` An edit on TMDB or TVDB to a title `[CT-3.1]` considers settled shows up within 30 days.
  TMDB's `/movie/changes` and `/tv/changes` and TVDB's `/updates` would bring that down to a day,
  as Radarr does with its own change feed. On 2026-12-02, TVDB's feed listed 2,757 series and
  10,910 episode updates for one day, 28 pages of 500. TMDB's feed pages hold 100 ids, and its
  volume was not measured. For a library of about 500 titles, reading the feeds costs about as
  many calls as refreshing every title. The refresh does not use them, although the time of its
  previous run is in `task_runs` (`docs/database_schema.spec.md` `[CT-14]`).
- `[C-7]` TMDB marks some titles, such as silent films, with `xx`, no language. They are not
  added, because `original_language` is required and `language` holds only ISO 639-1 codes.
- `[C-8]` TVDB's swagger documents `genres` on the extended record, and thetvdb.com has an
  `anime` genre. Neither was checked against the live API with the deployment's key. A series
  whose seasons are numbered by year but whose episodes are not daily still matches its files,
  because a name without an air date falls back to season and episode numbers
  (`docs/release_parsing.spec.md` `[KD-6]`).
- `[C-9]` Each metadata language asks TMDB for one region, such as `fr-FR`, so a title whose
  French name differs in Quebec shows the name used in France. TMDB's poster for a language
  falls back to another language's poster when it has none. How TVDB answers `fra` for an episode
  without a French translation was not checked against the live API.
