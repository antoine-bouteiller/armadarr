---
title: Notifications
status: amended
author: Antoine Bouteiller
date: 2026-12-12
module:
  - app/backend/internal/core/notifications
  - app/backend/internal/core/titlelabel
  - app/backend/internal/core/activity
  - app/backend/internal/core/grabbing
  - app/backend/internal/config
  - app/backend/internal/integrations/telegram
  - app/backend/internal/database/migrations
  - app/backend/cmd/armadarr
  - app/frontend/src/features/issues
  - app/frontend/messages
  - flake.nix
related:
  - docs/tasks.spec.md
  - docs/grabbing.spec.md
  - docs/importing.spec.md
  - docs/database_schema.spec.md
  - docs/project_foundation.spec.md
  - docs/localization.spec.md
---

## Why

Armadarr works in the background, so the operator only learns about a new problem, a grab or an
import by opening it. Autoscan sent these to Telegram. Armadarr sends them to one Telegram chat,
configured through the environment, and keeps reminding about a problem until it is fixed or dismissed
without repeating it on every run.

- `[G-1]` Send a Telegram message when an issue is first seen, when a release is grabbed, and
  when a download is imported.
- `[G-2]` Remind about an issue still open and not dismissed 3 days and 7 days after it was first
  seen, then every 7 days.
- `[G-3]` Configure the Telegram bot and chat through environment variables.
- `[NG-1]` Channels other than Telegram, and per-user notifications
  (`docs/database_schema.spec.md` `[NG-4]`).
- `[NG-2]` Telegram bot commands and dialogs.
- `[NG-3]` The 3-day hold before alerting about a missing subtitle belongs to the subtitles
  domain, which enables a `subtitles.search` `missing_subtitle` issue's alert after the hold
  (`docs/subtitles/subtitles.spec.md` `[KD-5]`). The notifier only reads that flag (`[CT-2]`).
- `[NG-4]` A settings page or API for Telegram.

## Design

- `[PI-1]` Notify from stored state, not from in-process calls. Issues and `history` are already
  durable, so a restart or a Telegram outage delays a message instead of losing it.
- `[PI-2]` Prefer a repeated message over a lost one.

| Decision                  | Choice                                                                                                                                                                                                                                                                                                                                                                                              | Rationale                                                                                                                                                                                                                                                                                                                                            |
| ------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `[KD-1]` Notifier         | One loop in `app/backend/internal/core/notifications`, started by `main` next to the download queue, polls every 30 s. It is not a task-manager job.                                                                                                                                                                                                                                                | The task manager runs one job at a time (`docs/tasks.spec.md` `[KD-3]`), so a library scan would hold messages back for its whole run.                                                                                                                                                                                                               |
| `[KD-2]` Issue messages   | The notifier reads `ListIssues` without dismissed issues, reversed so the oldest `first_seen_at` comes first, and sends each due issue (`[CT-2]`), then `MarkNotified`. Reminders reuse `notified_at` as the time of the last message, so no column is added.                                                                                                                                       | The issue store already keys an issue by its problem and restarts it on a reason change (`docs/tasks.spec.md` `[KD-9]`).                                                                                                                                                                                                                             |
| `[KD-3]` Grab and import  | `grabbed` and `imported` rows of `history` are the events. A new `history.notified_at` marks the sent ones. Rows of one event, client and `download_id` in one poll make one message. The client is the `client_id` in `data`.                                                                                                                                                                      | A grab of a pack writes one row per episode (`docs/database_schema.spec.md` `[CT-8]`) in one transaction (`app/backend/internal/core/activity/store.go` `addHistory`), so a poll reads all of them or none. A `download_id` is unique only within its client. A cursor on `history.id` could skip a row whose transaction commits after a later one. |
| `[KD-4]` Unconfigured     | Without a configuration, the notifier marks pending grab and import rows without sending them, and leaves issues unmarked.                                                                                                                                                                                                                                                                          | Configuring Telegram later sends the current problems, not a backlog of past downloads.                                                                                                                                                                                                                                                              |
| ~~`[KD-5]` Wording~~      | ~~Messages are English text built on the server from stored fields: an issue's source, reason, subject and params, and a history row's titles and `data`. They never reuse the client's issue sentences.~~                                                                                                                                                                                          | ~~Server text stays English (`docs/localization.spec.md` `[NG-4]`). The client's sentences live in the Paraglide catalog, which the server does not load.~~                                                                                                                                                                                          |
| `[KD-5.1]` Wording        | Messages are English text built on the server from stored fields: an issue's source, reason, params and title (`docs/tasks.spec.md` `[CT-6]`), or its subject without a title, and a history row's title, episodes, the grab's `data` and the imported file's size. They never reuse the client's issue sentences. A grab or import message leaves out the release name, the client and the origin. | Server text stays English (`docs/localization.spec.md` `[NG-4]`). The client's sentences live in the Paraglide catalog, which the server does not load. A title reads faster than a path or a release name on a phone.                                                                                                                               |
| `[KD-6]` Configuration    | `config.Load` reads `TELEGRAM_BOT_TOKEN` and `TELEGRAM_CHAT_ID` at startup (`[CT-5]`), so a change applies at the next start. Startup sends no test message. A wrong token or chat shows as a refusal at the first send (`[KD-7]`).                                                                                                                                                                 | Set at deploy time like the metadata credentials (`docs/library/metadata.spec.md` `[KD-2]`). A test message at startup would message the chat on every restart.                                                                                                                                                                                      |
| `[KD-7]` Delivery failure | A failed send leaves the message pending for the next poll. A `4xx` response other than `429` is a refusal: an issue of the source `notifications.telegram`, cleared by the next accepted send. A `5xx`, a timeout, a transport error or a `2xx` without `"ok": true` is an outage and reports nothing. The notifier never sends a `notifications.telegram` issue.                                  | A revoked token or a removed chat shows on Issues, the one place left to see it. An outage ends on its own. A send that succeeds resolves the issue, so its message would only report a solved problem.                                                                                                                                              |

