---
title: Release Parsing and Episode Matching
status: amended
author: Antoine Bouteiller
date: 2026-12-09
module:
  - app/backend/internal/core/parser
related:
  - docs/library/library.spec.md
  - docs/profiles.spec.md
  - docs/database_schema.spec.md
---

## Why

The library scan reads the names of files Radarr and Sonarr wrote, and grabbing will read release
names from indexers. Both need the same answers Radarr and Sonarr give: the title, year or episode
numbers, quality, revision, release group, edition and languages. Their parsers encode a decade of
naming edge cases, backed by their parser test suites: 33 test files in Sonarr and 18 in Radarr
under `src/NzbDrone.Core.Test/ParserTests` on 2026-12-03. Armadarr ports them, and adds the step
that turns parsed episode numbers into catalog episodes.

- `[G-1]` Parse a movie name and an episode name as Radarr and Sonarr do.
- `[G-2]` Report quality in the values TRaSH custom formats compare against.
- `[G-3]` Map a parsed episode name to the episodes of a catalogued series.
- `[NG-1]` Evaluating custom formats, scoring and choosing releases. `docs/grabbing.spec.md` owns them.
- `[NG-2]` Finding which title a release name belongs to. Grabbing owns it, using `CleanTitle`.
- `[NG-3]` Scene and XEM numbering (`docs/library/library.spec.md` `[NG-8]`).
- `[NG-4]` Probing files. Quality comes from the name only.

## Design

- `[PI-1]` Same input, same answer as Sonarr and Radarr: their test cases are the acceptance
  corpus, and a divergence is a bug unless the skip list names it.
- `[PI-2]` Pure functions: the package reads no database, disk or network, so the scan and grabbing
  call it the same way.

| Decision                  | Choice                                                                                                                                                                                                                                                                                                                                                                            | Rationale                                                                                                                                                                                                                                                                                                                     |
| ------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `[KD-1]` Port             | Port Sonarr's and Radarr's parser regexes and logic to Go, and their parser test cases to table-driven Go tests.                                                                                                                                                                                                                                                                  | Re-deriving the rules would repeat their decade of fixes. Armadarr is licensed GPL-3.0, as both are (`[C-1]`).                                                                                                                                                                                                                |
| ~~`[KD-2]` Regex engine~~ | ~~`github.com/dlclark/regexp2`, compiled once at package initialization through `Compile` (`[CT-3]`).~~                                                                                                                                                                                                                                                                           | ~~The ported patterns are .NET regexes with lookarounds. The profiles sync uses the same engine (`docs/profiles.spec.md` `[KD-8]`).~~                                                                                                                                                                                         |
| `[KD-2.1]` Regex engine   | `github.com/dlclark/regexp2/v2`, compiled once at package initialization through `Compile` (`[CT-3]`).                                                                                                                                                                                                                                                                            | The ported patterns are .NET regexes with lookarounds. The profiles sync uses the same engine (`docs/profiles.spec.md` `[KD-8]`). Only v2 exports `ErrMatchTimeout`, which `[CT-3]` relies on.                                                                                                                                |
| `[KD-3]` Enum values      | `Source`, `Modifier` and `Language` carry Radarr's numbering for movies and Sonarr's for series.                                                                                                                                                                                                                                                                                  | TRaSH custom formats compare against those numbers (`docs/profiles.spec.md` `[KD-7]`).                                                                                                                                                                                                                                        |
| `[KD-4]` Unknown quality  | A name without a recognized quality parses with quality `Unknown`.                                                                                                                                                                                                                                                                                                                | Radarr and Sonarr do the same, and `media_files.quality` is `NOT NULL`.                                                                                                                                                                                                                                                       |
| `[KD-5]` File paths       | `ParseEpisodePath` parses the file name, then the parent folder joined with the file name, as Sonarr's `ParsePath` does.                                                                                                                                                                                                                                                          | Season-pack files are often named only `E01.mkv` inside a named folder.                                                                                                                                                                                                                                                       |
| `[KD-6]` Episode matching | `MatchEpisodes` tries, in order: the absolute numbers for an `anime` series, the air date for a `daily` series, then season and episode numbers. A match must find every number the name lists.                                                                                                                                                                                   | Sonarr's order. Attaching a file to part of the episodes it names would hide the rest.                                                                                                                                                                                                                                        |
| `[KD-7]` Air date         | An episode's air date is the UTC date of `aired_at` minus 36 h.                                                                                                                                                                                                                                                                                                                   | It inverts `docs/library/metadata.spec.md` `[CT-4]`, which stores the end of the date in UTC−12, so no date column is added.                                                                                                                                                                                                  |
| `[KD-8]` Match time limit | Every pattern matches with a `MatchTimeout` of 10 ms, and regexp2 checks deadlines every 5 ms. A match that times out counts as no match, so parsing goes on with the next pattern as on a miss, and the result names the pattern in `TimedOut`. A parse also has a budget of 250 ms: once it is spent, no further pattern is tried, and the result lists `budget` in `TimedOut`. | regexp2 backtracks, and release names come from indexers, so a name can take exponential time. A normal match takes far less than 10 ms. Sonarr tries up to 143 title patterns in turn, so a per-match limit alone would allow seconds per name. The default 100 ms check period would stretch a 10 ms limit to up to 200 ms. |

