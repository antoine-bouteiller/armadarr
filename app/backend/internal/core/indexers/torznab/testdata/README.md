# Anime Tosho Torznab fixture

`list.animetosho.recorded.xml` is adapted from Prowlarr's public
[`torznab_animetosho.xml`](https://github.com/Prowlarr/Prowlarr/blob/3253468044cedb4ad8dd411656bbb4d3b3411c9a/src/NzbDrone.Core.Test/Files/Indexers/Torznab/torznab_animetosho.xml)
(raw SHA-256 `7230f6cd8790a304cfacc25fc9e1f15e5cf2d1029fbf884ba2b7f0ec89f9b853`).
It is byte-identical upstream to the list first published by
[Sonarr on 2017-05-21](https://github.com/Sonarr/Sonarr/commit/4fbc481780ca260cd180ad5c48a43520a958880a)
when adding support for the mixed Newznab/Torznab response. The linked
[Sonarr issue](https://github.com/Sonarr/Sonarr/issues/1384#issuecomment-302931660)
records the Anime Tosho operator announcing the API and the Sonarr maintainer testing it.
[Prowlarr's replay test](https://github.com/Prowlarr/Prowlarr/blob/3253468044cedb4ad8dd411656bbb4d3b3411c9a/src/NzbDrone.Core.Test/IndexerTests/TorznabTests/TorznabFixture.cs)
identifies the list as Anime Tosho's recent feed and expects two releases.
`caps.animetosho.upstream.xml` comes from Prowlarr's
[`torznab_animetosho_caps.xml`](https://github.com/Prowlarr/Prowlarr/blob/3253468044cedb4ad8dd411656bbb4d3b3411c9a/src/NzbDrone.Core.Test/Files/Indexers/Torznab/torznab_animetosho_caps.xml)
(raw SHA-256 `5878f8ed781d2635f0b79a6b33e96d29626b3366d501719899060f7b3ac15a10`).
The published fixtures are from [Prowlarr (GPLv3)](https://github.com/Prowlarr/Prowlarr/blob/3253468044cedb4ad8dd411656bbb4d3b3411c9a/LICENSE);
see also the [repository license](../../../../../../../LICENSE).

Armadarr's 2026-12-08 changes: replace URLs (not XML namespace identifiers) with
reserved `.example` URLs and replace both info hashes and magnet URIs with dummy
values. There are no API keys or passkeys in these fixtures. Both items and their
enclosure order and types are intact. The second item deliberately retains its
NZB enclosure _after_ the torrent enclosure. `releases.animetosho.golden.json`
was authored independently from the XML: the torrent enclosure supplies the URL,
publication dates are in UTC, and absent peer counts are `-1`.

This is a replay of a historical upstream test fixture, not a new live capture.
The original HTTP request and headers are not available. The stub reuses the
same list for movie and TV title fallback and for Recent; it does not demonstrate
server-side query filtering or today's Anime Tosho behavior. The separate
synthetic tests still cover identifier modes and explicit peer counts.
