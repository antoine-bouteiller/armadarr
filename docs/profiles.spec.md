---
title: Profiles and TRaSH Guide Sync
status: implemented
author: Antoine Bouteiller
date: 2026-12-08
module:
  - app/backend/cmd/armadarr
  - app/backend/internal/core/settings
  - app/backend/internal/core/profiles
  - app/backend/internal/integrations/trash
  - app/backend/internal/services/profiles
  - app/backend/internal/database/migrations
  - proto/armadarr/v1/profiles.proto
  - app/frontend/src/features/profiles
  - app/frontend/src/routes/settings
  - docs/mockups/index.html
related:
  - docs/database_schema.spec.md
  - docs/importing.spec.md
  - docs/library/library.spec.md
  - docs/release_parsing.spec.md
  - docs/tasks.spec.md
---

## Why

Every movie and series needs a quality profile (`docs/database_schema.spec.md` `[CT-5]`), and
grabbing will rank releases with the custom formats those profiles score. Today Recyclarr copies
TRaSH guide profiles, custom formats and quality sizes into Radarr and Sonarr from a selection in
`hosts/plex-server/media/arr/recyclarr.nix` of the dotfiles repository: one full TRaSH profile per
media kind, a few custom-format groups, quality size overrides and a `min_format_score` override.
Armadarr replaces Recyclarr by syncing the same guide data into its own tables, from a selection
made on a settings screen.

- `[G-1]` Sync quality profiles, custom formats, scores and quality definitions from the TRaSH
  guide for the selected profiles, on a schedule and on demand.
- `[G-2]` Select whole TRaSH profiles per media kind from a settings screen, with the overrides
  the current Recyclarr configuration uses: profile scores and upgrade settings, custom-format
  groups, and quality sizes.
- `[G-3]` List the synced profiles and what they contain, read-only.
- `[NG-1]` Editing profiles, custom formats or quality sizes by hand.
- `[NG-2]` Evaluating custom formats against a release, and choosing a release. `docs/grabbing.spec.md`
  owns it.
- ~~`[NG-3]` Language profiles. The table lands in this spec's migration; the subtitles spec writes it.~~
  The library's `languages` migration drops the table: one rule replaces language profiles
  (`docs/library/catalog.spec.md` `[KD-9.1]`).
- ~~`[NG-4]` Naming templates. Recyclarr's `media_naming` sync belongs to the import spec.~~
- `[G-4]` Select the naming scheme of imported files per media kind from the guide, as Recyclarr's
  `media_naming` does. Rendering names belongs to `docs/importing.spec.md` `[CT-5]`.
- `[NG-5]` Custom formats outside the guide, such as Recyclarr's local `custom_formats` entries.
- `[NG-6]` Score overrides, such as Recyclarr's `assign_scores_to` and `reset_unmatched_scores`.
  Every score comes from the guide (`[KD-4]`).

## Design

- `[PI-1]` The guide is the truth: every profile, custom format and quality definition row comes
  from the guide and the selection. The sync is their only writer.
- `[PI-2]` Behave as Recyclarr does on the same selection, so moving off Recyclarr changes no
  profile.