## Outcome

- `[SO-1]` Movie and episode names parse as in Sonarr and Radarr, including the names in the
  current library. — demonstrated by `[VC-1]`, `[VC-2]`, `[VC-5]`
- `[SO-2]` A parsed episode name maps to exactly the catalog episodes it names, or to none. —
  demonstrated by `[VC-3]`, `[VC-5]`
- `[SO-3]` No name makes a parse run much longer than its 250 ms budget, and a parse reports every
  pattern that timed out. — demonstrated by `[VC-4.1]`

## Contracts

### [CT-1.1] Parsing

~~`[CT-1]` exposed only the first season of an episode name, as `Season int`.~~

Kind: api · Anchor: `app/backend/internal/core/parser/parser.go#ParseMovie`, `app/backend/internal/core/parser/parser.go#ParseEpisode`, `app/backend/internal/core/parser/parser.go#ParseEpisodePath`, `app/backend/internal/core/parser/parser.go#ParseEpisodeQuality`, `app/backend/internal/core/parser/parser.go#CleanTitle`, `app/backend/internal/core/parser/parser.go#Qualities`

```go
// app/backend/internal/core/parser/parser.go
type MediaKind string // "movie" or "series"

type Quality struct {
	Name       string   // from the media kind's quality list, such as "WEBDL-1080p", or "Unknown"
	Source     int      // `[KD-3]`
	Resolution int      // 0, 480, 576, 720, 1080 or 2160
	Modifier   int      // movies only, `[KD-3]`
	Version    int      // 1, or 2 and above for a proper or repack
	Real       int
}

type Movie struct {
	Titles       []string
	Year         int // 0 when absent
	Edition      string
	Quality      Quality
	ReleaseGroup string
	Languages    []int
	TimedOut     []string // patterns whose match timed out, `[KD-8]`
}

type Episode struct {
	SeriesTitle     string
	Seasons         []int // every season the name lists, in order
	Episodes        []int
	Absolutes       []int
	AirDate         string // "2026-01-05", or ""
	FullSeason      bool
	Special         bool
	Quality         Quality
	ReleaseGroup    string
	Languages       []int
	TimedOut        []string // patterns whose match timed out, `[KD-8]`
}

func ParseMovie(name string) (Movie, bool)
func ParseEpisode(name string) (Episode, bool)
func ParseEpisodePath(path string) (Episode, bool)
// ParseEpisodeQuality reads only the quality of a series name. Resolution is 0 unless the name
// states it, never inferred from the source.
func ParseEpisodeQuality(name string) Quality
// CleanTitle normalizes a title as the media kind's app does, for `clean_title` columns.
func CleanTitle(kind MediaKind, title string) string
// Qualities lists the media kind's quality names in its app's order.
func Qualities(kind MediaKind) []string
```

When a parse succeeds, `media_files.quality` is `Quality.Name`, `quality_revision` is `Version`,
and `release_group` and `edition` come from the same result. The library owns the fallback for a
movie name that does not parse (`docs/library/scan.spec.md` `[CT-4]`).

