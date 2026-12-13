---
title: Indexer Drivers
status: implemented
author: Antoine Bouteiller
date: 2026-12-07
module:
  - app/backend/internal/core/indexers/eztv
  - app/backend/internal/core/indexers/knaben
  - app/backend/internal/core/indexers/limetorrents
  - app/backend/internal/core/indexers/nyaa
  - app/backend/internal/core/indexers/yggreborn
  - app/backend/internal/core/indexers/torznab
  - app/backend/internal/integrations/yggreborn
  - app/backend/internal/integrations/torznab
  - app/backend/internal/integrations/eztv
  - app/backend/internal/integrations/knaben
  - app/backend/internal/integrations/limetorrents
  - app/backend/internal/integrations/nyaa
related:
  - docs/indexers/indexers.spec.md
  - docs/indexers/byparr.spec.md
  - docs/database_schema.spec.md
---

## Why

The v1 drivers cover the sites Prowlarr serves today. Prowlarr reaches EZTV, LimeTorrents and
Nyaa.si through Cardigann definitions, Knaben through a built-in client, and YggReborn through its
Torznab-style API. Armadarr provides one driver per site and a generic Torznab driver for
operator-supplied feeds. They share `docs/indexers/indexers.spec.md` `[CT-2.1]`.

## Design

- `[PI-1]` Use the most structured endpoint each site offers: an API before an RSS search, an RSS
  search before HTML.

`Recent` sends the site's search request without terms, except where the table names a page.

| Driver (`indexer_kind`) | Site access                                                          | Query                                               | Releases carry                      | `MinInterval` |
| ----------------------- | -------------------------------------------------------------------- | --------------------------------------------------- | ----------------------------------- | ------------- |
| `torznab`               | Torznab XML at the configured URL                                    | IDs supported by the feed, otherwise title          | enclosure URL, magnet if present    | 0             |
| `eztv`                  | HTML search page `/search/<terms>`, home page for `Recent`           | first title, season and episode                     | magnet                              | 0             |
| `knaben`                | JSON API `POST https://api.knaben.org/v1`                            | first title, season and episode                     | magnet, torrent URL when given      | 0             |
| `limetorrents`          | HTML search `/search/all/<terms>/date/1/`, `/latest100` for `Recent` | first title, season and episode                     | details page only (`[KD-4]`)        | 0             |
| `nyaa`                  | RSS search `/?page=rss&q=<terms>&c=<category>&f=<filter>`            | first title, season and episode                     | torrent URL, info-hash              | 2 s           |
| `yggreborn`             | Torznab-style API `https://api.yggreborn.org/api`                    | `t=search` with the first title, season and episode | torrent URL with passkey, info-hash | 2.1 s         |

