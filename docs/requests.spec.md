---
title: Discover and Requests
status: amended
author: Antoine Bouteiller
date: 2026-12-11
module:
  - app/backend/cmd/armadarr
  - app/backend/internal/core/requests
  - app/backend/internal/core/users
  - app/backend/internal/database/migrations
  - app/backend/internal/services/requests
  - app/backend/internal/integrations/tmdb
  - app/backend/internal/server
  - proto/armadarr/v1/requests.proto
  - app/frontend/src/features/requests
  - app/frontend/src/routes/discover
  - app/frontend/src/routes/requests
  - app/frontend/src/routes/movie/[tmdb]
  - app/frontend/src/routes/tv/[tmdb]
  - app/frontend/src/routes/settings/users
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

| Decision                | Choice                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                | Rationale                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| ----------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `[KD-1]` One add flow   | The title page's Request button is the only way to add a title. Every add is a `media_requests` row naming its requester (`[KD-6]`). The library has no add dialog, and its Add movie and Add series open Discover.                                                                                                                                                                                                                                                                                                                                                                                                                   | One place to choose a title and its seasons, and one record of who asked for what.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `[KD-2]` Approval       | An admin's request, and a request from a user with `auto_approve`, are approved on submit. Other requests wait for the admin. Approval calls `docs/library/catalog.spec.md` `[CT-3]` `Add` with the requested seasons.                                                                                                                                                                                                                                                                                                                                                                                                                | Seerr approves an admin's request the same way.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| `[KD-3]` Placement      | A request's root folder and quality profile come from the add defaults (`docs/library/catalog.spec.md` `[CT-2]`). The admin can change them in the request dialog of a title outside the library, or when approving another's request. A title already in the library keeps its own.                                                                                                                                                                                                                                                                                                                                                  | A user cannot see the library's folders or profiles.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| `[KD-4]` More seasons   | A request for a series already in the library selects its requested seasons in addition to those already selected. No request removes a season.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       | Asking for a new season must not deselect the seasons someone else follows.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| `[KD-5]` Season numbers | A request's season numbers are TVDB's aired order, so the title page lists a series' seasons from the catalog or TVDB, not from TMDB (`docs/library/metadata.spec.md` `[KD-4]`).                                                                                                                                                                                                                                                                                                                                                                                                                                                      | TMDB numbers some series differently, so a TMDB season number could select the wrong season.                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| `[KD-6]` Requester      | A public request stores the caller's `user_id`. A private request stores the `user_id` of the row whose `email` equals the lowercased Tailscale login, creating the row as a first public sign-in would. A login is an email when the part after its last `@` contains a dot. Any other login, such as `name@github`, is stored as `requested_by` (`docs/database_schema.spec.md` `[CT-11]`). The rule reads only the login, so it needs no surface check.                                                                                                                                                                            | One person who signs in on both surfaces with the same email is one requester. Rights come from the listener, never from the row, so a false match only misattributes a request.                                                                                                                                                                                                                                                                                                                                                                                  |
| `[KD-7]` One title page | Every title has one page, `/movie/[tmdb]` or `/tv/[tmdb]`, on both surfaces. The library grids, Discover, search, issues and downloads all link to it. These routes sit outside `/movies` and `/series`, so a title page selects no navigation entry. It renders the `TitleView` that the public `RequestService` reads by kind and TMDB id. On the private surface the page also reads `RequestAdminService.GetPlacement`, which names the title's library id or the add defaults, and renders the library block from the library's `GetMovie` or `GetSeries` (`[CT-1]`, `[CT-4]`).                                                  | Requesters and the admin see the same page and request from it, as in Seerr, which also keys `/movie/{id}` and `/tv/{id}` by TMDB id. A TMDB id names a title before and after it enters the library, so a link never changes when a request is approved. A title outside the library belongs to neither grid. `TitleView` is its own message, so a field added to the library's messages never reaches the public listener. It is the same on both surfaces because a public service cannot vary by listener (`docs/authentication.spec.md` `[PI-1]`, `[CT-1]`). |
| `[KD-8]` Request button | The title page's header holds the only Request button. A movie shows Request until requested, Requested, disabled, while its request waits, and nothing once it is in the library. A series shows Request while no season is selected or waiting, Request more once one is, and nothing once every season is. On a series it opens a season picker with the selected and waiting seasons checked and disabled.                                                                                                                                                                                                                        | One place to request, whatever the title's state. Season rows only show status and, with the library block, Remove.                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| `[KD-9]` Discover page  | `/discover` shows four poster rows, each the first page of a TMDB list in provider order: Trending, Popular movies, Popular series and Upcoming movies (`[CT-2]`). A poster opens the title page. The page has no search field of its own and names no provider.                                                                                                                                                                                                                                                                                                                                                                      | Browsing what is current is how most requests start. The top bar already searches (`docs/global_search.spec.md` `[G-1]`).                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `[KD-10]` Title details | The title page shows what Seerr shows from TMDB: certification, genres, tagline, key crew, a details panel, cast, recommendations and similar titles (`[CT-3]`). One TMDB details request per page view reads them in the person's interface locale (`docs/localization.spec.md` `[KD-5]`). Nothing of it is stored. A catalog title keeps its stored name, overviews, runtime, rating and original language (`docs/library/metadata.spec.md`). Any other title's name follows the title languages rule (`docs/library/catalog.spec.md` `[CT-10]`).                                                                                   | Requesters choose from this page, so it must say what the title is. Storing these fields would need a refresh path for every title, including those never added.                                                                                                                                                                                                                                                                                                                                                                                                  |
| `[KD-11]` Requests page | `/requests` lists requests newest first under Pending, Approved, Declined and All, opening on Pending while one waits and on All otherwise. Privately it lists everyone's requests with their requester, and a pending one offers Approve and Decline. Approve on a title outside the library opens a dialog with its root folder and quality profile (`[KD-3]`). Publicly it lists only the caller's requests, and a pending one offers Withdraw, which deletes it. An approved request shows its title's library status. The private menu and Home both show the pending request count. `docs/mockups/index.html` shows every case. | Seerr shows a user without the manage permission only their own requests and lets them cancel a pending one. A requester is an email, which other users must not see.                                                                                                                                                                                                                                                                                                                                                                                             |
| `[KD-12]` Auto-approval | Settings → Users holds the new-user default, `requests.defaults` (`[CT-5]`), and lists every user with an Auto-approve switch that sets `users.auto_approve`. The default is off.                                                                                                                                                                                                                                                                                                                                                                                                                                                     | Seerr's default and per-user permissions. Off keeps `docs/authentication.spec.md` `[KD-3]`: an identity a loose Access policy admits files only pending requests.                                                                                                                                                                                                                                                                                                                                                                                                 |

