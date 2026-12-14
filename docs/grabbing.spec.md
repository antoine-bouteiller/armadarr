---
title: Grabbing
status: amended
author: Antoine Bouteiller
date: 2026-12-12
module:
  - app/backend/internal/core/grabbing
  - app/backend/internal/core/activity
  - app/backend/internal/core/parser
  - app/backend/internal/core/downloadclients
  - app/backend/internal/services/grabbing
  - app/backend/internal/services/downloads
  - app/backend/internal/database/migrations
  - app/backend/cmd/armadarr
  - proto/armadarr/v1/grabbing.proto
  - proto/armadarr/v1/download_clients.proto
  - app/frontend/src/features/library
  - app/frontend/src/features/download-clients
  - app/frontend/src/features/downloads
  - app/frontend/src/features/issues
related:
  - docs/indexers/indexers.spec.md
  - docs/indexers/rss.spec.md
  - docs/library/catalog.spec.md
  - docs/library/metadata.spec.md
  - docs/release_parsing.spec.md
  - docs/profiles.spec.md
  - docs/download_clients.spec.md
  - docs/database_schema.spec.md
  - docs/tasks.spec.md
---

## Why

Armadarr replaces Sonarr's and Radarr's release search. RSS misses releases that left the feed
before a title was added, so a daily search fills the gaps. Interactive search shows what the
indexers returned and lets the operator pick any release, even one Armadarr would reject.

- `[G-1]` Search for Missing movies and Missing episodes of selected seasons, evaluate releases
  against the title's quality profile, and send the winner to the download client.
- `[G-2]` Prefer an eligible full-season pack over singles of the same season.
- `[G-3]` Grab a multi-season pack as one download covering several full seasons.
- `[G-4]` Never **automatically** grab an episode before it airs.
- `[G-5]` RSS evaluates new releases for Missing items and upgrades. No backlog search for upgrades.
- `[G-6]` Interactive search shows scored results and never picks on the operator's behalf.
- `[G-7]` Tell the operator which Missing items the daily search left without a grab.
- `[NG-1]` Automatic season-pack grabs for a season that has not fully aired.
- `[NG-2]` Blocking dangerous file extensions. qBittorrent's excluded file names setting does it.
- `[NG-3]` Importing downloads. A grab records intended coverage, not the torrent's contents.

## Design

- `[PI-1]` Evaluate before fetching. An indexer result is an offer, not proof of content. Only a
  submission needs the magnet or torrent file.
- `[PI-2]` One evaluation for all entry points. Automatic selection consumes the verdict.
  Interactive search displays it, including for rejected results.

| Decision                        | Choice                                                                                                                                                                                          |
| ------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `[KD-1]` Season pack first      | Within a search tier or RSS batch, an eligible full pack beats singles of the same season, whatever their scores. Pack preference never turns a rejection into a grab.                          |
| `[KD-2]` Air dates              | Check **every** covered episode. `aired_at IS NULL` or `aired_at > now` rejects the whole release. Equality passes.                                                                             |
| `[KD-3]` Multi-season packs     | Expand exactly the named seasons. At least one covered item is wanted. Unselected seasons may ride along if they pass `[KD-2]` and the existing-file check; grabbing does not select them.      |
| `[KD-4]` Original audio         | Gate on the title's `original_language`. No named audio language means original. A `MULTi` audio tag includes the original, even beside an explicit dub. This reads the name, not the tracks.   |
| `[KD-5]` One destination        | While any client is enabled, exactly one enabled client is the default. Every grab uses it, with per-kind categories. No failover.                                                              |
| `[KD-6]` Manual choice          | In interactive search every rejection is advice. An override still needs a valid library target and a deliverable torrent. It never changes future automatic decisions.                         |
| `[KD-7]` Tracking is not a grab | Downloads links an in-category torrent to a unique library match without knowing who added it. Only a confirmed Armadarr submission writes `grabbed` history.                                   |
| `[KD-8]` Nothing grabbed        | Each Missing movie and Missing episode that a completed daily search leaves unreserved is one issue (`[CT-7]`). A failed submission counts as nothing grabbed. A reserved item is not an issue. |

## Outcome