| Decision                        | Choice                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        | Rationale                                                                                                                                                                                                                                                                                                   |
| ------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `[KD-1]` Base URL               | EZTV, LimeTorrents and Nyaa.si accept an optional base URL override. An empty override uses the driver's built-in mirror.                                                                                                                                                                                                                                                                                                                                                                     | A mirror move can be fixed without a release.                                                                                                                                                                                                                                                               |
| `[KD-2]` Titles as published    | A driver returns the title the site publishes. It never rewrites languages, `MULTi` or season tags.                                                                                                                                                                                                                                                                                                                                                                                           | Release parsing and grabbing own interpretation (`docs/release_parsing.spec.md`, `docs/grabbing.spec.md` `[C-3]`). A rewrite would hide what the uploader wrote.                                                                                                                                            |
| `[KD-3]` Terms                  | A scraped site gets `<title> SxxEyy` for an episode, `<title> Sxx` for a season and `<title> <year>` for a movie. EZTV and LimeTorrents drop a season tag without an episode, because their search does not support it.                                                                                                                                                                                                                                                                       | Prowlarr's definitions apply the same keyword filters (`[C-1]`).                                                                                                                                                                                                                                            |
| `[KD-4]` LimeTorrents fetch     | A LimeTorrents search result has only a details page. `Fetch` reads that page and returns its magnet link, or the itorrents.net file when the page has none. Search results carry neither, so `Release.Magnet` and `InfoHash` stay empty.                                                                                                                                                                                                                                                     | The listing does not show the hash. Reading every details page during a search would multiply requests by the result count.                                                                                                                                                                                 |
| `[KD-5]` YggReborn              | The API URL and movie and TV categories are fixed. The driver sends its passkey and uses `t=search`. `Fetch` returns the torrent file, never a magnet.                                                                                                                                                                                                                                                                                                                                        | The API needs search terms. The torrent file carries the private announce URL.                                                                                                                                                                                                                              |
| `[KD-6]` Categories             | Drivers own their movie and series categories. Nyaa.si exposes a single category dropdown with names from its fixed category catalog and a separate filter. Both default to no restriction.                                                                                                                                                                                                                                                                                                   | Its categories cut across media kinds.                                                                                                                                                                                                                                                                      |
| `[KD-7.1]` Challenges           | ~~`[KD-7]` Map solver errors to `blocked`.~~ A shared direct HTTP helper maps challenged responses to `blocked` without retrying.                                                                                                                                                                                                                                                                                                                                                             | A site declining automation must not prevent other sites from answering.                                                                                                                                                                                                                                    |
| `[KD-8]` Media kinds            | EZTV declares series only. Every other driver declares movies and series.                                                                                                                                                                                                                                                                                                                                                                                                                     | EZTV carries only TV shows.                                                                                                                                                                                                                                                                                 |
| `[KD-9]` Torznab capabilities   | Read `t=caps` on first use and cache it per session. Use `t=movie` or `t=tvsearch` with the supported identifiers. If unsupported, use `t=search` with the first title. `Recent` uses `t=search` without terms.                                                                                                                                                                                                                                                                               | A feed can expose title search without either media-specific endpoint.                                                                                                                                                                                                                                      |
| `[KD-10.1]` LimeTorrents stalls | ~~`[KD-10]` A LimeTorrents page request that gets no answer within 15 s is sent once more with the rest of the call's deadline.~~ A LimeTorrents page request that gets no answer within 2.5 s is sent a second time in parallel. At 5 s the first request is cancelled and a third is sent, so at most two are in flight. The first success is used and the others are cancelled. A failure is returned once no request is in flight, so a failure before the second request is not retried. | The origin sometimes stalls until Cloudflare answers `504` after 60 s, the whole call budget, while another request for the same page usually answers within 1 s. A request still waiting after 5 s is almost always stalled. Two parallel requests stay below the burst at which the origin answers `503`. |

Priority is fixed. RSS and search tier are editable and start with these defaults:

| Driver       | Priority | RSS | Automatic search tier |
| ------------ | -------: | --- | --------------------- |
| Knaben       |       10 | On  | Regular               |
| Torznab      |       15 | On  | Regular               |
| EZTV         |       20 | On  | Regular               |
| Nyaa.si      |       25 | On  | Regular               |
| LimeTorrents |       30 | On  | Regular               |
| YggReborn    |       50 | Off | Last resort           |

All enabled drivers participate in interactive search for the media kinds they support.

## Outcome

- `[SO-1]` Each v1 site turns a query into releases with the fields its pages carry, and lists
  its recent releases. A challenge stops that call. — demonstrated by `[VC-1]`, `[VC-3]`, `[VC-4.1]`
- `[SO-2]` A grab returns a magnet link or a torrent file each site accepts, including YggReborn's
  passkeyed file. — demonstrated by `[VC-2]`

## Contracts

### [CT-1] Settings

Kind: type · Anchor: `app/backend/internal/core/indexers/torznab/driver.go#Settings`, `app/backend/internal/core/indexers/nyaa/driver.go#Settings`, `app/backend/internal/core/indexers/eztv/driver.go#Settings`, `app/backend/internal/core/indexers/limetorrents/driver.go#Settings`, `app/backend/internal/core/indexers/yggreborn/driver.go#Secrets`

```go
// app/backend/internal/core/indexers/eztv and limetorrents
type Settings struct{ URL string `json:"url"` } // empty uses the built-in mirror

// app/backend/internal/core/indexers/nyaa
type Settings struct {
	URL      string `json:"url"`
	Category string `json:"category"` // e.g. "1_2", default "0_0"
	Filter   int    `json:"filter"`   // 0 none, 1 no remakes, 2 trusted only
}

// app/backend/internal/core/indexers/yggreborn
type Secrets struct{ Passkey string `json:"passkey"` }

// app/backend/internal/core/indexers/torznab
type Settings struct {
	URL              string `json:"url"`
	MovieCategories  []int  `json:"movie_categories"`
	SeriesCategories []int  `json:"series_categories"`
	UseByparr        bool   `json:"use_byparr"` // docs/indexers/byparr.spec.md [CT-4]
}
type Secrets struct{ APIKey string `json:"api_key"` }
```

