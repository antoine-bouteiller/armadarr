---
title: Plex Language Sync
status: draft
author: Antoine Bouteiller
date: 2026-12-07
module:
  - app/backend/internal/core/plex
  - app/backend/internal/integrations/plex
  - app/backend/internal/database/migrations
  - app/backend/cmd/armadarr
related:
  - docs/library/catalog.spec.md
  - docs/library/metadata.spec.md
  - docs/database_schema.spec.md
  - docs/tasks.spec.md
---

## Why

Armadarr describes each title in its metadata language: the native language for a title
originally in it, the foreign language otherwise (`docs/library/catalog.spec.md` `[KD-9.1]`,
`[CT-10]`). Plex fetches its own metadata, in the language of the library section, so a French
film shows its English title and summary in Plex. Plex has a per-item `languageOverride`
preference that makes it fetch one title's metadata in another language. Setting it from the same
rule makes Plex agree with Armadarr.

- `[G-1]` Keep each Plex movie's and show's `languageOverride` in line with the title's metadata
  language, with Plex calls only for the titles whose wanted language changed.
- `[G-2]` Recover from a failed sync, a restart, and an override changed in Plex by hand.
- `[NG-1]` Sidecar metadata files such as NFO. Plex's current movie and TV agents do not read
  them (`[C-3]`).
- `[NG-2]` Plex fields other than the metadata language, such as titles, posters or collections.
- `[NG-3]` A per-title override of the rule (`docs/library/catalog.spec.md` `[KD-9.1]`).

## Design

- `[PI-1]` Armadarr stores what it applied, and a sync touches only the titles whose stored value
  differs from what the rule gives now. Events never carry the work: a missed event costs latency,
  not correctness.
- `[PI-2]` Plex is read to find drift, never as the record of what to apply.

| Decision                | Choice                                                                                                                                                                                                                                                                                                                                          | Rationale                                                                                                                                                                                                                              |
| ----------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `[KD-1]` Mechanism      | Set the item preference `languageOverride`, then refresh the item. The override is the TMDB code of the title's metadata language (`docs/library/catalog.spec.md` `[CT-10]`), or empty, meaning the section's default, when that code equals the section's `language`.                                                                          | Plex then fetches the title, summary and, for a show, episode names itself. An empty override for most titles keeps the section setting in charge, so a section language change in Plex still applies.                                 |
| `[KD-2]` Applied state  | `plex_items` holds one row per title Armadarr looked up in Plex: the Plex `rating_key` and the metadata language applied to it, or no key when the lookup found no item (`[CT-1]`).                                                                                                                                                             | Without stored state, finding the titles to sync means reading every Plex item (`[PI-1]`).                                                                                                                                             |
| `[KD-3]` Pending titles | A title with a file is pending when it has no row, when its row has a key and a `metadata_language` other than what the rule gives now, or when its row has no key and was checked over an hour ago. The plex domain computes the set in Go from the library's title list (`[CT-2]`) and its own rows. A title without a file is never pending. | One database read per run decides the work, with no Plex call when nothing is pending. Changing the setting and changing it back before a run leaves nothing pending. The hour spaces out lookups of a title Plex has not scanned yet. |
| `[KD-4]` Item lookup    | A pending title with a stored key reads that item. One without, or whose key Plex no longer knows, is looked up by the `tmdb://` guid of a movie or the `tvdb://` guid of a show, in a listing of the sections of its kind. A run lists each section at most once, decoding it as a stream.                                                     | Rating keys survive a metadata refresh but not a re-match or re-add. The listing is a few MB for 2,000 titles, so the stream keeps it out of the memory budget (`docs/project_foundation.spec.md` `[CT-10]`).                          |
| `[KD-5]` Apply          | For each pending title found in Plex, read the item's current override and write it and refresh the item only when it differs from `[KD-1]`. Then upsert the row with the key and the applied language. A failed read, write or refresh leaves the row unchanged.                                                                               | The first sync after linking reads every item once and writes only the native titles. A failure stays pending, so the next run retries it.                                                                                             |
| `[KD-6]` Schedule       | `plex.sync` runs every 15 min, with a backoff of 5 min doubling up to 1 h. No other domain requests it.                                                                                                                                                                                                                                         | A run with nothing pending costs one database read, so a short period replaces event wiring into the library and the import, and keeps the library unaware of Plex.                                                                    |
| `[KD-7]` Drift backstop | `plex.verify` runs every 7 days. It reads every Plex item that has a keyed row, and deletes the row of an item that Plex no longer knows or whose override differs from `[KD-1]`. It never writes to Plex. The next `plex.sync` run finds those titles pending.                                                                                 | Catches overrides edited in Plex, re-matched items and a changed section language (`[G-2]`). Deleting the row reuses the sync path instead of a second writer.                                                                         |
| `[KD-8]` Unlinked Plex  | Without a `plex.link` setting, both jobs succeed without a Plex call or a row change.                                                                                                                                                                                                                                                           | Plex is optional, and an unlinked server is not a fault.                                                                                                                                                                               |