- `[SO-1]` Missing items are found after they leave a feed. Only RSS looks for upgrades without an
  operator request. — demonstrated by `[VC-1]`, `[VC-2]`
- `[SO-2]` An automatic grab fills or upgrades library items without sacrificing an existing file
  to get the rest of a pack. — demonstrated by `[VC-3]`, `[VC-4]`, `[VC-5]`
- `[SO-3]` The operator sees why a result ranks or fails, can grab a rejected result, and knows
  which media the grab links to. — demonstrated by `[VC-6]`, `[VC-7]`
- `[SO-4]` The client receives one torrent per chosen release, linked in activity to its movie or
  episodes. Removal through Armadarr blocklists; removal in qBittorrent does not. Disappearance
  alone never blocklists. — demonstrated by `[VC-8]`, `[VC-9]`, `[VC-10]`
- `[SO-5]` Downloads tracks a uniquely matched torrent already in the client without grab history,
  reserving its coverage without a prompt or duplicate add. — demonstrated by `[VC-11]`, `[VC-12]`
- `[SO-6]` After each completed daily search, Issues lists every Missing movie and episode left
  without a grab or a tracked download. The list clears an item at the next completed search that
  finds it grabbed, reserved or no longer Missing. — demonstrated by `[VC-13]`

## Contracts

### [CT-1] Entry points and search tiers

Kind: boundary · Anchor: `app/backend/internal/core/grabbing/automatic.go#searchMissing`, `app/backend/internal/core/grabbing/automatic.go#Evaluate`, `app/backend/cmd/armadarr/main.go#runWithGuide`

| Entry point                                                                 | Targets                                                             | Indexer call                                     | Auto-submit |
| --------------------------------------------------------------------------- | ------------------------------------------------------------------- | ------------------------------------------------ | ----------- |
| `grabbing.search_missing`, daily `0 6 * * *` server local time, **Run now** | Missing movies and episodes, incl. gaps in Partial seasons          | `Search(Automatic, Regular)`, then `LastResort`  | Yes         |
| Request approval (`docs/requests.spec.md` `[CT-4]`)                         | The approved Missing movie or gaps in the requested seasons only    | `Search(Automatic, Regular)`, then `LastResort`  | Yes         |
| `rss.Evaluator.Evaluate(ctx, []indexers.Release)`                           | Missing items and upgrades of available movies and selected seasons | None. The whole batch is evaluated together      | Yes         |
| **Interactive search** on a movie, season or episode                        | The search target, Missing or not                                   | `Search(Interactive, …)` once; covers both tiers | No          |

```text
searchMissing(ctx)
  uncovered := catalog.Missing()          # docs/library/catalog.spec.md [CT-4.2], [CT-5]; not "no file"
  for tier in [Regular, LastResort]:
    offers  := ∪ Search(Automatic, tier, query(t)) ∀ t ∈ uncovered   # season: packs + gap releases
    winners := choose(evaluate(offers))                               # [CT-3]
    offers  += ∪ Search(Automatic, tier, query(e)) ∀ episode e ∈ uncovered − coverage(winners)
    winners := choose(evaluate(offers))
    submit(winners)
    uncovered -= coverage(winners)        # even if submit failed: no escalation on submit errors

query(t) = {catalog ids, title, alternate titles, year, HasSeason, season, episode}
```

| Condition                                                 | Effect                                                      |
| --------------------------------------------------------- | ----------------------------------------------------------- |
| Eligible regular winner covers the target                 | No last-resort query for it. Regular S01E01 covers E01 only |
| Empty tier, source in backoff                             | Contributes no candidate                                    |
| Local read error (including during `Fetch`), cancellation | Stop the search; do not escalate                            |

A season or episode query has `HasSeason=true`, including season `0` for specials (`S00`).

Wiring: register the job with the task manager (`docs/tasks.spec.md` `[CT-1.1]`) and pass the
production evaluator to `rss.New` before the manager starts.

```text
Evaluate(ctx, batch) error
  no winners                        → nil
  submission or storage failure     → error   # RSS may replay the whole batch, incl. successes
                                               # (docs/indexers/rss.spec.md [CT-1.1])
```

### [CT-2] Title, coverage and language