| Decision                      | Choice                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    | Rationale                                                                                                                                                                                                                                                                                                                                                                                                                             |
| ----------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `[KD-1]` Guide source         | The `master` tarball of `TRaSH-Guides/Guides`, streamed, keeping only `docs/json/radarr` and `docs/json/sonarr`. A download that takes over 2 minutes or reads over 100 MB fails. The guide commit is the `comment` record of the tarball's global pax header.                                                                                                                                                                                                                                                                                                                                                                                                            | The tarball was 25 MB on 2026-12-03, one request against about 500 for the JSON files, so a daily download needs no change check. Streaming keeps the download out of memory (`docs/project_foundation.spec.md` `[CT-10]`). The tarball's top folder is `Guides-master`, so only the pax header names the commit. The guide is MIT.                                                                                                   |
| `[KD-2]` Selection            | The `profiles.trash_sync` setting (`[CT-2]`), edited on `/settings/profiles`. Its shape follows Recyclarr's `quality_profiles`, `custom_format_groups` and `quality_definition`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          | The current `recyclarr.nix` translates entry by entry.                                                                                                                                                                                                                                                                                                                                                                                |
| `[KD-3]` Custom formats       | A selected profile scores its guide `formatItems`. A group syncs into the selected profiles its `quality_profiles.include` lists: a group whose `default` is the string `"true"` unless it is in `skip`, and a group in `add` whatever its `default`. Within a group, `required` formats always sync and `default` formats sync unless excluded. Other formats, including those with no `default`, sync only from a group in `add` that selects them, and never when excluded. Skip both synced formats if names match, ignoring case. A skipped format syncs as if the guide lacked it: it gets no row and no score, and the sync deletes the row an earlier sync wrote. | Recyclarr's `ConfiguredCustomFormatProvider` and `CustomFormatPlanner`, so the synced set matches today's. `select` adds formats to the defaults and `exclude` removes defaults, as in Recyclarr since `select` stopped replacing the defaults. The Sonarr `[Anime] Remux-1080p` profile gets none of the three added groups, which list only `WEB-1080p` of the selected profiles. `custom_formats` names are unique per media kind. |
| `[KD-4]` Scores               | A custom format's score in a profile is its `trash_scores` entry for the profile's `trash_score_set`, else its `default` entry, else 0.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | Recyclarr's rule.                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `[KD-5]` Removal              | A sync deletes the profiles no longer selected and the custom formats no selected profile scores. `UpdateSyncSettings` refuses a selection that drops a profile a title uses, so the operator moves those titles to another profile first. A title that takes a deselected profile before the sync runs makes the sync fail (`[KD-6]`).                                                                                                                                                                                                                                                                                                                                   | Recyclarr's `delete_old_custom_formats`. A profile is deleted only once nothing uses it, and the database refuses the deletion otherwise (`docs/database_schema.spec.md` `[SO-2]`).                                                                                                                                                                                                                                                   |
| `[KD-6]` Atomicity            | A sync of one media kind is one transaction. A guide that fails to download or decode, a selection naming an id the guide lacks, a selected guide profile that fails `[KD-14]`, or a write the database refuses changes nothing for that media kind and becomes an issue. A format, a group or a quality size the sync skips (`[KD-3]`, `[KD-8]`, `[KD-16]`) does not stop it: the rest applies and each skip becomes an issue.                                                                                                                                                                                                                                           | A half-applied sync would leave profiles scoring formats that were not written. A skipped part leaves no row behind, and its issue names it.                                                                                                                                                                                                                                                                                          |
| `[KD-7]` Specification values | Custom format `specifications` are stored as the guide writes them. Their enum values follow Radarr's numbering for movies and Sonarr's for series, which differ: WEBDL is source `7` in Radarr and `3` in Sonarr, and a remux is quality modifier `5` in Radarr and source `7` in Sonarr.                                                                                                                                                                                                                                                                                                                                                                                | The guide targets each app's API. `docs/release_parsing.spec.md` `[CT-1.1]` reports values in the same numbering, so `docs/grabbing.spec.md` compares them directly.                                                                                                                                                                                                                                                                  |
| `[KD-8]` Regex dialect        | The sync compiles every `ReleaseTitleSpecification` and `ReleaseGroupSpecification` pattern with `docs/release_parsing.spec.md` `[CT-3]` `Compile`, case-insensitive as .NET does, so it matches with the parser's `MatchTimeout`. A custom format with a pattern that fails to compile is skipped (`[KD-3]`) and becomes an issue. A match that times out counts as not matching. The grabbing spec, which runs the matches, records it as an issue.                                                                                                                                                                                                                     | The patterns are .NET regexes. 72 of the 1,346 distinct patterns on 2026-12-03 use lookarounds, which Go's `regexp` rejects. regexp2 is MIT. A guide pattern meeting an unexpected release name must not stall a search.                                                                                                                                                                                                              |
| ~~`[KD-9]` Schedule~~         | ~~The sync is the job `profiles.sync` of the task manager (`docs/tasks.spec.md` `[CT-1]`), with `Every` 24 h and a backoff of 1 h doubling up to 24 h. One download syncs both media kinds. Only a guide that fails to download or decode fails the run. Saving the selection and `SyncNow` request a run. At startup, the service requests one when no index of the current `format` is stored (`[KD-10]`).~~                                                                                                                                                                                                                                                            | ~~Recyclarr runs daily. A restart downloads nothing that is not due (`docs/tasks.spec.md` `[KD-2]`). The backoff retries a first download that fails, which the library waits on (`docs/library/scan.spec.md` `[CT-1]`).~~                                                                                                                                                                                                            |
| `[KD-9.1]` Schedule           | The sync is the job `profiles.sync` of the task manager (`docs/tasks.spec.md` `[CT-1.1]`), on the schedule `0 5 * * *`, daily at 05:00, with a backoff of 1 h doubling up to 24 h. One download syncs both media kinds. Only a guide that fails to download or decode fails the run. Saving the selection and `SyncNow` request a run. At startup, the service requests one when no index of the current `format` is stored (`[KD-10]`).                                                                                                                                                                                                                                  | Recyclarr runs daily. A restart downloads nothing that is not due (`docs/tasks.spec.md` `[KD-2.1]`). The backoff retries a first download that fails, which the library waits on (`docs/library/scan.spec.md` `[CT-1]`).                                                                                                                                                                                                              |
| `[KD-10]` Guide index         | After a successful download, the sync writes the guide index to `trash_guide_indexes`, one row per media kind with the guide commit, in a transaction of its own before applying the selection. The index holds the names, ids and descriptions of profiles, groups, custom formats and quality presets, each group's included profiles and its formats' `required` and `default` flags, and each preset's sizes. `GetGuide` and `UpdateSyncSettings` read the stored index. Until a download stores an index in the current `format`, both return `Unavailable`. The full guide is held only during a sync.                                                              | The screen lists the guide and checks a selection without a download, across restarts, and no selection is saved unchecked. A failed apply keeps the new index, as a stored selection may already name it. A new `format` makes an upgraded server treat an old index as missing, so its first sync runs at once.                                                                                                                     |
| `[KD-11]` Settings domain     | This spec adds the `settings` migration and domain with typed access per key (`docs/database_schema.spec.md` `[CT-3]`).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | It lands before the library spec, which also writes settings.                                                                                                                                                                                                                                                                                                                                                                         |
| `[KD-12]` Issue scopes        | A guide that fails to download or decode fails the run with `guide_unavailable` (`docs/tasks.spec.md` `[KD-5]`). Otherwise the run reconciles two scopes per media kind: `<kind>` for whether that media kind's sync applied, every run, and `<kind>/skipped` for what an applied sync skipped, only when it applied. `<kind>` is `movie` or `series`.                                                                                                                                                                                                                                                                                                                    | A failed download or sync changes no row, so the issues of the last run that got that far stay true and stay listed, with their dismissals and notifications (`docs/tasks.spec.md` `[KD-7]`). The library splits its scopes the same way (`docs/library/scan.spec.md` `[KD-7]`).                                                                                                                                                      |
| `[KD-13]` Size limits         | Each media kind has its app's size limits: a `max` of 2000 and a `preferred` of 1999 for movies, 1000 and 995 for series. A size at or above its limit, or an override of `unlimited`, is stored as `NULL`. A quality the preset does not list has no row, and a quality without a row has no size limit.                                                                                                                                                                                                                                                                                                                                                                 | Recyclarr's `QualitySizeCalculator` with Radarr's and Sonarr's raised limits. The guide writes the limits to mean unlimited, and the apps store them as null, which `quality_definitions` reads as no limit (`docs/database_schema.spec.md` `[CT-4]`).                                                                                                                                                                                |
| `[KD-14]` Guide profile check | A selected guide profile's `items` name only qualities of the media kind's list (`docs/release_parsing.spec.md` `[CT-1.1]` `Qualities`), each once, and its `cutoff` names an allowed item. `items` are stored as the guide lists them, highest priority first.                                                                                                                                                                                                                                                                                                                                                                                                           | `items` and `cutoff` are `text`, so the database cannot check them, and the grabbing spec reads them as a valid ladder. The guide and the apps' screens list the highest quality first. Recyclarr reverses the list only for the apps' API.                                                                                                                                                                                           |
| `[KD-15]` Renames             | Rows are matched by `trash_id`. The sync deletes rows first. Before writing the guide's names, it renames every row whose name changes to its `trash_id`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 | `UNIQUE (media_kind, name)` is not deferrable (`docs/database_schema.spec.md` `[CT-4]`), so a guide that swaps two names would otherwise fail the transaction.                                                                                                                                                                                                                                                                        |
| `[KD-16]` Outdated selection  | A sync applies the saved selection to the guide it downloaded, which may differ from the index the selection was checked against. A reference the guide lacks fails the media kind (`[KD-6]`). Otherwise, as Recyclarr does, an excluded format that became `required` syncs, an added group that includes none of the selected profiles adds nothing, and a quality whose sizes are out of order gets no row. Each is a skip (`[KD-6]`).                                                                                                                                                                                                                                 | Recyclarr warns that excluding a required format has no effect, skips an added group that a profile is not in, and drops an out-of-order quality in its `QualitySizeResolver`. A guide change of that kind must not stop every other update.                                                                                                                                                                                          |
| `[KD-17]` Naming              | The selection holds Recyclarr's `media_naming` keys per media kind, not template text (`[CT-6]`). The sync stores the templates of the guide's `naming` files in the guide index, and the importer reads the selected ones through `Store.Naming`.                                                                                                                                                                                                                                                                                                                                                                                                                        | Recyclarr writes the same guide templates into Radarr's and Sonarr's naming settings. Keeping keys lets a guide fix reach later imports at the next sync.                                                                                                                                                                                                                                                                             |

