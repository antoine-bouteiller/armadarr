---
title: Notifications
status: review
author: Antoine Bouteiller
date: 2026-12-12
module:
  - app/backend/internal/core/notifications
  - app/backend/internal/services/notifications
  - app/backend/internal/database/migrations
  - app/backend/cmd/armadarr
  - proto/armadarr/v1/notifications.proto
  - app/frontend/src/features/notifications
  - app/frontend/src/routes/settings
related:
  - docs/tasks.spec.md
  - docs/grabbing.spec.md
  - docs/importing.spec.md
  - docs/database_schema.spec.md
  - docs/authentication.spec.md
  - docs/localization.spec.md
---

## Why

Armadarr works in the background, so the operator only learns about a new problem, a grab or an
import by opening it. Autoscan sent these to Telegram. Armadarr sends them to one Telegram chat,
configured on a settings page, and keeps reminding about a problem until it is fixed or dismissed
without repeating it on every run.

- `[G-1]` Send a Telegram message when an issue is first seen, when a release is grabbed, and
  when a download is imported.
- `[G-2]` Remind about an issue still open and not dismissed 3 days and 7 days after it was first
  seen, then every 7 days.
- `[G-3]` Configure the Telegram bot and chat on a settings page, applied without a restart.
- `[NG-1]` Channels other than Telegram, and per-user notifications
  (`docs/database_schema.spec.md` `[NG-4]`).
- `[NG-2]` Telegram bot commands and dialogs.
- `[NG-3]` The 3-day hold before alerting about a missing subtitle
  (`docs/database_schema.spec.md` `[C-3]`). No subtitles source exists yet.

## Design

- `[PI-1]` Notify from stored state, not from in-process calls. Issues and `history` are already
  durable, so a restart or a Telegram outage delays a message instead of losing it.
- `[PI-2]` Prefer a repeated message over a lost one.

| Decision                  | Choice                                                                                                                                                                                                                        | Rationale                                                                                                                                                                     |
| ------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `[KD-1]` Notifier         | One loop in `app/backend/internal/core/notifications`, started by `main` next to the download queue, polls every 30 s. It is not a task-manager job.                                                                          | The task manager runs one job at a time (`docs/tasks.spec.md` `[KD-3]`), so a library scan would hold messages back for its whole run.                                        |
| `[KD-2]` Issue messages   | The notifier reads `ListIssues` and sends each due issue (`[CT-2]`), then `MarkNotified`. Reminders reuse `notified_at` as the time of the last message, so no column is added.                                               | The issue store already keys an issue by its problem and restarts it on a reason change (`docs/tasks.spec.md` `[KD-9]`).                                                      |
| `[KD-3]` Grab and import  | `grabbed` and `imported` rows of `history` are the events. A new `history.notified_at` marks the sent ones. Rows of one event and `download_id` in one poll make one message.                                                 | A grab of a pack writes one row per episode (`docs/database_schema.spec.md` `[CT-8]`). A cursor on `history.id` could skip a row whose transaction commits after a later one. |
| `[KD-4]` Unconfigured     | Without a configuration, the notifier marks pending grab and import rows without sending them, and leaves issues unmarked.                                                                                                    | Configuring Telegram later sends the current problems, not a backlog of past downloads.                                                                                       |
| `[KD-5]` Wording          | Messages are English text built on the server from stored fields: an issue's source, reason, subject and params, and a history row's titles and `data`. They never reuse the client's issue sentences.                        | Server text stays English (`docs/localization.spec.md` `[NG-4]`). The client's sentences live in the Paraglide catalog, which the server does not load.                       |
| `[KD-6]` Configuration    | The setting key `notifications.telegram`, sealed like `plex.link`, holds the bot token and chat id. Saving sends a test message first and stores nothing when Telegram refuses it. The token is never returned to the client. | One message checks both the token and the chat. The token grants control of the bot.                                                                                          |
| `[KD-7]` Delivery failure | A refused or failed send leaves the message pending for the next poll. A refusal other than flood control is an issue of the source `notifications.telegram`, cleared by the next successful send.                            | A revoked token or a removed chat shows on Issues, the one place left to see it.                                                                                              |