Kind: invariant · Anchor: `app/backend/internal/core/grabbing/match.go#MatchParsed`, `app/backend/internal/core/grabbing/match.go#Languages`

```text
match(release, kind, target?) → (title, coverage) | rejection
  p     := ParseMovie | ParseEpisode
  title := the unique catalog title whose title or alternate title == CleanTitle(p)
  movie: p.year and catalog year both known → must be equal
  coverage := table below; empty or unknown → rejection
  # target is a hint only: wrong remake, ambiguous title, unresolvable coverage → rejection,
  # never the searched ID. RSS has no target and must resolve a unique title.
```

| Parsed release                                   | Coverage                                                                                          |
| ------------------------------------------------ | ------------------------------------------------------------------------------------------------- |
| Movie                                            | The matched movie                                                                                 |
| Named episodes, anime absolute numbers, air date | `MatchEpisodes` IDs (`docs/release_parsing.spec.md` `[CT-2.2]`); none on error                    |
| Full season, multi-season pack                   | Every catalog episode of **each** named season, selected or not. Absent or empty season → unknown |
| Season part, extras with no episode list         | Unknown. Never expand the season or infer from the query                                          |

Interactive search scores even a wrong-item row with the **searched** title's profile. If the
inputs cannot be evaluated, the score is unknown.

```text
languages(p, kind, title) → set of ISO 639-1 base codes
  for id in p.audio_languages:             # exclude subtitle-qualified tags before mapping language IDs
    -2 Original → title.original_language
     0 Unknown  → skip
     other      → base(kind.languageTable[id])    # 26 = Hindi (movie), Arabic (series)
  if set is empty                         → {title.original_language}
  if standalone MULTi audio tag (i, not MULTi-Subs) → += title.original_language

audioGate     := title.original_language ∈ languages
languageCF(c) := evaluated against the same set
```

### [CT-3] Profile evaluation and automatic selection

Kind: invariant · Anchor: `app/backend/internal/core/grabbing/evaluation/evaluate.go#Evaluate`, `app/backend/internal/core/grabbing/evaluation/choose.go#Choose`

Inputs: the title's current synced profile, its scored formats, and the size definition of the
parsed quality. Never the guide index Settings uses (`docs/profiles.spec.md` `[CT-1]`).

```text
# 1. Score
score(release, profile):
  for f in profile.formats:
    groups := f.specifications grouped by implementation
    cond(c) := timeout(c) ? false : matches(c) XOR c.negate   # timeout → issue (profiles [KD-8])
    group ok ⇔ ∀ required c: cond(c)  ∧  ∃ c: cond(c)
    if ∀ groups ok: total += profile.score[f]                 # negative scores included
  unknown implementation → format unsupported → score incomplete → no automatic winner

matches(c) compares against the parse:
  source, resolution, movie quality modifier, language ([CT-2] set), series release type
  release title, release group → parser.Compile, case-insensitive
  indexer flags                → no flags (indexers.Release has none)
```

```text
# 2. Eligibility — reject unless all hold
quality ∈ allowed ladder item                         # a quality group is one rank
score ≥ min_format_score
[KD-2] air dates, [KD-4] original audio
not blocklisted
no covered item downloading or awaiting import        # imported + seeding does not reserve
size:
  size unknown or no definition → skip
  minutes := movie.runtime ?? 110
           | Σ covered episode.runtime ?? series.runtime   # all covered episodes
  minutes unknown → reject                                 # never assume one episode
  min ≤ MiB / minutes ≤ (max ?? ∞)                         # inclusive
```

```text
# 3. Existing files — every distinct covered file must be an upgrade
old := evaluate(file.scene_name ?? file.filename, file.quality, file.revision, file.size)
isUpgrade(new, old) :=
  upgrades enabled ∧ rank(new) ≥ rank(old) ∧ (
       rank(new) > rank(old) ∧ old.quality below cutoff
    ∨  same quality ∧ new.revision > old.revision
    ∨  ¬(same quality ∧ new.revision < old.revision)
       ∧ rank(new) = rank(old)
       ∧ new.score − old.score ≥ max(1, min_upgrade_format_score)
       ∧ old.score < cutoff_format_score )
# seeders and size never make an upgrade
```