## Outcome

- `[SO-1]` The configured chat receives one message per new issue, per grabbed download and per
  imported download, once the event is stored. — demonstrated by `[VC-1]`, `[VC-2]`
- `[SO-2]` An issue still open and not dismissed is reminded 3 and 7 days after it was first seen,
  then every 7 days. A dismissed issue sends nothing. — demonstrated by `[VC-1]`
- `[SO-3]` The operator configures Telegram through `TELEGRAM_BOT_TOKEN` and `TELEGRAM_CHAT_ID`,
  and the token never appears in an issue, a log or an error. — demonstrated by `[VC-2]`, `[VC-3]`
- `[SO-4]` A Telegram outage delays messages without losing them, and a refused configuration
  shows on Issues. — demonstrated by `[VC-2]`, `[VC-4]`
- `[SO-5]` A message names the title an issue concerns instead of its path, and a grab or import
  message lists the quality, size, score and indexer on their own lines. — demonstrated by `[VC-5]`

## Contracts

### [CT-1] Notifier loop

Kind: boundary · Anchor: `app/backend/internal/core/notifications/notifier.go` `Run`, `app/backend/internal/integrations/telegram/client.go` `Client.Send`, `app/backend/cmd/armadarr/main.go` `runWithGuide`

```mermaid
flowchart TD
  T["every 30 s"] --> C{"configured?"}
  C -- no --> M["mark pending grabbed and imported rows notified"]
  C -- yes --> I["due issues by first_seen_at, then pending history groups by lowest id"]
  I --> S["send one message"]
  S -- accepted --> A["clear a prior refusal, then mark the message notified"]
  A -- more pending --> S
  S -- refused --> R["report telegram_refused and end the poll"]
```

- One message at a time. A message is marked only after Telegram accepts it, so a crash between
  the two repeats it (`[PI-2]`).
- A send is an HTTPS `sendMessage` with `chat_id` and `text`. Telegram accepts it only with a `2xx`
  status and `"ok": true` (Bot API, Making requests). A request without a response within 10 s is
  an outage.
- A `429` waits the response's `parameters.retry_after` seconds, then retries the same message. A
  shutdown ends the wait and the poll. A `429` without a positive `retry_after`, and any
  other failure, end the poll and keep the remaining messages pending.
- A poll classifies a response by its HTTP status, not by `error_code`, which the Bot API
  documents as subject to change. The Bot API server answers with the error code as the status
  (`tdlib/telegram-bot-api` `Query::set_error`).
- The poll's last acceptance or refusal sets the issue: an acceptance clears it, a refusal reports
  `telegram_refused`. Clear a prior refusal before marking the accepted message notified. If the clear
  fails, the message remains pending. Outages leave the issue unchanged. An unconfigured poll clears it.
- `notifications.telegram` issues are never due. The refused message stays pending, so the next
  poll retries it and clears the issue once Telegram accepts. If no message is pending, such as
  when the refused message was an issue resolved since, the issue stays until the next send.
- `[KD-4]` applies to the rows pending when an unconfigured poll runs. A row written before
  configuration but first read after it is sent.

### [CT-2] Reminder schedule

Kind: invariant · Anchor: `app/backend/internal/core/notifications/notifier.go` `due`

```text
points(issue) = first_seen_at + {0, 3 d, 7 d, 14 d, 21 d, …}     # every 7 days after day 7
latest(issue) = the last point ≤ now

due(issue) := dismissed_at IS NULL
            ∧ ¬(source = subtitles.search ∧ reason = missing_subtitle ∧ params.alert ≠ "true")
            ∧ (notified_at IS NULL ∨ notified_at < latest(issue))
```

