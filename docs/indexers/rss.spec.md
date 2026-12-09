---
title: RSS Sync
status: amended
author: Antoine Bouteiller
date: 2026-12-08
module:
  - app/backend/internal/core/rss
  - app/backend/internal/database/migrations
  - app/backend/cmd/armadarr
related:
  - docs/indexers/indexers.spec.md
  - docs/grabbing.spec.md
  - docs/tasks.spec.md
---

## Why

Sonarr and Radarr poll each indexer's latest releases and grab what matches a wanted item,
so a new episode can be taken within minutes of its upload without a backlog search. Prowlarr
serves those feeds today. Armadarr reads the recent releases from its own indexers and hands the
new ones to grabbing, which decides.

## Design

- `[PI-1]` The sync reads and forwards. Which release to take is grabbing's decision
  (`docs/indexers/indexers.spec.md` `[NG-1]`).

| Decision                | Choice                                                                                                                                                                                                                                                                                                                                                              | Rationale                                                                               |
| ----------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------- |
| ~~`[KD-1]` Schedule~~   | ~~Register `rss.sync` with the task manager. Wait 15 min after success. On consecutive failures wait 5, 10, 20, 40, then 60 min until a success resets the backoff. **Run now** uses the same job and never overlaps it (`docs/tasks.spec.md` `[CT-1]`).~~                                                                                                          | ~~RSS polls on its own cadence. The task manager owns scheduling and run history.~~     |
| `[KD-1.1]` Schedule     | Register `rss.sync` with the task manager on the schedule `*/15 * * * *`, every quarter hour. On consecutive failures wait 5, 10, 20, 40, then 60 min until a success resets the backoff. **Run now** uses the same job and never overlaps it (`docs/tasks.spec.md` `[CT-1.1]`).                                                                                    | RSS polls on its own cadence. The task manager owns scheduling and run history.         |
| `[KD-2]` One batch      | Poll enabled RSS sources concurrently through `Indexers.Recent`, within the indexers batch limit (`docs/indexers/indexers.spec.md` `[KD-4]`). Wait for every poll to finish or be skipped, calculate each feed's delta, then deduplicate the combined delta by info-hash (`docs/indexers/indexers.spec.md` `[KD-5]`). Send one batch to grabbing, or none if empty. | A faster feed does not get to choose the release before the other feeds answer.         |
| `[KD-3]` Feed snapshots | Keep the keys from each feed's last accepted snapshot in memory. Replace snapshots only after grabbing accepts the batch.                                                                                                                                                                                                                                           | There is no persistent RSS cursor or queue (`docs/database_schema.spec.md` `[KD-12]`).  |
| `[KD-4]` Failures       | A failed or skipped poll keeps its snapshot and does not fail the job. Failing to list sources or evaluate the batch fails the job.                                                                                                                                                                                                                                 | Indexer failures belong to the indexers domain. A failed handoff belongs to `rss.sync`. |

## Outcome

- `[SO-1]` On each run, grabbing receives one batch of new releases from successful RSS polls.
  Duplicate hashes within the batch keep the highest-priority source. A failed or skipped poll
  does not prevent other feeds from reaching grabbing. — demonstrated by `[VC-1]`, `[VC-2]`
- `[SO-2]` A failed handoff leaves feed snapshots unchanged. The next run can offer those
  releases again if they are still in the feeds. — demonstrated by `[VC-3]`

## Contracts

### [CT-1.1] Grabbing seam

~~`[CT-1]` The application registers the RSS job at startup.~~

Kind: api · Anchor: `app/backend/internal/core/rss/sync.go#New`

```go
// app/backend/internal/core/rss
type Evaluator interface {
	// Evaluate applies grabbing's rules to a batch of new feed releases.
	Evaluate(ctx context.Context, releases []indexers.Release) error
}

func New(x *indexers.Indexers, e Evaluator, m *tasks.Manager) *Sync
```