```text
# 4. Choose disjoint winners
order eligible by:
  full pack first,
  rank desc, score desc, wanted items covered desc,
  |size − preferred| asc (when known),
  source priority, indexer ID, release name, listing order   # never arrival time
claimed := ∅
for c in order:
  if coverage(c) ∩ claimed = ∅: winners += c; claimed ∪= coverage(c)
# a multi-season pack found by several searches is submitted once
```

### [CT-4] Interactive search and manual attribution

Kind: boundary · Anchor: `proto/armadarr/v1/grabbing.proto`, `app/backend/internal/services/grabbing/service.go#Grab`, `app/frontend/src/features/library/release-search.svelte`

```text
# private listener only
Search(target: movie ID | series ID + season | episode ID)
  → stream:
      started{eligible indexers[{ID, name}]}
      indexer searched{indexer ID, failure?}     # once per indexer that answered, in answer order
      results{rows[{handle, release title, indexer, quality, size, seeders, leechers, score,
                    matched formats, matched movie | episodes, matches target,
                    quality allowed by profile, rejection reasons}], truncated}
Grab(handle, acknowledged rejection reasons, corrected movie ID | episode IDs?)
  → download ID | submission error
```

```text
group(row):
  ¬matches target  → 3 "Wrong or unmatched"      # wrong movie, year or coverage; score never moves it
  rejections ≠ ∅   → 2 "Matched but rejected"    # show why
  else             → 1 "Ready to grab"
within a group: score desc, unscored last; no row preselected; show score, with matched formats in its tooltip

"Hide invalid quality": checked on each new search
  hides ¬(quality allowed by profile) in all groups; shows hidden count
  other rejections never hide a row; toggling never re-searches or changes eligibility
```

| Count    | Display                  | Unknown | Zero |
| -------- | ------------------------ | ------- | ---- |
| Seeders  | green ↑ + count, labeled | `—`     | `0`  |
| Leechers | red ↓ + count, labeled   | `—`     | `0`  |

While the search runs, the dialog lists each eligible indexer as searching, answered or failed
with its reason. With the results, it lists only the failed indexers.

Handles are opaque, search-bound, held ≤ 30 min in a bounded server cache. The browser cannot
submit a URL or magnet instead. Searching, sorting and filtering never fetch or submit. An
in-flight handle returns `Unavailable`; a stale correction returns `Aborted`.

```mermaid
flowchart TD
  C["Click Grab / Grab anyway"] --> H{"handle valid?"}
  H -- "expired or evicted" --> NS["Require a new search"]
  H -- yes --> M{"row matches target?"}
  M -- no --> T["Ask for library item"]
  T -- "operator confirms target" --> R
  M -- yes --> R["Re-evaluate"]
  R --> N{"new rejection not acknowledged?"}
  N -- yes --> U["Show updated reasons; wait for a fresh click"]
  N -- no --> O{"operational failure? (target deleted, no client)"}
  O -- yes --> E["Error, not overridable"]
  O -- no --> S["Submit [CT-5]"]
```

Matched rows submit in one click: **Grab** when eligible, **Grab anyway** when rejected. Neither
asks to confirm the matched title. The click acknowledges only the reasons shown on that row.

| Search target  | Correction offered for a wrong or unmatched row                                       |
| -------------- | ------------------------------------------------------------------------------------- |
| Movie          | The searched movie                                                                    |
| Single episode | The searched episode                                                                  |
| Season         | Named episodes resolved against the series; else the operator picks explicit episodes |

Never attach an unmatched release to every episode of a season. Record the confirmed target, not
a conflicting parse, as the [Radarr][radarr-grab] and [Sonarr][sonarr-grab] grab handlers do.

### [CT-5] Submission, activity and removal

Kind: boundary · Anchor: `app/backend/internal/core/grabbing/submission.go#deliver`, `app/backend/internal/core/activity/grab.go#Accepted`, `app/backend/internal/core/activity/removal.go#Removed`

The happy path, serialized on overlapping coverage or torrent identity:

```mermaid
sequenceDiagram
  participant G as Grabbing
  participant DB as Database
  participant I as Indexers
  participant Q as Queue (default client)
  G->>DB: recheck default client, catalog, active downloads, blocklist
  G->>I: Fetch(release)
  I-->>G: magnet or torrent file, max 8 MiB
  G->>G: resolve torrent identity
  G->>DB: lock routing and verify the default again
  G->>Q: Add(source, category for media kind)
  Q-->>G: accepted
  G->>DB: unlock routing
  G->>DB: one tx, grabbed row per movie or covered episode
```

Every other outcome stops at one step:

| Step     | Outcome                                                                                     | Effect                                                                                     |
| -------- | ------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------ |
| Recheck  | No default client, or the release is no longer submittable                                  | Fail before `Fetch`                                                                        |
| Recheck  | An active torrent on that client is already linked to this coverage by `[CT-5]` or `[CT-6]` | Return its ID. No `Add`, no history                                                        |
| Fetch    | Definite failure                                                                            | No coverage, no blocklist. The grab statistic still counts                                 |
| Identity | No listing hash, magnet or bencoded `info` to derive it from                                | No `Add`                                                                                   |
| Identity | Resolved hash is blocklisted, or already present on that client (`[CT-6]`)                  | No `Add`                                                                                   |
| Add      | Definite refusal                                                                            | No history, coverage or blocklist. No retry this run; a later run or RSS replay may retry  |
| Add      | Unconfirmed outcome (e.g. timeout or generic duplicate error)                               | Fence both hashes and overlapping coverage across defaults; automatic skips, manual errors |

The final default check and `Add` are atomic with respect to routing changes; `Fetch` never holds
that lock. An unresolved attempt is cleared only after a successful reconciliation of its own
client or deletion of that client's configuration.

An accepted add changes no file, season selection or availability. The operator may confirm a
_different_ torrent with overlapping coverage; it never cancels the first, and a conflicting link
is never reassigned silently.

```text
grabbed row
  download_id   client queue item ID (client's own convention; never from title, never assume v1)
  source_title  release name
  data          {indexer name+ID, client name+ID, parsed quality, origin: automatic | manual}
                (docs/database_schema.spec.md [CT-8])

client settings JSON: {movie_category, series_category}   (docs/database_schema.spec.md [C-2])
```

Default client, maintained in the same transaction as client changes:

```text
upgrade existing install → lowest-ID enabled client becomes default, if any
enable first client      → becomes default
enable another           → default unchanged
switch on /settings/download-clients
disable or remove last   → default cleared
any change               → enabled clients ≠ ∅ ⇒ default is one of them
```

Never send HTTP URLs to the client. Never put source URLs, magnets, passkeys or torrent bytes in
responses, history, errors or logs. Correlate activity with the **originating client's** queue by
item ID or its proven alternate hash, never title or category.

```mermaid
stateDiagram-v2
  [*] --> Tracked: Add accepted, or [CT-6] link
  Tracked --> Tracked: client unreachable, stale session, failed or cancelled delete
  Tracked --> Tracked: accepted but not yet observed (up to 2 minutes)
  Tracked --> Blocklisted: manual or stalled delete acknowledged
  Tracked --> Released: settled import cleanup acknowledged
  Tracked --> Released: absent on a successful poll, not the first after restart
  Tracked --> Pending: absent on the first successful poll after restart, no removal recorded
  Pending --> Blocklisted: operator confirms removal with blocklist
  Pending --> Released: operator confirms removal without blocklist
  Blocklisted --> [*]
  Released --> [*]
```

| State       | Coverage                         | Blocklist                                               |
| ----------- | -------------------------------- | ------------------------------------------------------- |
| Tracked     | Reserved until imported          | —                                                       |
| Pending     | Only this grab's coverage held   | —                                                       |
| Released    | Freed; same release grabbable    | None                                                    |
| Blocklisted | Freed; another release grabbable | This release, for its movie or series (once per series) |

- Leaving Tracked for an unimported grab writes `download_failed` with the removal origin, in the
  same transaction as any blocklist entry. The Armadarr delete confirmation says it will blocklist.
- An accepted add gets up to two minutes to appear: qBittorrent can acknowledge a torrent file
  before asynchronous insertion, later than the two-second poll. Once observed or past the grace
  period, normal absence rules apply.
