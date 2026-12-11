---
title: Discover and Requests
status: draft
author: Antoine Bouteiller
date: 2026-12-11
module:
  - app/backend/internal/core/requests
  - app/backend/internal/services/requests
  - proto/armadarr/v1/requests.proto
  - app/frontend/src/features/requests
  - app/frontend/src/routes/discover
  - app/frontend/src/routes/requests
  - app/frontend/src/routes/movie/[tmdb]
  - app/frontend/src/routes/tv/[tmdb]
  - docs/mockups/index.html
related:
  - docs/library/library.spec.md
  - docs/library/catalog.spec.md
  - docs/global_search.spec.md
  - docs/database_schema.spec.md
  - docs/authentication.spec.md
  - docs/localization.spec.md
---

## Why

Armadarr takes over Seerr: people admitted to the public surface ask for movies and series, and
the admin approves them (`docs/authentication.spec.md` `[G-1]`). The admin also adds titles. Two
flows that both pick a title and its seasons would diverge, so there is one, on one title page.

- `[G-1]` Browse TMDB lists in Discover, or search, and request a movie, or a series with its
  seasons.
- `[G-2]` Add every title through a request, the admin's included.
- `[G-3]` Let the admin approve or decline pending requests.
- `[G-4]` Show every title on one page, whether it was opened from the library, Discover or search.
- `[NG-1]` Titles found on disk. The library's scan and folder matching add them without a request
  (`docs/library/scan.spec.md` `[CT-1]`, `[CT-5]`).
- `[NG-2]` Seerr issues, 4K requests, quotas and watchlist requests
  (`docs/database_schema.spec.md` `[NG-4]`).
- `[NG-3]` Genre, keyword or network filters on Discover.
- `[NG-4]` Person pages, collections and keyword browsing. Cast entries on a title page are not links.

## Design

- `[PI-1]` The page reads which data it has, not which surface or screen opened it
  (`docs/authentication.spec.md` `[PI-1]`).

| Decision                | Choice                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              | Rationale                                                                                                                                                                                                                                                                                                                                                                                                                    |
| ----------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `[KD-1]` One add flow   | The title page's Request button is the only way to add a title. Every add is a `media_requests` row naming its requester (`[KD-6]`). The library has no add dialog, and its Add movie and Add series open Discover.                                                                                                                                                                                                                                                                                                                                 | One place to choose a title and its seasons, and one record of who asked for what.                                                                                                                                                                                                                                                                                                                                           |
| `[KD-2]` Approval       | An admin's request, and a request from a user with `auto_approve`, are approved on submit. Other requests wait for the admin. Approval calls `docs/library/catalog.spec.md` `[CT-3]` `Add` with the requested seasons.                                                                                                                                                                                                                                                                                                                              | Seerr approves an admin's request the same way.                                                                                                                                                                                                                                                                                                                                                                              |
| `[KD-3]` Placement      | A request's root folder and quality profile come from the add defaults (`docs/library/catalog.spec.md` `[CT-2]`). The admin can change them in the request dialog of a title outside the library, or when approving another's request. A title already in the library keeps its own.                                                                                                                                                                                                                                                                | A user cannot see the library's folders or profiles.                                                                                                                                                                                                                                                                                                                                                                         |
| `[KD-4]` More seasons   | A request for a series already in the library selects its requested seasons in addition to those already selected. No request removes a season.                                                                                                                                                                                                                                                                                                                                                                                                     | Asking for a new season must not deselect the seasons someone else follows.                                                                                                                                                                                                                                                                                                                                                  |
| `[KD-5]` Season numbers | A request's season numbers are TVDB's aired order, so the title page lists a series' seasons from the catalog or TVDB, not from TMDB (`docs/library/metadata.spec.md` `[KD-4]`).                                                                                                                                                                                                                                                                                                                                                                    | TMDB numbers some series differently, so a TMDB season number could select the wrong season.                                                                                                                                                                                                                                                                                                                                 |
| `[KD-6]` Requester      | A public request stores the caller's `user_id`. A private request stores the `user_id` of the row whose `email` equals the lowercased Tailscale login, creating the row as a first public sign-in would. A login that is not an email, such as `name@github`, is stored as `requested_by` (`docs/database_schema.spec.md` `[CT-11]`).                                                                                                                                                                                                               | One person who signs in on both surfaces with the same email is one requester. Rights come from the listener, never from the row, so a false match only misattributes a request.                                                                                                                                                                                                                                             |
| `[KD-7]` One title page | Every title has one page, `/movie/[tmdb]` or `/tv/[tmdb]`, on both surfaces. The library grids, Discover, search, issues and downloads all link to it. These routes sit outside `/movies` and `/series`, so a title page selects no navigation entry. It renders a `TitleView` that the requests service reads by kind and TMDB id, with a library block and a placement block that may be null (`[CT-1]`).                                                                                                                                         | Requesters and the admin see the same page and request from it, as in Seerr, which also keys `/movie/{id}` and `/tv/{id}` by TMDB id. A TMDB id names a title before and after it enters the library, so a link never changes when a request is approved. A title outside the library belongs to neither grid. `TitleView` is its own message, so a field added to the library's messages never reaches the public listener. |
| `[KD-8]` Request button | The title page's header holds the only Request button. A movie shows Request until requested, Requested, disabled, while its request waits, and nothing once it is in the library. A series shows Request while no season is selected or waiting, Request more once one is, and nothing once every season is. On a series it opens a season picker with the selected and waiting seasons checked and disabled.                                                                                                                                      | One place to request, whatever the title's state. Season rows only show status and, with the library block, Remove.                                                                                                                                                                                                                                                                                                          |
| `[KD-9]` Discover page  | `/discover` shows four poster rows, each the first page of a TMDB list in provider order: Trending, Popular movies, Popular series and Upcoming movies (`[CT-2]`). A poster opens the title page. The page has no search field of its own and names no provider.                                                                                                                                                                                                                                                                                    | Browsing what is current is how most requests start. The top bar already searches (`docs/global_search.spec.md` `[G-1]`).                                                                                                                                                                                                                                                                                                    |
| `[KD-10]` Title details | The title page shows what Seerr shows from TMDB: certification, genres, tagline, key crew, a details panel, cast, recommendations and similar titles (`[CT-3]`). One TMDB details request per page view reads them in the person's interface locale (`docs/localization.spec.md` `[KD-5]`). Nothing of it is stored. A catalog title keeps its stored name, overviews, runtime, rating and original language (`docs/library/metadata.spec.md`). Any other title's name follows the title languages rule (`docs/library/catalog.spec.md` `[CT-10]`). | Requesters choose from this page, so it must say what the title is. Storing these fields would need a refresh path for every title, including those never added.                                                                                                                                                                                                                                                             |