## Outcome

- `[SO-1]` A title opened from the library, Discover or search shows the same page at the same URL.
  Only the surface and the title's library state change what it shows. — demonstrated by `[VC-2]`
- `[SO-2]` Discover lists trending, popular and upcoming titles with their library or request
  state. — demonstrated by `[VC-3]`
- `[SO-3]` An admin adds a title or more seasons from its page without leaving it. — demonstrated
  by `[VC-1]`, `[VC-2]`
- `[SO-4]` A title page shows TMDB's certification, genres, crew, cast, release and production
  details, recommendations and similar titles on both surfaces. — demonstrated by `[VC-4]`
- `[SO-5]` A user's request waits for the admin unless the user has `auto_approve`. The admin
  approves it, choosing where the title goes, or declines it. An approved request adds the title
  and its seasons. Approval also triggers an immediate background release search. — demonstrated by `[VC-5]`, `[VC-8]`
- `[SO-6]` `/requests` shows the admin everyone's requests to approve or decline, and shows a user
  only their own, which they can withdraw while pending. — demonstrated by `[VC-6]`
- `[SO-7]` The admin sets whether new users' requests are approved automatically, and changes it
  for each user in Settings. — demonstrated by `[VC-7]`

## Contracts

### [CT-1] Title page

Kind: boundary · Anchor: `app/frontend/src/features/requests/title-page.svelte`, `app/frontend/src/routes/movie/[tmdb]`, `app/frontend/src/routes/tv/[tmdb]`

```text
library block   = private surface and GetPlacement names a library id
placement block = private surface and GetPlacement names the add defaults
```