An explicit `+`-separated season list followed by `EXTRAS`, `SUBPACK`, `Part` or `Vol` is not a
full-season pack. The qualifier may be bare, bracketed or parenthesized. `MULTi-SUBS` and its
separator variants are subtitle tags, not `MultiAudio` evidence; their attached subtitle languages
are excluded from `AudioLanguages` in both movie and episode parses.

~~`[CT-2]` used UUIDs for catalog episode ids.~~

### [CT-2.2] Episode matching

~~`[CT-2.1]` matched episode numbers against the first season of a multi-season name.~~

Kind: api · Anchor: `app/backend/internal/core/parser/match.go#MatchEpisodes`

```go
// app/backend/internal/core/parser/match.go
type CatalogEpisode struct {
	ID       int32
	Season   int
	Number   int
	Absolute int        // 0 when none
	AiredAt  *time.Time
}

// MatchEpisodes returns the ids of every episode e names, or ErrNoMatch.
func MatchEpisodes(seriesType string, e Episode, catalog []CatalogEpisode) ([]int32, error)

var ErrNoMatch = errors.New("episodes not in the catalog")
```

Season and episode numbers match only when the name lists exactly one season. The library scan
reports `ErrNoMatch` as `unmatched_file` (`docs/library/scan.spec.md` `[CT-1]`).

### [CT-3] Pattern compilation

Kind: api · Anchor: `app/backend/internal/core/parser/compile.go#Compile`, `app/backend/internal/core/parser/internal/rx/rx.go#Compile`

```go
// app/backend/internal/core/parser/compile.go
const (
	MatchTimeout = 10 * time.Millisecond
	ParseBudget  = 250 * time.Millisecond
	checkPeriod  = 5 * time.Millisecond // passed to regexp2.SetTimeoutCheckPeriod once, at package initialization
)

// Compile compiles a .NET pattern with opts and MatchTimeout.
func Compile(pattern string, opts regexp2.RegexOptions) (*regexp2.Regexp, error)
```

Every regexp2 pattern in Armadarr is compiled through `Compile`: the parser's, and the TRaSH custom
format patterns (`docs/profiles.spec.md` `[KD-8]`). A match error wrapping
`regexp2.ErrMatchTimeout` counts as no match. The parser treats a match that exceeds regexp2's
backtracking stack limit the same way, and lists its pattern in `TimedOut`. `ParseBudget` applies
to the parser only. A custom format evaluation is bounded by `MatchTimeout` per pattern.

## Acceptance

- `[VC-1]` The ported test cases of Sonarr's and Radarr's `ParserTests` pass, except a skip list in
  the test package giving a reason for each case. — demonstrates `[SO-1]`
- `[VC-2]` Names from the current library parse as below. — demonstrates `[SO-1]`

  | Name                                                                                            | Result                                                |
  | ----------------------------------------------------------------------------------------------- | ----------------------------------------------------- |
  | `Life of Pi (2012) {tmdb-87827} - [Bluray-1080p Proper][AC3 5.1][x265]-YAWNTiC.mkv`             | `Bluray-1080p`, version 2, group `YAWNTiC`, year 2012 |
  | `Mr. Nobody (2009) {tmdb-31011} - {edition-Theatrical} [Bluray-1080p][DTS 5.1][x265]-LiNUX.mkv` | edition `Theatrical`, group `LiNUX`                   |
  | `Star Wars (1977) {tmdb-11} - [DSNP][WEBDL-1080p][EAC3 Atmos 5.1][h264]-PiRaTeS.mkv` as a movie | `WEBDL-1080p`, source `7`                             |
  | `Show.S01E01.1080p.WEB-DL.DDP5.1.H.264-GRP.mkv` as a series                                     | season 1, episode 1, `WEBDL-1080p`, source `3`        |
  | `Season 01/E02.mkv` under the folder `Show (2020)` through `ParseEpisodePath`                   | season 1, episode 2                                   |

