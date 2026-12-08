`list.recorded.xml` is an excerpt from the HTTP 200 XML response to
`GET https://nyaa.si/?c=1_2&f=0&page=rss&q=` on 2026-12-08 UTC.
The original 77,125-byte response had SHA-256 `2e772b8f93a2b831743c08aa6f1ddc82d43ac21f372dd85f2bcf6f1af9304d92`.

Only the first of 75 items is retained. Its download URL, GUID, info-hash and description were replaced with inert values. The feed envelope, title, publication date, size and peer counts are from the response. `releases.recorded.json` gives the expected normalized fields for that item. The separate synthetic response exercises missing fields and malformed rows.