## Outcome

- `[SO-1]` The configured chat receives one message per new issue, per grabbed download and per
  imported download, once the event is stored. — demonstrated by `[VC-1]`, `[VC-2]`
- `[SO-2]` An issue still open and not dismissed is reminded 3 and 7 days after it was first seen,
  then every 7 days. A dismissed issue sends nothing. — demonstrated by `[VC-1]`
- `[SO-3]` The operator configures Telegram on `/settings/notifications` without a restart, and the
  token never leaves the server. — demonstrated by `[VC-3]`, `[VC-4]`
- `[SO-4]` A Telegram outage delays messages without losing them, and a refused configuration
  shows on Issues. — demonstrated by `[VC-2]`

## Contracts

### [CT-1] Notifier loop

Kind: boundary · Anchor: null

```mermaid
flowchart TD
  T["every 30 s"] --> C{"configured?"}
  C -- no --> M["mark pending grabbed and imported rows notified"]
  C -- yes --> I["send due issues, oldest first_seen_at first, MarkNotified each"]
  I --> H["send pending history, grouped by (event, download_id), oldest first; set notified_at"]
  H --> R["reconcile notifications.telegram: empty after a success, the refusal otherwise"]
```

- One message at a time. A message is marked only after Telegram accepts it, so a crash between
  the two repeats it (`[PI-2]`).
- A `429` waits the response's `parameters.retry_after` seconds, then retries the same message.
  Any other failure ends the poll and keeps the remaining messages pending.
- A poll classifies a response by its HTTP status, not by `error_code`, which the Bot API
  documents as subject to change.
- `[KD-4]` applies to the rows pending when an unconfigured poll runs. A row written before
  configuration but first read after it is sent.

### [CT-2] Reminder schedule

Kind: invariant · Anchor: null

```text
points(issue) = first_seen_at + {0, 3 d, 7 d, 14 d, 21 d, …}     # every 7 days after day 7
latest(issue) = the last point ≤ now

due(issue) := dismissed_at IS NULL
            ∧ (notified_at IS NULL ∨ notified_at < latest(issue))
```

- Several points missed while Armadarr was down or the issue was dismissed send one message, at
  the next poll. Restoring a dismissed issue past a missed point sends one reminder.
- A reason change restarts `first_seen_at` and clears `notified_at` (`docs/tasks.spec.md`
  `[KD-9]`), so the schedule restarts with a first message.
- An issue deleted and reported again is a new issue (`docs/tasks.spec.md` `[C-2]`).
- `MarkNotified` matches `first_seen_at`, so a reason change during a send leaves the new problem
  due (`docs/tasks.spec.md` `[CT-3.1]`).

### [CT-3] Schema

Kind: schema · Anchor: null

```sql
ALTER TYPE setting_key ADD VALUE 'notifications.telegram';
-- text comparison: a value added by ADD VALUE cannot be used before its transaction commits
ALTER TABLE settings DROP CONSTRAINT settings_check,
  ADD CHECK (key::text NOT IN ('plex.link', 'notifications.telegram') OR value ~ '^v[0-9]+:');

ALTER TYPE issue_source ADD VALUE 'notifications.telegram';
ALTER TYPE issue_reason ADD VALUE 'telegram_refused';

ALTER TABLE history ADD COLUMN notified_at timestamptz;
UPDATE history SET notified_at = occurred_at;            -- no backlog on upgrade
CREATE INDEX ON history (id) WHERE notified_at IS NULL AND event IN ('grabbed', 'imported');
```

`notifications.telegram` is sealed with aad `settings.value:notifications.telegram` and holds
`{"bot_token", "chat_id"}`. The `telegram_refused` issue has scope `send`, subject `Telegram`
and params `{"status", "description"}` from Telegram's response.

### [CT-4] Messages

Kind: type · Anchor: null

```text
issue, first     ⚠️ <source> · <reason>
                 <subject>
                 <param>: <value>                 # one line per param, sorted by name
issue, reminder  same, first line "⏰ Still open after <n> days · <source> · <reason>"
grabbed          ⬇️ Grabbed <title>[ S01E01–E03]
                 <source_title>
                 <quality> · <indexer name> → <client name> · <origin>
imported         ✅ Imported <title>[ S01E02]
                 <source_title>
```