- Only an acknowledged delete of a freshly verified live item identifies an Armadarr removal.
  Items already gone are left to normal poll absence. `docs/download_clients.spec.md` `[CT-5.1]`
  keeps its session-ID check.
- Manual and stalled removal blocklist a `[CT-6]`-linked torrent for its matched title without a `grabbed` row. Settled import cleanup (`docs/importing.spec.md` `[CT-8]`) does not. An unlinked
  torrent has no title to blocklist.
- Blocklist match: either known hash of the torrent across indexers within the title. Keep the
  client's queue ID for activity correlation. Hashless listing: SHA-256 of the exact listing
  title + indexer first, then resolved hashes before `Add`. The title stored for display may be redacted.
- Removing a seeding torrent never removes an imported file from the catalog.

### [CT-6] Reconcile a live queue item

Kind: boundary · Anchor: `app/backend/internal/core/activity/poll.go#Reconcile`, `app/backend/internal/core/downloadclients/queue_activity.go#reconcileActivity`, `proto/armadarr/v1/download_activity.proto`

On each successful poll, the first matching row decides an item `(client ID, client item ID)`:

| #   | Condition                                                                        | Link                                       | Coverage reserved                    | Issue                     |
| --- | -------------------------------------------------------------------------------- | ------------------------------------------ | ------------------------------------ | ------------------------- |
| 1   | A grab or operator confirmation is recorded for the item                         | The recorded one; a rename never undoes it | While downloading or awaiting import | None                      |
| 2   | Category is not one of **that client's** movie or series categories, or is unset | None; item stays visible in Downloads      | None                                 | None                      |
| 3   | Unique and complete match under `[CT-2]`                                         | Automatic, shown at once                   | While downloading or awaiting import | None                      |
| 4   | No catalog match                                                                 | None                                       | None                                 | None                      |
| 5   | Competing matches, or an identifiable series with unresolved episodes            | None until the operator confirms           | None until the operator confirms     | Client, item ID, mismatch |

```text
unique and complete :=
  movie:  one title match consistent with the parsed year
  series: one title match ∧ every named episode resolves ∧ every named season of a pack resolves
  category used for both kinds → unique across both
```

- Linking is identification, not selection. It never calls `Fetch` or `Add`, writes `grabbed`,
  or raises a confirmation issue. A profile rejection is no reason to add another torrent. The
  link is rebuilt on restart.
- The row 5 issue offers one action: confirm the movie or the exact episode set. The confirmation
  is recorded as the operator's decision, not a grab. Dismissing only hides the issue.
- If a proven alternate hash becomes the live queue key, update the link in place and clear
  pending removal. Imports correlated by either hash still count for that link.
- Never add the same torrent again while it is present on that client, whatever its attribution.

### [CT-7] Nothing-grabbed issues

Kind: invariant · Anchor: `app/backend/internal/core/grabbing/automatic.go#reconcileNothingGrabbed`

```text
after both tiers of a searchMissing run that did not stop early:
  reserved := activity Reservations, read after the last submission
  set      := { item ∈ Missing at run start | item is a movie or an episode, item ∉ reserved }
  Reconcile(source grabbing.search_missing, scope "missing/nothing_grabbed", set)

issue(item) = {reason: nothing_grabbed, params: {}, subject:}
  movie   → "<title> (<year>) {tmdb-<tmdb id>}"            # "<title> {tmdb-<tmdb id>}" without a year
  episode → "<series subject> S<season, 2 digits>E<episode, 2 digits>"
```

- Only the library-wide missing search reconciles these issues. An approval search leaves them unchanged.
- A run that stops on a local read error or cancellation (`[CT-1]`) reconciles nothing, so the
  last completed run's set stays.
- A failed submission does not stop the run. Its items stay in the set, beside the run failure
  (`docs/tasks.spec.md` `[KD-5]`).
- The TMDB token keeps subjects unique within the scope: two titles may share a name and year.
- The issue has no fix link (`docs/tasks.spec.md` `[CT-5]`).

## Acceptance