## Outcome

- `[SO-1]` The operator picks TRaSH profiles and overrides on a settings screen, and the next sync
  writes the profiles, custom formats, scores and quality sizes Recyclarr would write for the same
  selection. — demonstrated by `[VC-1]`, `[VC-4]`, `[VC-5]`, `[VC-7]`
- `[SO-2]` A sync that cannot apply changes nothing for its media kind, and a part it skips leaves
  no row. Every problem it meets is an issue until a sync no longer meets it. — demonstrated by
  `[VC-2]`, `[VC-3]`
- `[SO-3]` A profile a title uses cannot be removed from the selection. — demonstrated by
  `[VC-2]`, `[VC-4]`
- `[SO-4]` A selection that breaks a `[CT-2]` rule against the current guide is never saved. —
  demonstrated by `[VC-6]`
- `[SO-5]` A restart keeps the guide index and the sync status, and downloads the guide only when
  a sync is due. — demonstrated by `[VC-8]`
- `[SO-6]` The operator picks a TRaSH naming scheme per media kind on the profiles screen, with a
  preview, and later imports are named with the guide's template for it. — demonstrated by
  `[VC-9]`, `[VC-10]`

## Contracts

### [CT-1] Tables

Kind: schema · Anchor: `app/backend/internal/database/migrations/00005_settings.sql`, `app/backend/internal/database/migrations/00006_profiles.sql`