| Part            | Shows                                                                                                                                                                                                                                                                                         | Requires        |
| --------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------- |
| Header          | Poster, title, certification, year, runtime or series status, genres, original language, TMDB rating with its vote count, and a status: the availability of a library title, or Requested while a request waits. Then tagline, overview and up to six key crew members, each with their jobs. | —               |
| Request button  | `[KD-8]`. The only action without the library block.                                                                                                                                                                                                                                          | —               |
| Seasons         | Each TVDB season with its episode count and next air date (`[CT-3]`). A selected season shows its availability, a waiting one Requested, others Not wanted.                                                                                                                                   | —               |
| Details panel   | Status, release dates by type, first, next and last air dates, budget, revenue, original language, production countries, studios or networks, the folder of a library title, and links to TMDB, IMDb, TVDB and the trailer. A row without a value is omitted.                                 | —               |
| Rows            | Cast with each character, then Recommendations and Similar titles as poster rows badged like Discover (`[CT-2]`).                                                                                                                                                                             | —               |
| Library actions | Interactive search on a movie, Refresh metadata, Delete, issues of the title. A Settings icon beside the title opens the title's settings in a dialog (`docs/library/catalog.spec.md` `[CT-4.2]`).                                                                                            | library block   |
| Library body    | Movie: file card, or No file with the reason. Series: expandable episodes with their files, Remove and Interactive search on each season.                                                                                                                                                     | library block   |
| Request dialog  | Season picker on a series, then root folder and quality profile prefilled from the add defaults (`[KD-3]`).                                                                                                                                                                                   | placement block |
| Back link       | The opener: “Back to results” or “Back to credits” from search (`docs/global_search.spec.md` `[CT-4]`), Discover from Discover, the grid from a grid. Opened directly: the grid with the library block, otherwise Discover.                                                                   | —               |

The public surface never calls `GetPlacement`, so its page has the header, the Request button,
the seasons of a series, the details panel and the rows. A series TMDB links to no TVDB id has
no seasons and no Request button, because the library cannot add it
(`docs/library/metadata.spec.md` `[KD-4]`). The header and the library body follow
`app/frontend/src/features/library/title-header.svelte` and its siblings, and
`docs/mockups/index.html` shows every case. After an admin's request is approved on submit, the same
URL renders with the library block.

### [CT-2] Discover rows

Kind: boundary · Anchor: `app/backend/internal/core/requests/discover.go#ListDiscover`, `app/frontend/src/features/requests/discover.svelte`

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

Kind: boundary · Anchor: `app/backend/internal/core/requests/title.go#GetTitle`, `app/backend/internal/core/requests/credits.go`

```text
movie   → GET /3/movie/{tmdb}?language=L&include_video_language=l,en&append_to_response=credits,release_dates,external_ids,recommendations,similar,videos,translations
series  → GET /3/tv/{tmdb}?language=L&include_video_language=l,en&append_to_response=credits,aggregate_credits,content_ratings,external_ids,recommendations,similar,videos,translations
seasons → the catalog's seasons, or for a series outside the catalog TVDB's series and its official
          episodes, found by the response's external_ids.tvdb_id (docs/library/metadata.spec.md [KD-4])

L       = the TMDB language of the person's interface locale, such as fr-FR (docs/localization.spec.md [CT-3])
l       = L's ISO 639-1 code, such as fr
region  = L’s region, such as FR, per field: US for a field TMDB gives no value for in L's region
name    = the catalog's name, or the response's title in the metadata language M the title
          languages rule gives its original_language: the response itself when M's TMDB language
          is L, else the non-empty translation title of M's TMDB language and region, else the
          first non-empty translation title in M, else the response's original title
```

TMDB filters `videos` by `language` unless `include_video_language` widens it, and appended
endpoints take the request's parameters. Without it, a `fr-FR` page rarely has a trailer.

| Field         | Source                                                                                                                                             |
| ------------- | -------------------------------------------------------------------------------------------------------------------------------------------------- |
| Certification | The region's earliest dated `release_dates` entry with a non-empty certification, or its `content_ratings` rating                                  |
| Release dates | The region's theatrical, digital and physical `release_dates`, earliest of each type                                                               |
| Key crew      | Series `created_by`, then `credits.crew` with job Director, Screenplay, Writer, Story or Novel, in TMDB order, one entry per person with every job |
| Cast          | A movie's `credits.cast`, or a series' `aggregate_credits.cast`, the first 20 by `order`                                                           |
| Trailer       | The first `videos` entry with site YouTube and type Trailer, official before unofficial, then in `l` before English                                |
| Related rows  | The first page of `recommendations` and of `similar`, movies or series only                                                                        |
| Overview      | The catalog's overview for the locale (`docs/localization.spec.md` `[CT-3]`), else the response's                                                  |

The read belongs to the requests service with the rest of `TitleView`, allowlisted on the public
listener (`docs/authentication.spec.md` `[CT-1]`). When it fails, the page shows the catalog's
fields for a library title, or an error with Try again for any other title.