```mermaid
flowchart TD
  P["Pending title, plex.link set"] --> K{"Stored key?"}
  K -- yes --> I["Read the item"]
  K -- no --> G["Look up by guid in the section listing"]
  I -- "key unknown to Plex" --> G
  G -- "not found" --> NK["Upsert row without key"]
  G -- found --> I
  I --> D{"Override differs from KD-1?"}
  D -- no --> U["Upsert row with key and applied language"]
  D -- yes --> W["Write override, refresh item"]
  W -- ok --> U
  I -- "read fails" --> X["Row unchanged"]
  W -- "write or refresh fails" --> X
```

## Outcome

- `[SO-1]` A native title shows its native title and summary in Plex, and a foreign title keeps
  the section's language, within 15 minutes of being catalogued or of a setting change. —
  demonstrated by `[VC-1]`, `[VC-3]`
- `[SO-2]` A sync calls Plex only for titles whose wanted language differs from what Armadarr
  applied, and writes only where Plex differs. — demonstrated by `[VC-1]`
- `[SO-3]` A failed write, a title Plex has not scanned yet and an override edited in Plex all
  converge without operator action, and a title that stays missing from Plex is an issue. —
  demonstrated by `[VC-2]`, `[VC-4]`

## Contracts

### [CT-1] Applied state

Kind: schema · Anchor: null

The `plex` migration creates `plex_items` (`docs/database_schema.spec.md` `[CT-15]`) and adds
`plex.sync` and `plex.verify` to `task_name` and `issue_source`, and the reasons of `[CT-4]` to
`issue_reason`.

| Row                                      | Meaning                                                             |
| ---------------------------------------- | ------------------------------------------------------------------- |
| `rating_key` and `metadata_language` set | the item Armadarr last synced, and the metadata language it applied |
| both `NULL`                              | no Plex item matched the title at `checked_at`                      |
| no row                                   | never looked up, or invalidated by `plex.verify`                    |

Only the plex domain writes the table. Deleting a title deletes its row.

### [CT-2] Library title list

Kind: api · Anchor: null

```go
// app/backend/internal/core/library
type TitleLanguage struct {
	Kind             MediaKind
	ID               int32
	TMDBID           int32
	TVDBID           int32      // 0 for a movie
	OriginalLanguage string
	FileAddedAt      *time.Time // latest media_files.added_at; nil without a file
}

func (l *Library) ListTitleLanguages(ctx context.Context) ([]TitleLanguage, error)
```

The plex domain computes the wanted language with `Library.Languages` and
`Languages.MetadataLanguage` (`docs/library/catalog.spec.md` `[CT-10]`). It never reads the
library tables directly (`docs/database_schema.spec.md` `[PI-1]`).

### [CT-3] Plex calls

Kind: boundary · Anchor: null