The `settings` migration creates `settings`, and the `profiles` migration the tables of
`docs/database_schema.spec.md` `[CT-4]`. The `trash_id` columns of `quality_profiles` and
`custom_formats` are `NOT NULL`.

| Column                                               | Written from                                                                                                             |
| ---------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------ |
| `quality_profiles.name`                              | the guide `name`                                                                                                         |
| `quality_profiles.items`, `cutoff`                   | the guide `items`, highest priority first, and `cutoff` (`[KD-14]`)                                                      |
| `quality_profiles.*_format_score`, `upgrade_allowed` | the selection's override, else the guide value                                                                           |
| `custom_formats.specifications`, `include_in_rename` | the guide custom format                                                                                                  |
| `quality_definitions`                                | the selected preset, then the selection's overrides and `preferred_ratio` (`[CT-2]`), within the size limits (`[KD-13]`) |
| `trash_guide_indexes`                                | the downloaded guide's index and the commit of its pax header (`[KD-1]`, `[KD-10]`)                                      |

A quality without a `quality_definitions` row has no size limit (`[KD-13]`).

### [CT-2] Selection

Kind: config · Anchor: `app/backend/internal/core/profiles/selection.go#Selection`

```json
{
  "movie": {
    "quality_profiles": [{ "trash_id": "90a3370d2d30cbaf08d9c23b856a12c8", "min_format_score": 10 }],
    "custom_format_groups": {
      "skip": [],
      "add": [{ "trash_id": "15b1cf0b6f1a1493856a4355907affee", "select": ["…"], "exclude": [], "select_all": false }]
    },
    "quality_definition": { "type": "sqp-streaming", "qualities": [{ "name": "WEBDL-1080p", "min": 12.5, "preferred": 25, "max": 60 }] }
  },
  "series": { "…": "same shape" }
}
```