- A `missing_subtitle` issue is never due until its `alert` param is `"true"`. It then follows
  the same schedule from its original `first_seen_at`, so a hold longer than 3 days sends the
  first message at the next poll and later points as usual (`docs/subtitles/subtitles.spec.md`
  `[CT-4]`).

- Several points missed while Armadarr was down or the issue was dismissed send one message, at
  the next poll. Restoring a dismissed issue past a missed point sends one reminder.
- A reason change restarts `first_seen_at` and clears `notified_at` (`docs/tasks.spec.md`
  `[KD-9]`), so the schedule restarts with a first message.
- An issue deleted and reported again is a new issue (`docs/tasks.spec.md` `[C-2]`).
- Before starting a queued issue's send, reread the row and check that the same `first_seen_at`
  is still open and undismissed, then evaluate `due` and render the message from that fresh row,
  so a params change such as `alert` or `language` during an earlier send applies. `MarkNotified`
  matches `first_seen_at`, so a reason change during a send leaves the new problem due
  (`docs/tasks.spec.md` `[CT-3.1]`).

### [CT-3] Schema

Kind: schema · Anchor: `app/backend/internal/database/migrations/00023_notifications.sql`

```sql
-- app/backend/internal/database/migrations/00023_notifications.sql
-- +goose Up
ALTER TYPE issue_source ADD VALUE IF NOT EXISTS 'notifications.telegram';
ALTER TYPE issue_reason ADD VALUE IF NOT EXISTS 'telegram_refused';

ALTER TABLE history ADD COLUMN notified_at timestamptz;
UPDATE history SET notified_at = occurred_at;            -- no backlog on upgrade
CREATE INDEX ON history (id) WHERE notified_at IS NULL AND event IN ('grabbed', 'imported');
```

`telegram_refused` has scope `send` and subject `Telegram`, so at most one is open. Its params are
`{"status", "error"}`: the HTTP status, and Telegram's `description` in `error` as
`docs/localization.spec.md` `[CT-4]` requires for provider text.

~~`[CT-4]` named an issue by its subject, and a grab or import by its release name, with the
client and origin of a grab.~~

### [CT-4.1] Messages

Kind: type · Anchor: `app/backend/internal/core/notifications/messages.go` `issueMessage`, `historyGroup.message`

```text
issue, first     ⚠️ <source> · <reason>                      # notified_at IS NULL
                 <title or subject>
issue, reminder  same, first line "⏰ Still open after <n> days · <source> · <reason>"
grabbed          ⬇️ Grabbed <title>[ <episodes>]
imported         ✅ Imported <title>[ <episodes>]
                 Quality: <quality>
                 Size: <size>
                 Score: <score>
                 Indexer: <indexer_name>
```

- Plain text, no `parse_mode`, so release names need no escaping.
- `<n>` counts whole days from `first_seen_at` to the send.
- An issue's second line is its title (`docs/tasks.spec.md` `[CT-6]`), or its subject without one.
- `<title>` is the movie or series as `Title (Year)`, or `Title` without a year.
- `<episodes>` lists a group's episodes in season and episode order, with consecutive episodes of
  one season as a range: `S01E01–E02, S01E04, S02E01`. Numbers have at least two digits.
- A grab's `data` holds `quality`, `indexer_name`, `size_bytes`, the release size, and `score`, its
  custom format score when known. An imported group reads them from the latest `grabbed` row of
  the same client and `download_id`. Its size is the sum of the distinct media files its rows
  imported, read at the send.
- `<size>` uses decimal units with one decimal below 10, as the client's `formatBytes`: `4.2 GB`,
  `15 GB`.
- A detail line whose value is unknown is left out, such as the size and score of a grab recorded
  before they were stored.
- A message longer than 4096 UTF-16 code units becomes its longest prefix of whole code points
  within 4095 units, then `…`. The Bot API limit is 4096 characters. TDLib counts code points, and
  a cap in UTF-16 units is never longer.

### [CT-5] Environment

Kind: config · Anchor: `app/backend/internal/config/config.go` `loadTelegram`, `flake.nix` `services.armadarr.telegram.chatId`

| Variable             | Required | Meaning                                                                 |
| -------------------- | -------- | ----------------------------------------------------------------------- |
| `TELEGRAM_BOT_TOKEN` | no       | Bot token. Read from `TELEGRAM_BOT_TOKEN_FILE` when that is set.        |
| `TELEGRAM_CHAT_ID`   | no       | Chat that receives every message, passed to `sendMessage` as `chat_id`. |

`config.Load` treats a blank value as unset. With both unset, Telegram is unconfigured
(`[KD-4]`). With only one set, startup fails with an error naming the missing variable. Startup
does not contact Telegram.

