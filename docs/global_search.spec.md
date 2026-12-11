---
title: Global Search
status: implemented
author: Antoine Bouteiller
date: 2026-12-11
module:
  - app/frontend/src/components/app-shell
  - app/frontend/src/routes/discover/search
  - app/backend/internal/integrations/tmdb
  - app/backend/internal/core/library
  - app/backend/internal/services/requests
  - app/backend/internal/server
  - proto/armadarr/v1/requests.proto
related:
  - docs/styling.spec.md
  - docs/mockups/index.html
  - docs/library/catalog.spec.md
  - docs/library/metadata.spec.md
  - docs/requests.spec.md
  - docs/authentication.spec.md
---

## Why

The top bar already offers “Search movies, series and people,” but entering a name returns nothing.
Someone looking for a title should see it first if Armadarr already tracks it, without having to
know whether to start in the library or Discover.

- `[G-1]` Search TMDB from the top bar and display titles already in the library first.
- `[G-2]` Let someone select a person and see their movies and series inside Armadarr.

## Design

- `[KD-1]` The backend sends the query to TMDB’s [multi-search](https://developer.themoviedb.org/reference/search-multi). Movies, series and people share one ranked response. Search and a person’s titles use the configured foreign metadata language (`docs/library/metadata.spec.md` `[KD-3.2]`). The TMDB credential stays on the server.
- `[KD-2]` Rank **the first TMDB page only**. Do not search the local catalog for extra candidates or fetch later pages to find a library match. The catalog answers only “do we track this title?” A catalog entry counts even if no file is present.
- `[KD-3]` Fetch a person’s [details](https://developer.themoviedb.org/reference/person-details) with `append_to_response=combined_credits` only when selected. Typing never fetches credits. One request carries the name the results header shows and every credit, including titles beyond TMDB’s “known for” sample.
- `[KD-4]` Order a person’s titles by TMDB popularity, highest first. TMDB documents no order for combined credits, and a prolific actor has hundreds, talk-show appearances among them.
- `[KD-5]` Above 860 px, search opens a dropdown under the top-bar field. At 860 px and below, it opens a full-screen page at `/discover/search` whose URL holds the query and the selected person, so Back and reload restore them.

## Outcome

- `[SO-1]` One top-bar query returns movies, series and people, with library titles ahead of all other matches. — demonstrated by `[VC-1]`
- `[SO-2]` Selecting a person shows their credited titles in Armadarr, library titles first, then the most popular, each title listed once. — demonstrated by `[VC-2]`
- `[SO-3]` On a narrow screen, search is a page whose URL holds the query and the selected person. Back and reload restore it. — demonstrated by `[VC-4]`

## Contracts

### [CT-1] Result ordering

Kind: invariant · Anchor: `app/backend/internal/core/requests/discover.go#SearchGlobal`, `app/backend/internal/core/requests/discover.go#ListPersonTitles`, `app/frontend/src/features/search/search-rows.ts`

```text
search(query)   → GET /3/search/multi?query=…&page=1&language=L
                → rows in TMDB order
select(person)  → GET /3/person/{person_id}?append_to_response=combined_credits&language=L
                → stable sort by popularity, descending, of distinct(cast ++ crew without adult credits, by title key)

L               = the foreign metadata language’s TMDB code, such as fr-FR
movie or series → title key = (media type, TMDB id)
person          → no title key

display(rows)   = rows with a catalog match ++ rows without a catalog match
```

Both lists keep the input order within each group. Distinct keeps a title’s first occurrence, and
equal popularity keeps cast before crew. Credits flagged `adult` are dropped because multi-search
excludes adult results by default. A person never matches a catalog title, even when their numeric
TMDB IDs coincide. The existing kind-specific `SearchTitles` keeps its provider order for folder
matching (`docs/library/catalog.spec.md` `[CT-3]`).

### [CT-2] Title selection

Kind: boundary · Anchor: `app/frontend/src/features/search/search-results.svelte`

Selecting a movie or series opens its title page, `/movie/[tmdb]` or `/tv/[tmdb]`
(`docs/requests.spec.md` `[KD-7]`), on both surfaces and whether or not the library holds it.
Selection does not submit a request. Selecting a person replaces the results with their titles
and a “Back to results” button. In the dropdown this changes no route. On the search page it
follows `[CT-4]`.

### [CT-3] Search reads

Kind: api · Anchor: `proto/armadarr/v1/requests.proto`, `app/backend/internal/services/requests/service.go`

```proto
// proto/armadarr/v1/requests.proto
service RequestService {
  rpc SearchGlobal(SearchGlobalRequest) returns (SearchGlobalResponse);             // NO_SIDE_EFFECTS
  rpc ListPersonTitles(ListPersonTitlesRequest) returns (ListPersonTitlesResponse); // NO_SIDE_EFFECTS
}

enum SearchKind {
  SEARCH_KIND_UNSPECIFIED = 0;
  SEARCH_KIND_MOVIE = 1;
  SEARCH_KIND_SERIES = 2;
  SEARCH_KIND_PERSON = 3;
}

message SearchRow {
  SearchKind kind = 1;
  int32 tmdb_id = 2;
  string name = 3;       // the title, or the person's name
  int32 year = 4;        // release or first-air year; 0 for a person or an undated title
  string image_path = 5; // TMDB poster or profile path; empty without one
  bool in_library = 6;   // a catalog match; false for a person
}

message SearchGlobalRequest { string query = 1; }
message SearchGlobalResponse { repeated SearchRow rows = 1; }

message ListPersonTitlesRequest { int32 person_id = 1; }
message ListPersonTitlesResponse {
  string name = 1;
  repeated SearchRow titles = 2;
}
```

| RPC                | Errors                                                                                             |
| ------------------ | -------------------------------------------------------------------------------------------------- |
| `SearchGlobal`     | None for a blank query, which answers no rows without calling TMDB. `Unavailable` when TMDB fails. |
| `ListPersonTitles` | `NotFound` for a person TMDB does not know. `Unavailable` when TMDB fails.                         |

Both reads belong to Discover’s request service, allowlisted on the public listener under
`docs/authentication.spec.md` `[CT-1]`. `in_library` splits the rows into “In your library” and
“More results”. The client names no metadata provider. Neither read returns library IDs, file paths or a library block.
`LibraryService` stays private. The client shows only the response to the field’s current text.

### [CT-4] Search page

Kind: boundary · Anchor: `app/frontend/src/features/search/search-page.svelte`, `app/frontend/src/features/search/search-url.ts`

```text
/discover/search?q=<query>&person=<TMDB person id>      at 860 px and below, on both surfaces

top-bar field or ⌘K  → push /discover/search
type                 → replace q
select a person      → push person
select a title       → push its title page, which shows “Back to results” or “Back to credits”
Back                 → the previous entry, with its scroll position and the selected row focused
Cancel               → leave every search entry, or go to /discover when the page was opened directly
```

The narrow top bar’s search field (`docs/styling.spec.md` `[CT-4]`) is a link to this page. The
page is a Discover route, which the public surface serves (`docs/authentication.spec.md`
`[CT-7.3]`). Keyboard and focus behavior follow `docs/mockups/index.html`.

## Acceptance

- `[VC-1]` Set the foreign metadata language to `fr`. Enter a query in the top bar on each surface. Have TMDB return `series:7, person:7, movie:18, series:81, movie:7` on page one. The catalog contains `series:81` and fileless `movie:7`, plus a same-name movie not on that page. Expect exactly `series:81, movie:7` under “In your library”, then `series:7, person:7, movie:18` under “More results”. For each query the TMDB stub receives one multi-search with `page=1` and `language=fr-FR`, and no other request. — demonstrates `[SO-1]`
- `[VC-2]` With the foreign metadata language `fr`, on a wide screen and each surface, select `person:7` from the top-bar results. Have TMDB answer the name `Ana Ruiz` and the credits below, with only `movie:7` in the catalog. Expect `Ana Ruiz · 4 titles` and exactly `movie:7, series:9, movie:5, movie:9`, with the route unchanged. The TMDB stub receives one request, `/3/person/7` with `append_to_response=combined_credits` and `language=fr-FR`. — demonstrates `[SO-2]`

  | List | Credit     | Popularity | Adult |
  | ---- | ---------- | ---------- | ----- |
  | cast | `movie:9`  | 5          | no    |
  | cast | `series:9` | 30         | no    |
  | crew | `movie:9`  | 5          | no    |
  | crew | `movie:6`  | 50         | yes   |
  | crew | `movie:5`  | 30         | no    |
  | crew | `movie:7`  | 1          | no    |

- `[VC-3]` Select library `movie:7` on both surfaces. Both reach `/movie/7`. The private user sees its library block and the public user does not. Selecting `movie:18`, outside the library, reaches `/movie/18` on either surface.
- `[VC-4]` At 390 px wide on each surface, open search from `/requests`. Expect `/discover/search`. Type `dune`: the URL is `/discover/search?q=dune` and history holds one search entry. Select `person:7`: the URL gains `person=7`, and a reload shows the same name and titles. Back shows the results for `dune` with `person:7` focused. Select `movie:18`: its title page’s “Back to results” returns to them. Cancel returns to `/requests`. — demonstrates `[SO-3]`
- `[VC-5]` Type `dun`, then `dune`, with TMDB’s answer to `dun` held until after the answer to `dune`. Expect the rows for `dune` once both have arrived.

## Caveats

- ~~`[C-1]` The title page and the request service are still a draft (`docs/requests.spec.md` `[KD-7]`). They are dependencies for `[CT-2]`, `[CT-3]` and `[CT-4]`, not a reason to expose the private library API or build a second title page.~~ The title page and the request service shipped with this spec.