An absent setting is an empty selection for both media kinds. A profile entry may override
`min_format_score`, `cutoff_format_score`, `min_upgrade_format_score` and `upgrade_allowed`.
`quality_definition` is optional, and so are its `preferred_ratio` and `qualities`. A quality
override replaces the guide's `min`, `preferred` or `max` it names, and `preferred` and `max` may
be `"unlimited"`. A `preferred_ratio` then sets every quality's `preferred`, including an
overridden one, to `min + (min(max, P) − min) × ratio`, rounded to 0.1 with ties to even. `P` is
the media kind's `preferred` limit and an unlimited `max` counts as `P` (`[KD-13]`). Without
`quality_definition`, the media kind has no `quality_definitions` rows.

`UpdateSyncSettings` rejects a selection where:

- an id, a preset `type` or a quality name is missing from the media kind's guide index, or a
  group's `select` or `exclude` names a format the group lacks;
- a profile is listed twice, or a group is in `add` twice or in both `add` and `skip`;
- a group has both `select` and `select_all`, or names one format in both `select` and `exclude`;
- `exclude` names a `required` format;
- `preferred_ratio` is outside 0 to 1, or a quality's resulting `min`, `preferred` and `max` are
  out of order before applying the storage limits. An explicit `unlimited` is above every number;
- an added group includes none of the selected profiles.

### [CT-3] API

Kind: api · Anchor: `proto/armadarr/v1/profiles.proto`

```proto
service ProfileService {
  rpc ListQualityProfiles(ListQualityProfilesRequest) returns (ListQualityProfilesResponse); // NO_SIDE_EFFECTS, per media kind, with the count of titles using each
  rpc GetQualityProfile(GetQualityProfileRequest) returns (GetQualityProfileResponse);       // NO_SIDE_EFFECTS, items, cutoff and scored formats
}

service ProfileSyncService {
  rpc GetGuide(GetGuideRequest) returns (GetGuideResponse);                         // NO_SIDE_EFFECTS, the stored guide index (`[KD-10]`)
  rpc GetSyncSettings(GetSyncSettingsRequest) returns (GetSyncSettingsResponse);    // NO_SIDE_EFFECTS
  rpc UpdateSyncSettings(UpdateSyncSettingsRequest) returns (UpdateSyncSettingsResponse);
  rpc SyncNow(SyncNowRequest) returns (SyncNowResponse);                            // requests a run (`docs/tasks.spec.md` `[KD-4]`)
  rpc GetSyncStatus(GetSyncStatusRequest) returns (GetSyncStatusResponse);          // NO_SIDE_EFFECTS, the job's status and the guide commit
}
```

`GetSyncStatus` returns the task manager's status of `profiles.sync` (`docs/tasks.spec.md`
`[CT-1]`): its state, a queued run, the last finished sync, its failure and the next sync. It adds
the guide commit from `trash_guide_indexes`.

| RPC                  | Errors                                                                                                                                                                                                                             |
| -------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GetQualityProfile`  | `NotFound` for an unknown id.                                                                                                                                                                                                      |
| `GetGuide`           | `Unavailable` until a download stores an index (`[KD-10]`).                                                                                                                                                                        |
| `UpdateSyncSettings` | `InvalidArgument` for a selection breaking a `[CT-2]` rule, naming the first. `FailedPrecondition` for a selection dropping a profile a title uses, naming the profile (`[KD-5]`). `Unavailable` until a download stores an index. |

Both services are private (`docs/authentication.spec.md` `[CT-1]`).

### [CT-4] Issues

Kind: boundary · Anchor: `app/backend/internal/core/profiles/sync.go#syncGuide`

Sync problems are issues of the job `profiles.sync` (`docs/tasks.spec.md` `[CT-3]`), in the
scopes of `[KD-12]`. The `profiles` migration adds `profiles.sync` to `task_name` and
`issue_source`, and these reasons to `issue_reason` (`docs/database_schema.spec.md` `[CT-12.1]`).