### [CT-4] Request API

Kind: api · Anchor: `proto/armadarr/v1/requests.proto`, `app/backend/internal/core/requests/mutations.go`, `app/backend/internal/services/requests/service.go`

```proto
// proto/armadarr/v1/requests.proto
service RequestService { // public and private
  rpc ListDiscover(ListDiscoverRequest) returns (ListDiscoverResponse);    // NO_SIDE_EFFECTS, the rows of [CT-2]
  rpc GetTitle(GetTitleRequest) returns (GetTitleResponse);                // NO_SIDE_EFFECTS, kind and TMDB id → TitleView
  rpc CreateRequest(CreateRequestRequest) returns (CreateRequestResponse); // kind, TMDB id, TVDB season numbers
  rpc ListMyRequests(ListMyRequestsRequest) returns (ListMyRequestsResponse);    // NO_SIDE_EFFECTS, the caller's requests, newest first
  rpc WithdrawRequest(WithdrawRequestRequest) returns (WithdrawRequestResponse); // request id; deletes the caller's pending request
  // SearchGlobal and ListPersonTitles: docs/global_search.spec.md [CT-3]
}

service RequestAdminService { // private
  rpc GetPlacement(GetPlacementRequest) returns (GetPlacementResponse); // NO_SIDE_EFFECTS, kind and TMDB id → library id, or the add defaults
  rpc CreateApprovedRequest(CreateApprovedRequestRequest) returns (CreateApprovedRequestResponse); // kind, TMDB id, seasons, root folder, quality profile
  rpc ListRequests(ListRequestsRequest) returns (ListRequestsResponse);   // NO_SIDE_EFFECTS, every request with its requester, newest first
  rpc ApproveRequest(ApproveRequestRequest) returns (ApproveRequestResponse); // request id, root folder, quality profile
  rpc DeclineRequest(DeclineRequestRequest) returns (DeclineRequestResponse); // request id
  rpc ListUsers(ListUsersRequest) returns (ListUsersResponse);            // NO_SIDE_EFFECTS, email, created_at, auto_approve, request count
  rpc UpdateUser(UpdateUserRequest) returns (UpdateUserResponse);         // user id, auto_approve
  rpc GetRequestDefaults(GetRequestDefaultsRequest) returns (GetRequestDefaultsResponse);          // NO_SIDE_EFFECTS, [CT-5]
  rpc UpdateRequestDefaults(UpdateRequestDefaultsRequest) returns (UpdateRequestDefaultsResponse); // auto_approve
}
```

```mermaid
stateDiagram-v2
  [*] --> pending: CreateRequest
  [*] --> approved: CreateRequest with auto_approve, or CreateApprovedRequest, after Add
  pending --> approved: ApproveRequest, after Add
  pending --> declined: DeclineRequest
  pending --> [*]: WithdrawRequest
```

- `RequestService` joins `server.publicServices`. `RequestAdminService` stays private
  (`docs/authentication.spec.md` `[CT-1]`).
- Both create RPCs store the requester of `[KD-6]`. A series request names at least one season and
  a movie request none.
- A request is refused, storing nothing, when its movie is in the catalog or has a pending
  request, or when one of its seasons is selected or pending. The check and the insert are
  serialized per title, so two concurrent submits store one request.
- Approval calls `docs/library/catalog.spec.md` `[CT-3]` `Add` with the request's seasons and the
  given root folder and quality profile, an unset one taking the add default, then stores
  `approved`, `decided_at` and `decided_by`: the admin's login, or `NULL` for `auto_approve`. When
  `Add` fails, a create stores nothing and a pending request stays pending. `Add` is idempotent
  for a catalogued title, so a retry after a failure between `Add` and the status write adds
  nothing twice.
- Once the approval commits, both approval paths queue a release search for the approved movie or
  requested seasons (`docs/grabbing.spec.md` `[CT-1]`). The response does not wait for indexers.
  A search failure does not undo approval.
- A declined or withdrawn request frees its title and seasons for a new request.
- A request item carries its title's kind, TMDB id, name, year and poster path, its seasons,
  status, `requested_at`, `decided_at`, and whether the catalog holds the title, with no library
  id. `ListRequests` adds the requester, an email or a login, and `decided_by`.
- `UpdateUser` changes later requests only. A pending request stays pending.