- `[VC-1]` Scheduled job with an Upcoming movie, a Missing movie and a Partial season missing E01
  and E02. Regular sources return a wrong-year remake and S01E01. The client receives the
  last-resort movie and regular E01. Only E02 goes to last resort. No query for the Upcoming
  movie. — demonstrates `[SO-1]`
- `[VC-2]` A movie with a file below cutoff gets no daily query. — demonstrates `[SO-1]`, `[SO-4]`

  | `Evaluate` batch                                 | Result                      |
  | ------------------------------------------------ | --------------------------- |
  | A better allowed release                         | One add                     |
  | Same batch replayed after another release failed | No second add for the movie |
  | Only rejections                                  | `nil`, no fetch             |

- `[VC-3]` S01 selected, S03 not. Eligible S01 singles score 100; a full S01+S03 pack scores 20;
  floor 10. S02 is never in coverage. — demonstrates `[SO-2]`

  | S03 state                                      | Client receives                 |
  | ---------------------------------------------- | ------------------------------- |
  | All aired, no files                            | Pack only; S03 stays unselected |
  | One episode `aired_at == now`                  | Pack only                       |
  | One episode undated                            | Singles                         |
  | One episode airs 1 s in the future             | Singles                         |
  | One episode has a file the pack cannot upgrade | Singles                         |

- `[VC-4]` English-original movie with French metadata. — demonstrates `[SO-2]`

  | Release                                    | Result            |
  | ------------------------------------------ | ----------------- |
  | Untagged, `MULTi.FRENCH`                   | Passes audio gate |
  | `FRENCH`, `FRENCH.MULTi-Subs`              | Fails audio gate  |
  | French alternate title                     | Matches the movie |
  | Anime, two absolute episodes, one resolves | No automatic grab |

- `[VC-5]` Profile: +30 format requiring a title and a source condition, −25 group format,
  floor 10. — demonstrates `[SO-2]`

  | Case                                                       | Result         |
  | ---------------------------------------------------------- | -------------- |
  | Release matches both formats                               | 5 → rejected   |
  | Release matches only +30                                   | 30             |
  | Same quality and revision, old file 25, min upgrade step 6 | Not an upgrade |
  | Same, min upgrade step 5, old below cutoff                 | Upgrade        |
  | 2 × 45 min pack, max 10 MiB/min, 900 MiB                   | Passes         |
  | Same, 901 MiB                                              | Rejected       |

- `[VC-6]` Interactive search results. — demonstrates `[SO-3]`

  | Release                           | Score |
  | --------------------------------- | ----- |
  | Eligible                          | 20    |
  | Eligible                          | 40    |
  | Correct title, wrong audio        | 60    |
  | Correct title, disallowed quality | 80    |
  | Wrong year, allowed quality       | 100   |

  ```text
  new search:            Ready [40, 20] | Rejected [60]     | Wrong [100] | 1 hidden
  uncheck filter:        Ready [40, 20] | Rejected [80, 60] | Wrong [100]   # no new search
  Grab anyway on 80:     only its torrent reaches the client, no prompt
  80 blocklisted after render → click shows the new reason, submits nothing until clicked again
  expired handle         → nothing sent
  any response           → no private indexer torrent URL
  ```

- `[VC-7]` Unparseable result in a season search: no download without episode IDs. Confirm E02
  and E03: one torrent, history for E02 and E03 only. In a single-episode search the searched
  episode is offered. — demonstrates `[SO-3]`
- `[VC-8]` Clients and categories. — demonstrates `[SO-4]`

  ```text
  enable A (only client)         → A is default, no extra action
  enable B                       → A stays default
  default := B, categories films / tv
  submit movie magnet            → B, films
  submit hashless listing → 2-episode torrent file → B, tv; 2 grabbed rows with its queue ID
  B refuses definitively         → no grabbed row, no fallback to A
  B accepts again                → a later run can submit the refused release
  switch while Add is in flight   → routing waits for Add to finish
  unconfirmed Add on B, switch A  → no overlapping Add until B reconciles or is removed
  ```