| Reason                          | Scope            | Subject                               | Raised when                                                             |
| ------------------------------- | ---------------- | ------------------------------------- | ----------------------------------------------------------------------- |
| `guide_unavailable`             | `run`            | `guide`                               | the tarball fails to download or decode, and the run fails              |
| `unknown_trash_id`              | `<kind>`         | the id, preset `type` or quality name | the selection names something the guide lacks (`[CT-2]`)                |
| `trash_reference_mismatch`      | `<kind>`         | the format ID or quality name         | the subject is not part of the referenced group or preset               |
| `invalid_guide_profile`         | `<kind>`         | the profile `trash_id`                | a selected guide profile fails `[KD-14]`                                |
| `profile_in_use`                | `<kind>`         | the profile `trash_id`                | the database refuses to delete a deselected profile                     |
| `write_failed`                  | `<kind>`         | `database`                            | another write fails, with the database error in `error`                 |
| `invalid_pattern`               | `<kind>/skipped` | the custom format `trash_id`          | a pattern fails to compile, and the format is skipped                   |
| `missing_pattern`               | `<kind>/skipped` | the custom format `trash_id`          | a specification has no pattern                                          |
| `invalid_format_specifications` | `<kind>/skipped` | the custom format `trash_id`          | the specifications cannot be decoded                                    |
| `duplicate_custom_format_name`  | `<kind>/skipped` | the name                              | two synced formats share it, and both are skipped                       |
| `required_format_excluded`      | `<kind>/skipped` | the custom format `trash_id`          | an excluded format is now `required`, and the exclusion is skipped      |
| `group_not_applicable`          | `<kind>/skipped` | the group `trash_id`                  | an added group includes none of the selected profiles, and adds nothing |
| `quality_size_out_of_order`     | `<kind>/skipped` | the quality name                      | a quality's sizes are out of order, and it gets no row                  |

A sync reports each subject once per scope, with the first matching reason in this table.

### [CT-5] Screen

Kind: boundary · Anchor: `app/frontend/src/routes/settings/profiles/+page.svelte`

`/settings/profiles` is a settings area with a tab per media kind. It lists the selected TRaSH
profiles with their overrides, Add profile from the guide index, the custom-format groups that
apply to each profile with their custom formats checked as `[KD-3]` decides, the quality size
preset and its overrides, Sync now and the sync status. A profile a title uses shows how many and
cannot be removed. Each synced profile opens a read-only view of its qualities, cutoff and scores.
Until a guide download stores an index, the screen shows the sync status and Sync now
instead of the selection controls.

### [CT-6] Naming

Kind: config · Anchor: `app/backend/internal/core/profiles/naming.go#Naming`, `proto/armadarr/v1/profiles.proto`, `app/frontend/src/features/profiles/media-naming.svelte`

Each media kind of the `[CT-2]` selection gains `media_naming`. An absent member reads as shown.

```json
{
  "movie": { "…": "…", "media_naming": { "movie": "standard" } },
  "series": {
    "…": "…",
    "media_naming": { "season": "default", "episodes": { "standard": "default", "daily": "default", "anime": "default" } }
  }
}
```

| Slot              | Guide file and object                                          | Used for                          |
| ----------------- | -------------------------------------------------------------- | --------------------------------- |
| `movie`           | `docs/json/radarr/naming/radarr-naming.json` `file`            | movie files                       |
| `season`          | `docs/json/sonarr/naming/sonarr-naming.json` `season`          | season folders                    |
| `episodes.<type>` | `docs/json/sonarr/naming/sonarr-naming.json` `episodes.<type>` | episode files of that series type |

Recyclarr's folder slots, Radarr `folder` and Sonarr `series`, are not offered: the library names a title folder on add with the provider id its scan matches on (`addFolderName` in `app/backend/internal/core/library/add.go`). There is no `rename` flag: Armadarr always renames, and the guide's `original` key keeps the release name.

```go
// app/backend/internal/core/profiles
type KindIndex struct {
	// …existing fields
	Naming map[string]map[string]string // slot → guide key → template
}

type Naming struct{ Movie, Season, Standard, Daily, Anime string } // templates

// Naming returns the selected templates from the stored index; Unavailable without one.
func (s *Store) Naming(ctx context.Context) (Naming, error)
```