| RPC                                      | Errors                                                                                                                                                                                                                                    |
| ---------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `ListDiscover`                           | `Unavailable` when a TMDB list fails.                                                                                                                                                                                                     |
| `GetTitle`                               | `NotFound` for a title TMDB does not know. `Unavailable` when TMDB, or TVDB for a series outside the catalog, fails and the catalog lacks the title.                                                                                      |
| `CreateRequest`, `CreateApprovedRequest` | `InvalidArgument` for a series request without seasons or a movie request with some. `NotFound` for a TMDB id or season the title page would not list. `AlreadyExists` for a refused request. `Add`'s errors, mapped by catalog `[CT-3]`. |
| `ApproveRequest`                         | `NotFound` for an unknown id. `FailedPrecondition` for a request that is not pending. `Add`'s errors.                                                                                                                                     |
| `DeclineRequest`                         | `NotFound` for an unknown id. `FailedPrecondition` for a request that is not pending.                                                                                                                                                     |
| `WithdrawRequest`                        | `NotFound` for an unknown id or another requester's request. `FailedPrecondition` for a request that is not pending.                                                                                                                      |
| `UpdateUser`                             | `NotFound` for an unknown user.                                                                                                                                                                                                           |

### [CT-5] Request defaults

Kind: config · Anchor: `app/backend/internal/core/requests/requests.go#defaultsKey`

```json
{ "auto_approve": false }
```

This is the `requests.defaults` setting (`docs/database_schema.spec.md` `[CT-3]`), owned by the
requests domain. An absent setting reads as shown. The users domain creates every `users` row,
whichever feature meets the email first (`[KD-6]`, `docs/localization.spec.md` `[CT-1]`), with
`auto_approve` read from it at that moment. Changing it leaves existing rows as they are.

## Acceptance

- `[VC-1]` Add movie and Add series on the library grids open Discover. On `/tv/[tmdb]` of a
  library series, an admin uses Request more to select a single TVDB season with no air date. It
  stores an approved request for only that season and calls the library's `Add` with it.
- `[VC-2]` The catalog holds series 95396 with seasons 1 and 2 selected. Series 100088 is not in
  the catalog, has a request for season 2 waiting, and lists seasons 1 to 3 on TMDB but 1 and 2 on
  TVDB. Open `/tv/95396` from the series grid,
  from Discover and from search on the private surface: no navigation entry is current, and each
  shows the library block, Request
  more, Refresh metadata and Delete. On the public surface the same URL shows the header, Request
  more and the seasons with their availability, and no file, setting, Remove, Interactive search,
  Refresh metadata or Delete. On both surfaces `/tv/100088` shows only Request more as an
  action, seasons 1 and 2 only, season 2 as Requested, and season 2 checked and disabled in the
  picker. The private
  picker shows the root folder and quality profile from the add defaults, the public one neither.
  Submitting season 1 privately keeps the URL and renders it with the library block.
  — demonstrates `[SO-1]`, `[SO-3]`
- `[VC-3]` Stub the four TMDB lists, with a person in Trending, movie 693134 in the catalog and a
  waiting request for movie 696506. `/discover` shows Trending, Popular movies, Popular series and
  Upcoming movies in that order, each in provider order without the person. Movie 693134 shows its
  availability badge, movie 696506 shows Requested, and selecting it opens `/movie/696506`. The
  TMDB stub receives exactly the four requests of `[CT-2]`. — demonstrates `[SO-2]`
- `[VC-4]` As a person whose interface locale is `fr`, stub TMDB's details for movie 693134 with
  an FR premiere without certification before an FR theatrical release certified `12`, US
  releases certified `PG-13`, a Director, a Screenplay credit for the same person, 25 cast members,
  a French unofficial trailer, an English teaser and an English official trailer on YouTube, and
  recommendations holding a person and movie 696506 with a waiting request. On each surface
  `/movie/693134` shows `12` and the FR theatrical date, the director once with both jobs, 20 cast
  members, a trailer link to the English official trailer, and movie 696506 badged Requested
  without the person. The stub receives one request, with `language=fr-FR`,
  `include_video_language=fr,en` and the `append_to_response` of `[CT-3]`. Remove the FR
  certification: the page shows `PG-13` and keeps the FR dates. For series 95396, the cast lists a
  member only `aggregate_credits` holds. — demonstrates `[SO-4]`
