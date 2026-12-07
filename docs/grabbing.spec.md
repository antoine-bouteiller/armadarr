---
title: Grabbing
status: draft
author: Antoine Bouteiller
date: 2026-12-05
module:
  - app/backend/internal/core/grabbing
related:
  - docs/library/library.spec.md
  - docs/release_parsing.spec.md
  - docs/profiles.spec.md
  - docs/download_clients.spec.md
  - docs/database_schema.spec.md
  - docs/library/catalog.spec.md
---

## Why

Armadarr replaces Sonarr's and Radarr's search: it finds releases for Missing movies and the
episodes of selected seasons, decides which release to take, and sends it to the download client.
Sonarr v5 changed how season packs, multi-season packs and unaired episodes are grabbed. This draft
records which of those behaviours Armadarr adopts before the rest of the design.

- `[G-1]` Search indexers for Missing movies and the episodes of selected seasons, evaluate the
  releases against the title's quality profile, and send the chosen release to the download client.
- `[G-2]` Grab season packs, preferring them over single episodes of the same season.
- `[G-3]` Grab multi-season packs, releases that hold several full seasons.
- `[G-4]` Never grab an episode before it airs.
- `[NG-1]` Season packs for a season that has not fully aired (`[KD-2]`).
- `[NG-2]` Blocking dangerous file extensions inside a torrent. qBittorrent's excluded file names
  setting handles it.
- `[NG-3]` Importing downloads, including every file of a multi-season pack. The import spec owns
  it.

## Design

| Decision                   | Choice                                                                                                                                                                                                                                                                                                                                                          | Rationale                                                                                                                                                                        |
| -------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `[KD-1]` Season pack first | Prefer an eligible season pack over eligible single-episode releases for the same season, even when the pack scores lower.                                                                                                                                                                                                                                      | Sonarr v5 makes the replacement of single episodes by a pack configurable. Armadarr fixes it.                                                                                    |
| `[KD-2]` Air-date gate     | Reject a release while any episode it covers has `aired_at` later than now or `NULL` (`docs/library/metadata.spec.md` `[CT-4]`). A season or multi-season pack is therefore eligible only once every episode it covers aired.                                                                                                                                   | Sonarr v5 makes this a release profile option. Armadarr applies it to every release.                                                                                             |
| `[KD-3]` Multi-season pack | A full-season release naming several seasons is a candidate for each season it names. `[KD-1]` and `[KD-2]` apply to every season it covers. Seasons it covers that are not selected do not make it ineligible. If it covers episodes that already have files, it is eligible only as an upgrade of every one of those files under the title's quality profile. | Sonarr v5 grabs and imports multi-season packs.                                                                                                                                  |
| `[KD-4]` Audio language    | Reject a release whose parsed languages leave out the title's `original_language`. A release naming no language counts as one in the original language. A guide profile's `language` is ignored (`docs/profiles.spec.md` `[C-2.1]`).                                                                                                                            | Every title is watched in its original audio (`docs/library/catalog.spec.md` `[CT-10]`). Radarr and Sonarr fall back to the title's original language when a release names none. |

## Caveats

- `[C-1]` `parser.Episode` exposes one `Season`, the first of a multi-season pack, although the
  port parses every season (`series.Info.SeasonNumbers`). `[KD-3]` needs
  `docs/release_parsing.spec.md` `[CT-1]` to expose every season.
- `[C-2]` `aired_at` is the end of the air date in UTC−12, so `[KD-2]` can delay a grab by up to
  about two days (`docs/library/metadata.spec.md` `[C-1]`).
- `[C-3]` `parser.Movie` and `parser.Episode` report languages in Radarr's and Sonarr's numbering
  (`docs/release_parsing.spec.md` `[KD-3]`). `[KD-4]` needs a mapping from those values to
  `language` codes, including how `MULTi` counts.