- `trash.Download` reads the `naming` category it skips today. The index `format` advances, so an upgraded server treats its old index as missing and syncs at once (`[KD-10]`).
- `GetGuide` returns each slot's keys and templates. `UpdateSyncSettings` rejects a key the slot lacks under the `[CT-2]` rules.
- A guide that drops a selected key records `naming_key_missing` in `<kind>/skipped` with the slot as subject, and applies the rest. The migration adds that reason to `issue_reason`. An import needing that slot fails until the selection changes (`docs/importing.spec.md` `[CT-2]`).
- Changing the selection names later imports only. Files already in the library keep their names.
- The media kind's tab on `/settings/profiles` (`[CT-5]`) gains a Naming panel: one guide key per slot, and a preview of a sample file rendered with the selected template.

## Acceptance

- `[VC-1]` Given a fixture guide tarball and the movie selection of `recyclarr.nix`, a sync writes
  the SQP-1 WEB profile with `min_format_score` 10, the guide's `cutoff_format_score` and its
  `items` in guide order, and every `formatItems` custom format scored from the `sqp-1-web-1080p`
  score set or `default`. From `[Unwanted] Unwanted Formats SQP` it writes the four selected
  formats and Extras, Line/Mic Dubbed, No-RlsGroup and Sing-Along Versions, which are `default` but
  not selected, and none of 10bit, Obfuscated, Retags and Scene. `WEBDL-1080p` is sized 12.5, 25
  and 60. A second sync of the same guide writes nothing, and a sync of a guide that swaps the
  names of two custom formats keeps both rows' ids. Given the series selection of `recyclarr.nix`,
  the added groups contribute scores only to `WEB-1080p`. A format the anime profile lists
  directly, such as AV1, keeps its score there. The default `[Streaming Services] General` group
  contributes scores to both profiles, and `preferred_ratio` 0.5 sizes
  the guide's `WEBDL-1080p` of `min` 15 and `max` 1000 to `min` 15, `preferred` 505 and no `max`.
  — demonstrates `[SO-1]`
- `[VC-2]` Removing an unused profile from the selection deletes it and the custom formats no other
  selected profile scores, and keeps the formats another one scores. When a movie uses it,
  `UpdateSyncSettings` returns `FailedPrecondition` and the stored selection and rows stay. When a
  movie takes a deselected profile before the sync runs, the sync changes no row and records
  `profile_in_use`. — demonstrates `[SO-2]`, `[SO-3]`
- `[VC-3]` A guide holding a custom format with the pattern `(?<=x`, and two formats sharing a
  name, makes the sync skip the three formats, delete the row an earlier sync wrote for one of
  them, and record `invalid_pattern` and `duplicate_custom_format_name` in `movie/skipped`. A guide
  where an excluded format became `required`, an added group no longer includes the selected
  profile, and the preset's `WEBDL-1080p` `min` rose above the override's `max` applies the rest:
  the required format is scored, the group adds nothing, `WEBDL-1080p` has no row, and each skip is
  recorded in `movie/skipped`. A guide lacking a selected profile records `unknown_trash_id` in
  `movie`, and one whose selected profile names a quality outside Radarr's list records
  `invalid_guide_profile`. Both change no row. A truncated tarball then fails the run with
  `guide_unavailable`, changes no row, and keeps the `movie` and `movie/skipped` issues. The next
  sync of a good guide clears the failure and the `movie` and `movie/skipped` issues. — demonstrates `[SO-2]`
- `[VC-4]` Client stories over the generated services: adding a profile from the guide index and
  setting `min_format_score` sends `UpdateSyncSettings` with the `[CT-2]` entry. A group with a
  `required` format shows it checked and disabled. A profile used by titles shows their count, and
  its remove action is disabled. A `GetGuide` answering `Unavailable` shows the sync status and
  Sync now without the selection controls. — demonstrates `[SO-1]`, `[SO-3]`
- `[VC-5]` `just memory` includes a sync of a fixture guide the size of the real one, and passes. —
  demonstrates `[SO-1]`