Knaben has neither settings nor secrets, and YggReborn has no settings.

Nyaa.si's **Category** dropdown defaults to **All categories** (`0_0`). It shows named categories
from the [Nyaa.si definition](https://github.com/Prowlarr/Indexers/blob/master/definitions/v11/nyaasi.yml).
The selected category's code goes in the `c` parameter for search and Recent. A base URL override
does not change the dropdown's choices.

The API accepts the YggReborn passkey on update and the optional Torznab API key on create
or update (`docs/indexers/indexers.spec.md` `[CT-6.1]`). `Open` validates without I/O. Public URL
overrides can be empty. A Torznab feed URL is required and must be an absolute HTTP or HTTPS
URL with a host, without user info or an embedded `apikey` query parameter. The driver adds
the API key from secrets. Empty category lists omit the category constraint. The driver
does not forward the API key to another host on redirect.

### [CT-2] Site mapping

Kind: boundary · Anchor: `app/backend/internal/core/indexers/{torznab,eztv,knaben,limetorrents,nyaa,yggreborn}/driver.go`, `app/backend/internal/integrations/indexerhttp/http.go#Do`

Each `integrations/<site>` package returns the site's own rows. The driver in
`core/indexers/<kind>` maps them to `Release`.

| Field         | YggReborn                   | EZTV            | Knaben             | LimeTorrents               | Nyaa.si         |
| ------------- | --------------------------- | --------------- | ------------------ | -------------------------- | --------------- |
| `Title`       | `title`                     | link `title`    | `title`            | details slug, `-` to space | `title`         |
| `InfoHash`    | attr `infohash`, lowercased | from the magnet | `hash`, lowercased | —                          | `nyaa:infoHash` |
| `Magnet`      | —                           | magnet link     | `magnetUrl`        | —                          | —               |
| `TorrentURL`  | `enclosure@url`             | —               | `link`             | —                          | `link`          |
| `SizeBytes`   | attr `size`                 | size column     | `bytes`            | size column                | `nyaa:size`     |
| `Seeders`     | attr `seeders`              | seeds column    | `seeders`          | `.tdseed`                  | `nyaa:seeders`  |
| `PublishedAt` | `pubDate`                   | relative age    | `date`             | relative age               | `pubDate`       |

Torznab maps the same fields as YggReborn and reads the optional `magneturl` attribute.
For the category picker it returns the named categories under the Movies (`2000`) and TV
(`5000`) branches of `t=caps`, including the parent when advertised. Child labels include
the parent name. The driver sends the saved IDs as `cat` when filtering searches.

A row the driver cannot map, such as one without a title or download source, is dropped. A page
whose list container is missing fails the call as `invalid_response`.

## Acceptance

- `[VC-1]` For each driver, a stub site serving a response recorded from the real site receives
  the documented request for each supported media kind, and the driver returns the releases of a golden file with the fields of `[CT-2]`. `Recent` sends the request
  the table names. A recorded page with its list container removed fails with
  `invalid_response`. — demonstrates `[SO-1]`
- `[VC-2]` LimeTorrents `Fetch` reads the details page and returns its magnet link, and the
  itorrents.net file when the page has none. YggReborn `Fetch` downloads the enclosure URL
  carrying the passkey. — demonstrates `[SO-2]`

- `[VC-3]` A stub site returns a challenge. The call fails with `blocked` after one request. — demonstrates `[SO-1]`
- `[VC-4.1]` ~~`[VC-4]` A LimeTorrents search whose first request stalls and whose second answers after 20 s
  returns the second response's releases within a 60 s call deadline.~~ A LimeTorrents search whose
  first request stalls returns the second request's releases within 5 s. One whose first two requests
  stall cancels the first before sending a third and returns the third's releases within 5 s. Every
  losing request is cancelled.
  — demonstrates `[SO-1]`

## Caveats

- `[C-1]` Request shapes, selectors and keyword filters follow Prowlarr's definitions and Knaben
  client as of 2026-12-07, not a contract with the sites. Recorded fixtures go stale when a site
  changes its pages, which ships as a driver fix. Each driver's `testdata/README.md` identifies its sanitized recording. The generic Torznab driver replays a historical Anime Tosho response.
- ~~`[C-2]` Manual qualification uses Byparr.~~ `[C-2.1]` Manual qualification uses only permitted direct requests. It is not a CI gate. Synthetic fixtures do not establish recorded-response coverage.