- Plain text, no `parse_mode`, so release names need no escaping.
- `<title>` is the movie or series as `Title (Year)`. A group of episodes lists them in season
  and episode order.
- A message longer than 4096 characters, the Bot API limit, is cut to 4096 with a trailing `…`.

### [CT-5] API and screen

Kind: api · Anchor: null

```proto
// proto/armadarr/v1/notifications.proto
service NotificationService {
  rpc GetTelegram(GetTelegramRequest) returns (GetTelegramResponse); // NO_SIDE_EFFECTS
  rpc SaveTelegram(SaveTelegramRequest) returns (SaveTelegramResponse);
}

message GetTelegramRequest {}

message GetTelegramResponse {
  bool configured = 1;
  string chat_id = 2;
}

message SaveTelegramRequest {
  optional string bot_token = 1; // unset keeps the stored token
  string chat_id = 2;            // empty with an unset bot_token removes the configuration
}

message SaveTelegramResponse {}
```

| RPC            | Errors                                                                                                                         |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------ |
| `SaveTelegram` | `InvalidArgument` without a token to use. `FailedPrecondition` with Telegram's `description` when the test message is refused. |

`/settings/notifications` is a settings area after Library. It shows whether Telegram is
configured, the chat id, a token field that is empty and write-only, Save and Remove. Both the
service and the screen are private (`docs/authentication.spec.md` `[CT-1]`).

The bot token never appears in a response, an issue, a log or an error. Go's `*url.Error` embeds
the request URL, which contains the token, so a transport error is reported without its URL.

## Acceptance

- `[VC-1]` Under `testing/synctest`, against a stub Telegram server and a migrated test database,
  each issue below is reported at day 0 and stays open. — demonstrates `[SO-1]`, `[SO-2]`

  | Issue                                 | Messages on day                        |
  | ------------------------------------- | -------------------------------------- |
  | Untouched                             | 0, 3, 7, 14, 21, and none in between   |
  | Dismissed at day 1, restored at day 9 | 0, 9, 14                               |
  | Notifier stopped from day 2 to day 10 | 0, 10, 14                              |
  | Reason changed at day 4               | 0, 3, then 4, 7, 11 for the new reason |
  | Dismissed at day 1, never restored    | 0                                      |

- `[VC-2]` Against a stub Telegram server: a grab of `Show.S01E02E03` sends one message naming
  S01E02–E03, and its import sends one. Rows written while unconfigured are never sent after
  configuration. A `429` with `retry_after` 2 resends the same message 2 s later. A `401` keeps
  the message pending and reports `telegram_refused`. The next accepted send delivers it and
  clears the issue. — demonstrates `[SO-1]`, `[SO-4]`
- `[VC-3]` Through the generated Go client: `SaveTelegram` with a token the stub refuses returns
  `FailedPrecondition` and stores nothing. With an accepted token it stores the sealed value and
  the stub receives one test message. `GetTelegram` returns the chat id and no token. With the
  stub's listener closed, the error and the captured logs do not contain the token. —
  demonstrates `[SO-3]`
- `[VC-4]` Client story over a router transport: Save without touching the token field sends
  `SaveTelegram` with `bot_token` unset. A `FailedPrecondition` shows Telegram's description. —
  demonstrates `[SO-3]`

## Caveats

- `[C-1]` This spec changes other specs, to be amended when it is accepted:
  `docs/tasks.spec.md` `[G-4]`, `[NG-1]`, `[SO-6]` and `[VC-7]` send an issue once and name
  `PendingIssues`, which `[KD-2]` leaves unused. `docs/database_schema.spec.md` `[NG-3]` keeps
  Telegram configured by environment, and `[CT-3]` and `[CT-8]` gain the columns and values of
  `[CT-3]`.
- `[C-2]` Imports of a pack can land file by file, so one download may send several import
  messages.
- `[C-3]` Configuring Telegram sends every open, undismissed issue at once, one message each,
  paced by Telegram's flood control.
