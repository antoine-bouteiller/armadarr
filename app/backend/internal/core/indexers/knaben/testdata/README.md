# Knaben recorded fixture

`list.recorded.json` is a sanitized real response from the public Knaben API. It is
used by the `movie`, `series episode` and `recent` rows of `TestList`, and by the
missing-container case of `TestRecentEmptyAndFailedLists`. The synthetic fixture keeps the edge
rows (season query, year, zoneless date, invalid sources).

- Origin: `POST https://api.knaben.org/v1`, unauthenticated, documented JSON API; HTTP 200 `application/json`, no challenge.
- Recorded: 2026-12-08 (UTC), once, no retries.
- Exact capture request (`Content-Type: application/json`, `Accept: application/json`), the open movie "Big Buck Bunny" (Blender Foundation, CC-BY):
  `{"order_by":"date","order_direction":"desc","from":0,"size":100,"hide_unsafe":true,"search_type":"100%","search_field":"title","query":"Big Buck Bunny","categories":[3000000,3001000,3002000,3003000,3004000,3005000,3006000,3007000,3008000]}`
- Only the JSON search response body was downloaded; no torrent or media file was fetched.
- SHA-256 of the original response body: `064b167790a38b491ca1f6cd459f1ec24fca0c934e02addd8a57b24a0a030367` (15 hits).
- Sanitizing: kept the first 3 hits, `total` rewritten to 3; hashes/ids replaced by made-up SHA-1 values; `details`, magnet trackers and the tokenised `link` replaced by `*.example` URLs; uploader names removed. All other fields (shape, titles, sizes, dates, seeders/peers, `link: null`) are as served.
- `releases.recorded.golden.json` is hand-derived from the fixture.