The NixOS module in `flake.nix` sets `TELEGRAM_BOT_TOKEN_FILE` from
`services.armadarr.secrets.telegramBotTokenFile` and `TELEGRAM_CHAT_ID` from
`services.armadarr.telegram.chatId`, each when not `null`, its default.

The bot token never appears in an issue, a log or an error. Go's `*url.Error` embeds
the request URL, which contains the token, so `app/backend/internal/integrations/telegram` reports
a transport error without its URL or any redirect `Location`, as
`app/backend/internal/integrations/qbittorrent` `sanitizeTransport` does. Text passed on from
Telegram or a transport error has any occurrence of the token removed, even in the `error`
parameter that `docs/localization.spec.md` `[CT-4]` otherwise passes unchanged.

## Acceptance

- `[VC-1]` Under `testing/synctest`, with a migrated test database whose pool connections are
  opened before the bubble (`app/backend/internal/core/rss/sync_test.go` `newPool`) and a stub
  Telegram behind an in-process `http.RoundTripper`, each issue below is reported at day 0 and
  stays open. A real listener would not do: a goroutine waiting on the network is not durably
  blocked, so the fake clock would not advance. The stub's full trace is exactly one message on
  each day listed and none on other days. Day 0 and the
  new reason's day 4 send a first message. The others send a reminder whose `<n>` is the day minus
  the reason's first day. — demonstrates `[SO-1]`, `[SO-2]`

  | Issue                                 | Messages on day                        |
  | ------------------------------------- | -------------------------------------- |
  | Untouched                             | 0, 3, 7, 14, 21                        |
  | Dismissed at day 1, restored at day 9 | 0, 9, 14                               |
  | Notifier stopped from day 2 to day 10 | 0, 10, 14                              |
  | Reason changed at day 4               | 0, 3, then 4, 7, 11 for the new reason |
  | Dismissed at day 1, never restored    | 0                                      |

- `[VC-2]` Under the setup of `[VC-1]`, with a running notifier:
  - A grab of `Show.S01E02E03` sends one message naming `S01E02–E03`. Its two import rows,
    written before one poll, send one message. A grab of S01E01, S01E02, S01E04 and S02E01 names
    `S01E01–E02, S01E04, S02E01`.
  - Grabs from two clients with the same `download_id` send two messages.
  - Rows pending when an unconfigured notifier polls are never sent. A row written after that
    poll is sent by a configured notifier started next.
  - A reason change while the stub holds the old reason's send leaves the new reason due after
    the old send is accepted.
  - A `429` with `retry_after` 2 resends the same message 2 s later.
  - A `502` keeps the message pending and reports nothing.
  - A `401` on a grab message keeps it pending and reports `telegram_refused`. Once the stub
    accepts, the next poll delivers the grab message and clears the issue. The chat never receives
    a `notifications.telegram` issue. With the issue open, responses `200` then `502` in one poll
    clear it.
  - A `2xx` without `"ok": true` keeps the message pending and reports nothing.

  — demonstrates `[SO-1]`, `[SO-3]`, `[SO-4]`

- `[VC-3]` `config.Load` with both variables set returns them, reading the token from
  `TELEGRAM_BOT_TOKEN_FILE` when that is set. With both unset it returns no Telegram
  configuration. With one set and the other unset or blank, it fails naming the missing variable.
  Under the setup of `[VC-1]`, with the stub echoing the token in a refusal's `description` and in
  a redirect `Location`, neither the `telegram_refused` issue nor the captured logs contain the
  token. — demonstrates `[SO-3]`
- `[VC-4]` Client story over a router transport: the Issues list words `telegram_refused` issues
  with their source label in `en` and `fr`, not with `issue_unknown`. — demonstrates `[SO-4]`

- `[VC-5]` Under the setup of `[VC-1]`, grabs carrying `size_bytes` 4200000000 and `score` 1250,
  and two import rows whose episodes share one 1.5 GB file, send `Quality`, `Size: 4.2 GB`,
  `Score: 1250` and `Indexer` lines without the release name, and the import names `Size: 1.5 GB`.
  A grab without `size_bytes` or `score` leaves those lines out. An issue with a title names it on
  its second line. — demonstrates `[SO-5]`

## Caveats

- `[C-1]` `docs/tasks.spec.md` `PendingIssues` is shipped but unused by the notifier (`[KD-2]`).
- `[C-2]` Imports of a pack can land file by file, so one download may send several import
  messages. A download removed and grabbed again into the same client before one poll sends one
  grab message for both.
- `[C-3]` Configuring Telegram sends every open, undismissed issue at once, one message each,
  paced by Telegram's flood control.
- `[C-4]` Deleting a title or episode deletes its pending history rows, so their messages are
  never sent.
- `[C-6]` A wrong token or chat id shows only at the first send after startup, as a
  `telegram_refused` issue.