`New` registers the job before the task manager starts. Until grabbing supplies a production evaluator, `main` does not register the job. There is no discard evaluator.
A nil return from `Evaluate` means the batch was handled, even if grabbing rejected every
release. RSS does not inspect grab outcomes. An error does not imply that grabbing rolled back
any downloads it already submitted. Grabbing must treat a repeated release as a retry, not
submit an already accepted download again.

### [CT-2] Polling and snapshots

Kind: boundary · Anchor: `app/backend/internal/core/rss/sync.go#run`

1. Read `Indexers.RSSSources` once per run (`docs/indexers/indexers.spec.md` `[CT-4.1]`). Search
   flags do not affect RSS eligibility. An indexer must be enabled, have RSS on and not be last
   resort.
2. Call `Recent` once per listed source. The indexers domain handles request spacing, backoff,
   call records and issues. RSS does not call drivers or write indexer issues itself.
3. For each successful feed, key releases by normalized info-hash, falling back to its details
   URL. Use the details URL only within that feed. If neither key is available, treat the
   release as new on each poll. Do not use a torrent URL as a key. Take only releases absent
   from that feed's previous snapshot. Then merge equal hashes in the batch, keeping the lowest
   numeric priority and using the lowest indexer ID to break ties.
4. Call `Evaluate` only if the batch is nonempty. On success, replace each successful feed's
   snapshot with all its current keys, including duplicates that lost the merge. An empty delta
   is a success and still advances those snapshots. Drop snapshots for sources no longer listed
   on a successful run. A failed or cancelled run does not change any snapshot. The next run
   polls again rather than replaying a saved batch.

```mermaid
flowchart TD
    L["List RSS sources"] -- "error" --> FJ
    L --> P["Recent per source, concurrently"]
    P --> W["Wait for every poll to finish or be skipped"]
    W --> M["Batch: merged deltas of successful feeds"]
    M --> NE{"Batch empty?"}
    NE -- "yes" --> AD["Replace snapshots of successful feeds"]
    NE -- "no" --> EV["Evaluate(batch)"]
    EV -- "nil" --> AD
    EV -- "error or cancel" --> FJ["Job fails, no snapshot changes"]
```

### [CT-3] Task persistence

Kind: schema · Anchor: `app/backend/internal/database/migrations/00010_rss.sql`

The `rss` migration adds `rss.sync` to `task_name` and `issue_source`. The task manager owns the
last run and its issue. A poll skipped for indexer backoff creates no call row. An attempted RSS
poll uses the `rss` call kind even when it returns no new releases. There is no RSS feed table.

## Acceptance

- `[VC-1]` A and B both report hash H. B answers first, but A has priority 10 and B has 20.
  Grabbing receives H from A in one batch. A disabled source and a source without `rss` are not
  polled. When A adds a release with only a details URL, grabbing receives just that release.
  If neither feed changes on the next run, the evaluator is not called. — demonstrates `[SO-1]`
- `[VC-2]` After both feeds have been accepted, A adds a release while B fails or is skipped in
  backoff. The run succeeds and forwards A's new release. When B returns its unchanged feed on a
  later run, its old releases are not forwarded again. — demonstrates `[SO-1]`
- `[VC-3]` Grabbing returns an error for a batch containing a new release. The job fails and
  becomes due after 5 min. If that release is still in its feed at the next run, grabbing
  receives it again. After a successful handoff, an unchanged feed produces no evaluator call.
  — demonstrates `[SO-2]`

## Caveats

- `[C-1]` This is not exactly-once delivery. A restart forgets all snapshots. A release can also
  be evaluated again if it leaves and re-enters a feed or appears on another feed in a later run.
- `[C-2]` A release that rolls out of a feed before a successful handoff may never be evaluated
  by RSS. Grabbing's daily Missing search is the backstop (`docs/grabbing.spec.md` `[CT-1]`).