- `[VC-9]` Unimported tracked torrent for a Missing movie. — demonstrates `[SO-4]`

  | Removal                              | Same hash from another indexer | Different release |
  | ------------------------------------ | ------------------------------ | ----------------- |
  | Through Armadarr                     | Ineligible                     | Eligible          |
  | In qBittorrent, then successful poll | Eligible                       | Eligible          |
  | Already gone at Armadarr delete      | Eligible                       | Eligible          |
  | Failed Armadarr delete, or lost poll | No blocklist entry             | —                 |

- `[VC-10]` Restart after the client deletes a tracked torrent before Armadarr records it. After a
  successful poll confirms absence: no blocklist and no re-grab until the operator decides.
  Removal without blocklist makes the release eligible again. A returning alternate key instead
  restores the existing link without a failure or loss of import credit. — demonstrates `[SO-4]`
- `[VC-11]` A fresh poll finds `Oppenheimer.2023.1080p.BluRay.DTS-HD.MA.5.1.x264` in `movies`, no
  grab history, one matching _Oppenheimer (2023)_. — demonstrates `[SO-5]`

  ```text
  poll                                       → linked, no prompt
  restart, RSS replays same hash + competitor → 0 adds, 0 grabbed rows
  clean state, same torrent in "manual"      → visible, unlinked, no issue, movie not reserved
  ```

- `[VC-12]` In-category `Show.S01E02E03` with no history. — demonstrates `[SO-5]`

  | Fixture                                    | Result                                                                                          |
  | ------------------------------------------ | ----------------------------------------------------------------------------------------------- |
  | E02 and E03 exist                          | Both linked                                                                                     |
  | E03 removed                                | Neither linked, nothing reserved; issue raised. Confirming the coverage writes no `grabbed` row |
  | Two movies share the parsed title, no year | Operator decision, no guess                                                                     |

- `[VC-13]` Daily search on the `[VC-1]` fixture plus a Partial season with a file for E03. — demonstrates `[SO-6]`

  | Run                                                                              | `missing/nothing_grabbed` subjects          |
  | -------------------------------------------------------------------------------- | ------------------------------------------- |
  | Movie grabbed, E01's winner refused by the client, no release for E02            | `Show (2020) {tmdb-500} S01E01`, `… S01E02` |
  | Next run stops on an indexer configuration read error                            | Unchanged                                   |
  | Clean state, the Missing movie reserved by a linked queue item, no release found | None                                        |

## Caveats

- ~~`[C-1]` `parser.Episode.Season` exposes only the first season. The port has
  `series.Info.SeasonNumbers`, `IsPartialSeason` and `IsSeasonExtra`. The public parser must expose
  them before `[KD-3]`; grabbing must not reparse ranges (`docs/release_parsing.spec.md` `[CT-1]`).
  Coverage is only as complete as the catalog.~~
- ~~`[C-1.1]` The public parser does not expose `series.Info.IsPartialSeason` and `IsSeasonExtra`
  yet. It must before `[KD-3]`, because grabbing must not reparse ranges
  (`docs/release_parsing.spec.md` `[CT-1.1]`). Coverage is only as complete as the catalog.~~
- `[C-2]` Air dates are stored as end of day in UTC−12, so an automatic grab can lag the broadcast
  by about two days (`docs/library/metadata.spec.md` `[CT-4.1]`).
- ~~`[C-3]` The parser API returns language integers only. `[CT-2]` needs the port's per-kind
  language and ISO tables and the `MULTi` audio qualifier, without changing the numbers guide
  specifications compare (`docs/release_parsing.spec.md` `[KD-3]`).~~
- `[C-4]` A crash between an accepted add and the history commit leaves a queue item that blocks
  a second add but does not prove ownership. The same gap
  exists between an Armadarr delete and its blocklist write. If the torrent also disappears before
  recovery, nothing is left to reconstruct and normal Missing rules apply.
- `[C-5]` An RSS grab, an interactive grab or an import clears a nothing-grabbed issue only at
  the next completed daily search, up to a day later.

[radarr-grab]: https://github.com/Radarr/Radarr/blob/develop/src/Radarr.Api.V3/Indexers/ReleaseController.cs
[sonarr-grab]: https://github.com/Sonarr/Sonarr/blob/develop/src/Sonarr.Api.V3/Indexers/ReleaseController.cs