| Call                                                          | Used by                                         |
| ------------------------------------------------------------- | ----------------------------------------------- |
| `GET /library/sections`                                       | section kind and `language` (`[KD-1]`)          |
| `GET /library/sections/{id}/all?includeGuids=1`               | lookup by guid (`[KD-4]`)                       |
| `GET /library/metadata/{rating_key}`                          | current `languageOverride` (`[KD-5]`, `[KD-7]`) |
| `PUT /library/metadata/{rating_key}/prefs?languageOverride=…` | write the override (`[KD-5]`)                   |
| `PUT /library/metadata/{rating_key}/refresh`                  | refetch metadata (`[KD-5]`)                     |

Every call carries the `plex.link` token. `app/backend/internal/integrations/plex` returns Plex's
own types, and tests point it at an HTTP stub.

### [CT-4] Issues

Kind: boundary · Anchor: null

| Reason              | Source                     | Scope                       | Subject | Raised when                                                                  |
| ------------------- | -------------------------- | --------------------------- | ------- | ---------------------------------------------------------------------------- |
| `plex_unreachable`  | `plex.sync`, `plex.verify` | `run`                       | `plex`  | Plex fails or refuses the token on the section list, and the run fails       |
| `plex_item_missing` | `plex.sync`                | `movie/<id>`, `series/<id>` | `plex`  | the title's latest file was added over 24 h ago and the lookup finds no item |
| `plex_write_failed` | `plex.sync`                | `movie/<id>`, `series/<id>` | `plex`  | reading, writing or refreshing the item fails, with Plex's error as message  |

A run reconciles the scope of each title it processed. A title Armadarr removes clears its
scopes, as `docs/library/metadata.spec.md` `[CT-3.1]` does for refresh issues.

## Acceptance

- `[VC-1]` Given the setting `fr` and `en`, a Plex stub with an `en-US` movie section holding
  French-original movie M and English-original movie H, both with files: the first `plex.sync`
  run writes `languageOverride=fr-FR` to M and refreshes it, writes nothing to H, and stores rows
  `fr` and `en`. A second run makes no Plex call. — demonstrates `[SO-1]`, `[SO-2]`
- `[VC-2]` When the stub refuses M's write, the run records `plex_write_failed` for M, stores no
  `fr` row, and still syncs H. The next run writes M and clears the issue. A title the stub does
  not list gets a row without a key and no new lookup within the hour. Once its file is over 24 h
  old, the run records `plex_item_missing`. — demonstrates `[SO-3]`
- `[VC-3]` After the setting changes to `en` and `en`, the next run writes an empty override to M
  and refreshes it, and makes no call for H. Changing the setting to `en` and back to `fr` before
  a run leaves the next run without a Plex call. — demonstrates `[SO-1]`
- `[VC-4]` The stub changes M's override to `de-DE` and gives H a new rating key. `plex.verify`
  deletes both rows and writes nothing. The next `plex.sync` run writes `fr-FR` back to M, finds H
  by its `tmdb://` guid, and writes nothing to H. — demonstrates `[SO-3]`

## Caveats

- `[C-1]` `languageOverride` and its values come from python-plexapi's attribute docs, not from a
  live server. The `prefs` write endpoint, an empty value meaning the section default, and the
  show-level override applying to its episodes are inferred.
- `[C-2]` Whether a refresh under an override refetches the summary and episode names, or only
  the title, was not checked.
- `[C-3]` That Plex's current agents ignore NFO files is recalled, not checked against Plex's
  docs.
- `[C-4]` The first run after linking reads every item once, about 2,000 requests on the LAN for a
  2,000-title library. Whether the section listing already carries `languageOverride`, which would
  remove those reads, was not checked.

## Open Questions

- `[OQ-1]` Does this spec also own linking Plex, meaning the token flow and the server URL, which
  `plex.link` does not hold, and the partial scans Autoscan runs after an import, or do those get
  their own spec? — needs: `boundary` · what `plex.link` holds (`docs/database_schema.spec.md`
  `[CT-3]`), Autoscan's Plex scan behaviour