- `[VC-3]` `MatchEpisodes` over a catalog with S01E01 to S01E03, absolute 1 to 3, and S01E02 aired
  `2026-01-05` (`aired_at` `2026-01-06T12:00:00Z`): `S01E02E03` returns E2 and E3. `S01E03E04`
  returns `ErrNoMatch`. Absolute 3 returns E3 for `anime` and `ErrNoMatch` for `standard`. Air date
  `2026-01-05` returns E2 for `daily`. — demonstrates `[SO-2]`
- ~~`[VC-4]` With a test-registered pattern `^(a+)+$` placed before the episode patterns,
  `ParseEpisode` of 40 `a` characters followed by `b`, then `.S01E01.mkv`, returns within 100 ms,
  parses season 1 episode 1 from the later patterns, and lists the test pattern in `TimedOut`.
  With 40 copies of that pattern registered, a parse returns within 400 ms and lists `budget` in
  `TimedOut`. — demonstrates `[SO-3]`~~
- `[VC-4.1]` With a test-registered pattern `^(a+)+$` placed before the episode patterns,
  `ParseEpisode` of 22 `a` characters followed by `b`, then `.S01E01.mkv`, returns within 100 ms,
  parses season 1 episode 1 from the later patterns, and lists the test pattern in `TimedOut`.
  With 40 copies of that pattern registered, a parse returns within 400 ms and lists `budget` in
  `TimedOut`. Sonarr rejects a name that starts with 24 or more letters and digits as a hashed
  release before trying any title pattern, so the 41-character prefix of `[VC-4]` never reaches
  the test pattern; 23 characters still backtrack for about 100 ms. — demonstrates `[SO-3]`
- `[VC-5]` `ParseEpisode` of `Show.S01-S03.1080p.BluRay.x264-GRP` returns a full season with
  `Seasons` 1, 2 and 3. `MatchEpisodes` of a name listing seasons 1 and 2 with episode 1 returns
  `ErrNoMatch`. — demonstrates `[SO-1]`, `[SO-2]`

## Caveats

- `[C-1]` The ported code comes from Sonarr and Radarr, both GPL-3.0, so Armadarr is GPL-3.0:
  `LICENSE` holds the license text and `flake.nix` declares `gpl3Only`.
- `[C-2]` Radarr and Sonarr keep changing their parsers. The port follows their `develop` branch
  at the time it is written, and later fixes are ported by hand.
- `[C-3]` `Real` is parsed but no column stores it, so a `REAL.PROPER` and a `PROPER` of the same
  file look the same in the library.
- ~~`[C-4]` regexp2 checks deadlines against a clock that ticks every check period and adds one
  period to each deadline, so a timed-out match runs for 15 to 20 ms. `SetTimeoutCheckPeriod` is
  global, and its clock goroutine wakes every 5 ms only while a deadline is pending. The budget is
  checked between patterns, so a parse can exceed 250 ms by one match.~~
- `[C-4.1]` regexp2 checks deadlines against a clock that ticks every check period and adds one
  period to each deadline, so a timed-out match runs for 15 to 20 ms. `SetTimeoutCheckPeriod` is
  global, and its clock goroutine wakes every 5 ms until 1 s after the last deadline. The budget is
  checked before every match, including each match of a pattern that matches many times, so a
  parse can exceed 250 ms by one match.
- `[C-5]` The 10 ms limit and the 250 ms budget are not measured against real names. A slow machine
  that pushes a legitimate match past 10 ms makes that pattern miss and records `parse_timeout`
  (`docs/library/scan.spec.md` `[CT-1]`).
- `[C-6]` The limits are wall-clock time. When more parses run at once than there are CPUs, a
  waiting goroutine's legitimate match can pass 10 ms and miss: 64 parallel parses on 10 CPUs timed
  out about 1 parse in 100, and 10 timed out none. Callers run at most `GOMAXPROCS` parses at
  once. regexp2's clock goroutine also lags under load and can report a timeout microseconds into a
  match; a match that reports a timeout before 10 ms have passed runs again, up to three times.
- `[C-7]` Radarr formats a reversed name's `char[]` into the title, so Radarr fails to parse a
  name written backwards. The port reverses it as Sonarr does, and parses it.
- ~~`[C-8]` `Episode.Season` holds only the first season of a multi-season pack, although the port
  parses them all (`docs/grabbing.spec.md` `[C-1]`).~~