## Outcome

- `[SO-1]` A title opened from the library, Discover or search shows the same page at the same URL.
  Only the surface and the title's library state change what it shows. — demonstrated by `[VC-2]`
- `[SO-2]` Discover lists trending, popular and upcoming titles with their library or request
  state. — demonstrated by `[VC-3]`
- `[SO-3]` An admin adds a title or more seasons from its page without leaving it. — demonstrated
  by `[VC-1]`, `[VC-2]`
- `[SO-4]` A title page shows TMDB's certification, genres, crew, cast, release and production
  details, recommendations and similar titles on both surfaces. — demonstrated by `[VC-4]`

## Contracts

### [CT-1] Title page

Kind: boundary · Anchor: null

```text
library block   = private surface and the title is in the catalog
placement block = private surface and the title is not in the catalog
```

| Part            | Shows                                                                                                                                                                                                                                                                                         | Requires        |
| --------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------- |
| Header          | Poster, title, certification, year, runtime or series status, genres, original language, TMDB rating with its vote count, and a status: the availability of a library title, or Requested while a request waits. Then tagline, overview and up to six key crew members, each with their jobs. | —               |
| Request button  | `[KD-8]`. The only action without the library block.                                                                                                                                                                                                                                          | —               |
| Seasons         | Each TVDB season with its episode count and next air date. A selected season shows its availability, a waiting one Requested, others Not wanted.                                                                                                                                              | —               |
| Details panel   | Status, release dates by type, first, next and last air dates, budget, revenue, original language, production countries, studios or networks, and links to TMDB, IMDb, TVDB and the trailer. A row without a value is omitted.                                                                | —               |
| Rows            | Cast with each character, then Recommendations and Similar titles as poster rows badged like Discover (`[CT-2]`).                                                                                                                                                                             | —               |
| Library actions | Interactive search on a movie, Refresh metadata, Delete, issues of the title.                                                                                                                                                                                                                 | library block   |
| Library body    | Movie: file card, or No file with the reason. Series: expandable episodes with their files, Remove and Interactive search on each season. Settings above the details panel (`docs/library/catalog.spec.md` `[CT-4.2]`).                                                                       | library block   |
| Request dialog  | Season picker on a series, then root folder and quality profile prefilled from the add defaults (`[KD-3]`).                                                                                                                                                                                   | placement block |
| Back link       | The opener: “Back to results” or “Back to credits” from search (`docs/global_search.spec.md` `[CT-4]`), Discover from Discover, the grid from a grid. Opened directly: the grid with the library block, otherwise Discover.                                                                   | —               |

The public surface never receives either block, so its page has the header, the Request button,
the seasons of a series, the details panel and the rows. The header and the library body follow
`app/frontend/src/features/library/title-header.svelte` and its siblings, and
`docs/mockups/index.html` shows every case. After an admin's request is approved on submit, the same
URL renders with the library block.

### [CT-2] Discover rows

Kind: boundary · Anchor: null