- `[VC-6]` Through the generated client, `GetGuide` and `UpdateSyncSettings` return `Unavailable`
  before the first download. After it, `UpdateSyncSettings` returns `InvalidArgument` naming the
  rule, and stores nothing, for each of: a Radarr profile id under `series`, a `select` naming a
  format outside its group, a profile listed twice, a group in both `add` and `skip`, `select` with
  `select_all`, one format in `select` and `exclude`, `exclude` naming a `required` format,
  `preferred_ratio` 1.5, an `unlimited` `preferred` under a numeric `max`, and an added group
  including no selected profile. — demonstrates `[SO-4]`
- `[VC-7]` A guide stub serving a tarball whose global pax header names commit `c2` makes the sync
  store both media kinds' index under `c2`, and `GetSyncStatus` then names `c2`. — demonstrates
  `[SO-1]`
- `[VC-8]` Given a stored index of commit `c1` and a `profiles.sync` run that finished 20 h ago,
  a server started with a guide stub serves `GetGuide` from the stored index and makes no download.
  `GetSyncStatus` names commit `c1`, the stored finish time and a next sync 4 h later. A stored
  index of another `format` makes `GetGuide` return `Unavailable`, and the stub serves a download
  at once. — demonstrates `[SO-5]`
- `[VC-9]` A fixture guide whose naming files hold the TRaSH templates syncs them into the index.
  `GetGuide` lists `plex-tmdb` under `movie`. Saving `movie: plex-tmdb` makes `Store.Naming`
  return that template. Saving `movie: plex-nope` or `episodes.daily: p2p-scene` returns
  `InvalidArgument` and stores nothing. A later guide without `plex-tmdb` records
  `naming_key_missing` with subject `movie` in `movie/skipped` and still applies the profiles. —
  demonstrates `[SO-6]`
- `[VC-10]` Client stories: the Series tab shows four naming slots set to `default`. Picking
  `p2p-scene` for standard episodes updates the preview to a dotted name and sends
  `UpdateSyncSettings` with `episodes.standard` `p2p-scene` on Save. — demonstrates `[SO-6]`

## Caveats

- `[C-1]` `[PI-2]` is checked against Recyclarr's documented rules and source, not by comparing
  with a Recyclarr run.
- ~~`[C-2]` Radarr guide profiles carry a `language`, such as `Original`. `quality_profiles` has no
  column for it. `docs/grabbing.spec.md` decides whether it needs one.~~
- `[C-2.1]` Radarr guide profiles carry a `language`, such as `Original`. The sync ignores it,
  because grabbing requires the original audio for every title (`docs/grabbing.spec.md` `[KD-4]`).
- `[C-3]` The sync follows `master`, so a guide change reaches the profiles within a day without
  review, as with Recyclarr.
- `[C-4]` Moving off Recyclarr means re-entering the selection of `recyclarr.nix` on the screen.
  Its Radarr `select` lists only `default` formats, so Recyclarr already syncs the four defaults it
  leaves out (`[VC-1]`). Leaving them out takes `exclude`.
- `[C-5]` A guide that drops a selected profile blocks the sync of its media kind
  (`unknown_trash_id`) until the operator moves its titles to another profile and removes it from
  the selection.
- `[C-7]` After a restart during a GitHub outage, the screen checks a selection against the
  stored index, which can be older than the guide the next sync downloads (`[KD-16]`).
- `[C-8]` Radarr and Sonarr keep their own default sizes for a quality Recyclarr does not set.
  Armadarr has none, so a quality outside the preset, or every quality of a media kind without
  `quality_definition`, accepts any size.
- `[C-9]` Sonarr v5 stores quality sizes per profile, and Recyclarr 8 then reads a profile's sizes
  from its guide `trash_quality_definition`. `quality_definitions` holds sizes per media kind, as
  Radarr and Sonarr v4 do, and the sync ignores that field.
- `[C-10]` After `profile_in_use`, the sync of that media kind waits for the next daily sync or
  Sync now once the operator has moved the titles.
- `[C-11]` This spec depends on `docs/tasks.spec.md`, for the task manager, `task_runs` and
  `issues`, which lands first.
- `[C-12]` The `library.naming` settings key (`docs/database_schema.spec.md` `[CT-3]`) stays unused:
  `[CT-6]` stores naming in `profiles.trash_sync`.