- `[VC-5]` Through the generated clients, `ana@example.com` signs in publicly with `auto_approve`
  false, and the library's `Add` is stubbed. — demonstrates `[SO-5]`

  | Call                                                                                      | Expected                                                                              |
  | ----------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------- |
  | Ana: `CreateRequest` movie 696506                                                         | pending, Ana's `user_id`, no `Add`                                                    |
  | private login `bob@github`: `CreateRequest` movie 696506                                  | `AlreadyExists`                                                                       |
  | private login `Ana@Example.com`: `CreateApprovedRequest` movie 693134 with root folder 2  | approved, Ana's `user_id`, `decided_by` `Ana@Example.com`, `Add` with root folder 2   |
  | private login `bob@github`: `ApproveRequest` Ana's 696506 request with quality profile 3  | approved, `decided_by` `bob@github`, `Add` with profile 3 and the default root folder |
  | `ApproveRequest` the same request again                                                   | `FailedPrecondition`                                                                  |
  | `bob@github`: `CreateApprovedRequest` series 100088 season 1, `Add` failing `Unavailable` | `Unavailable`, no request stored                                                      |
  | Ana: `CreateRequest` series 100088 season 1 twice concurrently                            | one pending request, one `AlreadyExists`                                              |
  | `DeclineRequest` it, then Ana: `CreateRequest` series 100088 season 1                     | declined, then a new pending request                                                  |
  | `auto_approve` set on Ana: `CreateRequest` series 100088 season 2                         | approved, `decided_by` `NULL`, `Add` with season 2                                    |
  | `ApproveRequest` her pending season 1 request, `Add` failing `Unavailable`                | `Unavailable`, the request stays pending                                              |

- `[VC-6]` With the requests of `docs/mockups/index.html`, a client story renders `/requests` on
  each surface over a router transport. Privately it opens on Pending with the three pending
  requests newest first, each naming its requester, and the navigation entry counts 3. Approve on
  Mickey 17, outside the library, opens a dialog prefilled from the add defaults, and choosing
  another root folder sends `ApproveRequest` with it. Approve on a library title sends
  `ApproveRequest` without a dialog, and Decline sends `DeclineRequest`. Publicly, as
  `lea@example.com`, it lists only her requests without a requester, offers Withdraw only on her
  pending one, which sends `WithdrawRequest`, and the navigation entry has no count. Through the
  generated client, Ana's `ListMyRequests` omits Bob's requests, her `WithdrawRequest` on Bob's
  request returns `NotFound`, and withdrawing her pending request lets her request its title
  again. — demonstrates `[SO-6]`
- `[VC-7]` Through the generated client, `GetRequestDefaults` on an empty database returns
  `auto_approve` false. After `UpdateRequestDefaults` with true, the first `CreateRequest` of
  `carl@example.com` is approved on submit, and `ListUsers` shows Carl with `auto_approve`.
  `UpdateUser` sets it false on Carl: his next request is pending. `UpdateUser` sets it true
  again: that request stays pending. In a client story, Settings → Users shows the new-user
  checkbox and each user's Auto-approve, and toggling Carl sends `UpdateUser`. — demonstrates
  `[SO-7]`
- `[VC-8]` With the daily search not due, manual approval, an admin submission and an auto-approved
  user submission each trigger one search after the approved request and its seasons are committed.
  A pending request or failed approval triggers none. A slow indexer does not delay the approval
  response. — demonstrates `[SO-5]`

## Caveats

- `[C-1]` The library ships `/movies/[id]` and `/series/[id]` keyed by library id. They move to
  `/movie/[tmdb]` and `/tv/[tmdb]` with this page (`docs/library/catalog.spec.md` `[CT-4.2]`).
- `[C-2]` Nothing is cached (`[KD-10]`), so each view of a series outside the catalog also reads
  TVDB's series and every page of its episodes.
- `[C-3]` With `requests.defaults` `auto_approve` true, anyone the Access policy admits adds
  titles without the admin (`docs/authentication.spec.md` `[KD-3]`, `[C-2]`).
- `[C-4]` Home counts pending requests in one row linking to `/requests`. Approval stays on the
  requests page (`[KD-11]`).
- `[C-5]` A library title refreshed before overviews were stored per interface locale has no row
  for the locale until its next refresh (`docs/localization.spec.md` `[CT-3]`). Its page shows the
  TMDB response's overview meanwhile (`[CT-3]`).
- `[C-6]` `/movies/[id]` and `/series/[id]` redirect to the title page, so links that still name a
  library id, such as those in downloads and issues, keep working (`[C-1]`).