```text
Trending         → GET /3/trending/all/week?page=1&language=L   movies and series only
Popular movies   → GET /3/movie/popular?page=1&language=L
Popular series   → GET /3/tv/popular?page=1&language=L
Upcoming movies  → GET /3/movie/upcoming?page=1&language=L

L = the foreign metadata language’s TMDB code (docs/global_search.spec.md [KD-1])
```

Each poster carries the title's kind, TMDB id, name, year, poster path, whether the catalog holds
it and whether a request waits. Its badge shows the library availability of a catalog title,
Requested for a waiting request, and nothing otherwise. The read belongs to the requests
service, allowlisted on the public listener like search (`docs/global_search.spec.md` `[CT-3]`),
and returns no library ids.

### [CT-3] Title details

Kind: boundary · Anchor: null

```text
movie  → GET /3/movie/{tmdb}?language=L&append_to_response=credits,release_dates,external_ids,recommendations,similar,videos,translations
series → GET /3/tv/{tmdb}?language=L&append_to_response=credits,content_ratings,external_ids,recommendations,similar,videos,translations

L      = the TMDB language of the person's interface locale, such as fr-FR (docs/localization.spec.md [CT-3])
region = L’s country, such as FR for fr-FR, or US when TMDB has no certification or date for it
name   = the catalog's name, or the response's title in the metadata language the title languages
         rule gives its original_language: the response itself when that is L, else that
         language's translation, else the response's original title
```

| Field         | Source                                                                                                    |
| ------------- | --------------------------------------------------------------------------------------------------------- |
| Certification | The region's `release_dates` certification of the earliest dated release, or its `content_ratings` rating |
| Release dates | The region's theatrical, digital and physical `release_dates`, earliest of each type                      |
| Key crew      | Series `created_by`, then crew with job Director, Screenplay, Writer, Story or Novel, in TMDB order       |
| Cast          | `credits.cast`, the first 20 by `order`                                                                   |
| Trailer       | The first `videos` entry with site YouTube and type Trailer, official first                               |
| Related rows  | The first page of `recommendations` and of `similar`, movies or series only                               |
| Overview      | The catalog's overview for the locale (`docs/localization.spec.md` `[CT-3]`), else the response's         |

The read belongs to the requests service with the rest of `TitleView`, allowlisted on the public
listener (`docs/authentication.spec.md` `[CT-1]`). When it fails, the page shows the catalog's
fields for a library title, or an error with Try again for any other title.

## Acceptance

- `[VC-1]` Add movie and Add series on the library grids open Discover. On `/tv/[tmdb]` of a
  library series, an admin uses Request more to select a single TVDB season with no air date. It
  submits a request for only that season. Approval calls the library's `Add` operation and leaves
  earlier selections intact.
- `[VC-2]` The catalog holds series 95396 with seasons 1 and 2 selected. Series 100088 is not in
  the catalog and has a request for season 2 waiting. Open `/tv/95396` from the series grid,
  from Discover and from search on the private surface: no navigation entry is current, and each
  shows the library block, Request
  more, Refresh metadata and Delete. On the public surface the same URL shows the header, Request
  more and the seasons with their availability, and no file, setting, Remove, Interactive search,
  Refresh metadata or Delete. On both surfaces `/tv/100088` shows only Request more as an
  action, season 2 as Requested, and season 2 checked and disabled in the picker. The private
  picker shows the root folder and quality profile from the add defaults, the public one neither.
  Submitting season 1 privately keeps the URL and renders it with the library block.
  — demonstrates `[SO-1]`, `[SO-3]`
- `[VC-3]` Stub the four TMDB lists, with a person in Trending, movie 693134 in the catalog and a
  waiting request for movie 696506. `/discover` shows Trending, Popular movies, Popular series and
  Upcoming movies in that order, each in provider order without the person. Movie 693134 shows its
  availability badge, movie 696506 shows Requested, and selecting it opens `/movie/696506`. The
  TMDB stub receives exactly the four requests of `[CT-2]`. — demonstrates `[SO-2]`
- `[VC-4]` As a person whose interface locale is `fr`, stub TMDB's details for movie 693134 with
  release dates in FR and US, a Director, a Screenplay credit for the same person, 25 cast members,
  a teaser and an official trailer on YouTube, and recommendations holding a person and movie 696506
  with a waiting request. On each surface `/movie/693134` shows the FR certification and theatrical
  date, the director once with both jobs, 20 cast members, a trailer link to the official trailer,
  and movie 696506 badged Requested without the person. The stub receives one request, with
  `language=fr-FR` and the `append_to_response` of `[CT-3]`. Remove FR from the stub: the
  certification and dates fall back to US. — demonstrates `[SO-4]`

## Caveats

- `[C-1]` The library ships `/movies/[id]` and `/series/[id]` keyed by library id. They move to
  `/movie/[tmdb]` and `/tv/[tmdb]` with this page (`docs/library/catalog.spec.md` `[CT-4.2]`).
