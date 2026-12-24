---
title: Tasks and Issues
status: amended
author: Antoine Bouteiller
date: 2026-12-08
module:
  - app/backend/cmd/armadarr
  - app/backend/internal/core/tasks
  - app/backend/internal/core/titlelabel
  - app/backend/internal/services/tasks
  - app/backend/internal/services/issues
  - app/backend/internal/services/internal/issuewire
  - app/backend/internal/database/migrations
  - .golangci.yml
  - sqlc.yaml
  - proto/armadarr/v1/tasks.proto
  - proto/armadarr/v1/issues.proto
  - app/frontend/src/features/tasks
  - app/frontend/src/features/issues
  - app/frontend/src/routes/settings
  - app/frontend/src/routes/issues
  - app/frontend/src/components/navigation
  - docs/mockups/index.html
related:
  - docs/project_foundation.spec.md
  - docs/database_schema.spec.md
  - docs/authentication.spec.md
  - docs/profiles.spec.md
  - docs/library/library.spec.md
  - docs/download_clients.spec.md
---

## Why

Armadarr's daily work runs in the background against flaky outside services: the TRaSH guide sync,
the library scan, the metadata refresh, and later the subtitle checks. That work finds problems the
operator has to fix by hand: a library folder without a `{tmdb-N}` token, an unmounted root folder,
a guide that fails to download, or an unreachable download client. One manager schedules jobs
and keeps each job's last run across restarts. Jobs and pollers share one issue store, so the
operator can see current problems without following logs or notifications.

- `[G-1]` Run every recurring job on one schedule, one at a time, resuming after a restart instead
  of rerunning work that is not due.
- `[G-2]` Show each job's state, last run, failure and next run, and run one on demand, from one
  settings area.
- `[G-3]` Keep the current problems reported by jobs and other background sources across
  restarts, and list them on one screen where the operator can dismiss them.
- ~~`[G-4]` Mark which problems have been notified, so a notifier sends each new problem once and
  never a dismissed one.~~
- `[G-4.1]` Record when a problem was last notified, so a notifier never sends a dismissed one and
  starts again on a changed reason.
- ~~`[NG-1]` Sending notifications. The notifications spec, which also takes over Autoscan's
  Telegram bot, reads and sets `notified_at` through `PendingIssues` and `MarkNotified` (`[CT-3.1]`).~~
- `[NG-1.1]` Sending notifications and when to remind. `docs/notifications.spec.md` reads issues
  through `ListIssues` and sets `notified_at` through `MarkNotified` (`[CT-3.1]`).
- `[NG-2]` History of past runs and of resolved problems. Only each job's last run and the current
  problems are stored.
- `[NG-3]` Problems the operator reports by hand, and Seerr's issues
  (`docs/database_schema.spec.md` `[NG-4]`).
- `[NG-4]` Scheduling per-key work that runs every few seconds, such as the download-client
  pollers. It keeps `task.Group` (`docs/project_foundation.spec.md` `[CT-5]`).

## Design

- `[PI-1]` Each source owns the full set of problems in each scope it checks. The issue store
  makes the stored set match. Reporting does not depend on who schedules the work.
- `[PI-2]` An issue is identified by what is wrong and where, not by when it was seen, so the same
  problem seen again is the same issue.

| Decision                          | Choice                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               | Rationale                                                                                                                                                                                                                                                                                                                                                               |
| --------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `[KD-1]` Manager                  | `app/backend/internal/core/tasks` holds one `Manager`. A domain or service with recurring work takes the manager in its constructor, registers its job there and keeps the returned `Handle`. `app/backend/cmd/armadarr` builds the manager, passes it to every owner, then runs it next to the download queue.                                                                                                                                                                                      | One place owns scheduling, failure handling and status. The manager is passed explicitly, so wiring stays in `main.go` with no global registry and no `init()` side effect (`docs/project_foundation.spec.md` `[KD-6.1]`).                                                                                                                                              |
| ~~`[KD-2]` Schedule~~             | ~~A job is due `Every` after its last run finished, or `Backoff(failures)` after it when that run failed, read from `task_runs` across restarts. A job that never ran is due at once.~~                                                                                                                                                                                                                                                                                                              | ~~A restart redoes no daily work that is not due, so startup stays light. A first run that fails retries on the backoff instead of waiting a full period.~~                                                                                                                                                                                                             |
| `[KD-2.1]` Schedule               | A job's `Schedule` is a cron expression of minutes and hours in server local time, whose other fields are `*`. A job is due at the first matching minute after its last run finished, or `Backoff(failures)` after that finish when the run failed, read from `task_runs` across restarts. A job that never ran is due at once.                                                                                                                                                                      | Heavy jobs run at hours chosen for low load, whatever time the server first started, and a run's length does not shift later runs. Counting from the finish, a run that overruns a scheduled time does not start again at once. A restart redoes no work that is not due. A first run that fails retries on the backoff instead of waiting for the next scheduled time. |
| `[KD-3]` Concurrency              | One run at a time across every job. When the slot frees, a requested job runs first, then the job due earliest, then the first registered. A run is never interrupted for another.                                                                                                                                                                                                                                                                                                                   | Jobs due together after a long downtime run in turn. The library's scan and refresh never overlap the guide sync. A manual run does not wait behind work that is only due.                                                                                                                                                                                              |
| `[KD-4]` Requests                 | `Handle.Request` makes a waiting job due at once. During that job's run it queues exactly one more run, however many requests arrive.                                                                                                                                                                                                                                                                                                                                                                | Sync now, Scan now and saving a selection share one rule instead of each writing a queue.                                                                                                                                                                                                                                                                               |
| `[KD-5]` Failures                 | A run fails as a whole by returning a `*Failure` carrying a reason from `issue_reason`, a subject, params and an error message for logs. Any other error, or a panic, is a failure with reason `unexpected_error`, the job's name as subject and the error text as the `error` param. The manager keeps a run's failure as the only issue of the job's scope `run`, and reconciles `run` empty after a success. Problems a run finds while it carries on are issues in its own scopes, not failures. | Every reason, a whole-run failure's included, is a value of a closed set, so the screen and the notifier render it without code of their own. `unexpected_error` marks a bug apart from a known failure.                                                                                                                                                                |
| `[KD-6]` Stored state             | `task_runs` holds each job's last start, finish and consecutive failures. The last failure is the job's `run` issue. Whether a job runs, waits for the slot or has a run queued is kept in memory.                                                                                                                                                                                                                                                                                                   | The schedule and the status survive a restart. The failure details have one home, which the Issues screen and the notifier already read.                                                                                                                                                                                                                                |
| `[KD-7]` Issue key                | `(source, scope, subject)`. `source` names the reporting job or component. `scope` is the unit the source checks together, such as a root folder or client. `subject` is what is wrong, such as a path.                                                                                                                                                                                                                                                                                              | A source leaves scopes it did not check untouched.                                                                                                                                                                                                                                                                                                                      |
| `[KD-8]` Reconciliation           | A job uses `Report.Reconcile` during its run or `Handle.Clear` when it stops covering a scope. Other sources use a `Reporter` bound to their source. Each reconcile replaces one scope's set in one transaction.                                                                                                                                                                                                                                                                                     | A source reports what it sees now without tracking what it reported before.                                                                                                                                                                                                                                                                                             |
| `[KD-9]` Reason change            | An issue whose `reason` changes is a new problem: `first_seen_at` restarts, and its dismissal and notification are cleared. A change of `params` alone keeps them.                                                                                                                                                                                                                                                                                                                                   | A dismissed `Notes` folder must not hide a later, different problem at the same path. Params can carry changing detail, such as error text.                                                                                                                                                                                                                             |
| `[KD-10]` Dismissal               | Dismissing hides an issue from the default list and from notification while it lasts. When the source reconciles the scope without it, the row is deleted, so a return is a new, visible issue.                                                                                                                                                                                                                                                                                                      | An expected oddity stays quiet without an exclusion list that outlives the problem.                                                                                                                                                                                                                                                                                     |
| `[KD-11]` Closed sets             | `source` is an `issue_source` value, separate from `task_name`. Each owner's migration adds its sources and reasons. A scheduled job uses its name in both enums. The source writes the reason and params the client uses to render an issue (`docs/database_schema.spec.md` `[CT-12.1]`).                                                                                                                                                                                                           | The database rejects a misspelled source or reason without requiring a source to be a scheduled job.                                                                                                                                                                                                                                                                    |
| `[KD-12]` Download-client pollers | Pollers keep `task.Group`. They report unreachable clients as `downloads.poller` without registering a job or writing `task_runs` (`docs/download_clients.spec.md` `[CT-9.2]`).                                                                                                                                                                                                                                                                                                                      | The poll already checks the connection. Reporting its result does not require a second probe or a turn in the task manager's slot.                                                                                                                                                                                                                                      |
| `[KD-13]` Screens                 | `/settings/tasks` is a settings area. `/issues` is an entry in the Manage group, before Settings. Both are on the private surface only.                                                                                                                                                                                                                                                                                                                                                              | Tasks sit with the settings that start them. Issues name paths and errors meant for the operator (`docs/authentication.spec.md` `[CT-1]`).                                                                                                                                                                                                                              |
| `[KD-14]` Issue display           | One component in `app/frontend/src/features/issues` renders an issue wherever a screen shows one: its message, its fix link (`[KD-15]`), and View issue, which opens `/issues#<id>`. A note on the object an issue concerns shows it even when dismissed.                                                                                                                                                                                                                                            | The operator recognizes a problem the same way on every screen and reaches both its fix and its row on Issues.                                                                                                                                                                                                                                                          |
| `[KD-15]` Fix links               | The client derives an issue's fix link from its source, reason and scope with one map in `app/frontend/src/features/issues` (`[CT-5]`). An issue without an entry has no fix link, and a screen leaves out a link to itself.                                                                                                                                                                                                                                                                         | Routes are a client concern: no column or proto field stores them, and moving a route needs no migration.                                                                                                                                                                                                                                                               |
| `[KD-16]` One source of truth     | A screen showing a problem a source reports reads it from the issue store, through `ListIssues` or a task's `failure`, which is its `run` issue. No source keeps another copy of the problem for a screen.                                                                                                                                                                                                                                                                                           | A problem shows, changes and clears at the same time on every screen.                                                                                                                                                                                                                                                                                                   |
| `[KD-17]` Issue titles            | `ListIssues` sets `Issue.title` to the movie or series an issue concerns, with its episodes, resolved from the subject path when the issues are read (`[CT-6]`). A screen and the notifier show it in place of the subject. Other RPCs that carry an issue leave it empty.                                                                                                                                                                                                                           | A path or file name is harder to read than the title it belongs to. Resolving on read keeps the issue key and reconciliation unchanged, and follows a renamed title.                                                                                                                                                                                                    |

## Outcome

- `[SO-1]` Jobs run when due and one at a time, and a restart runs only the jobs that are due. —
  demonstrated by `[VC-1.1]`, `[VC-2]`
- `[SO-2]` Requests during a run add exactly one more run, ahead of jobs that are only due. —
  demonstrated by `[VC-1.1]`
- `[SO-3]` Problems reported by scheduled jobs and other sources survive restarts until their
  scope is reconciled without them. Every problem has a reason from a closed set. — demonstrated
  by `[VC-2]`, `[VC-3]`, `[VC-8]`
- `[SO-4]` The operator sees every job's state, last run, failure and next run, and runs one now. —
  demonstrated by `[VC-4]`, `[VC-6]`
- `[SO-5]` The operator lists current issues, dismisses one and restores it. A dismissed issue stays
  hidden while it lasts, and a different problem at the same subject shows again. — demonstrated
  by `[VC-3]`, `[VC-5]`, `[VC-6]`
- ~~`[SO-6]` A notifier lists the issues neither dismissed nor notified and marks each one it sends,
  so it sends each problem once and never a dismissed one, and a changed reason is sent again.~~
- `[SO-6.1]` A notifier marks each issue it sends with the time of the send. A changed reason
  clears the mark, and a mark for a problem whose reason changed since it was read changes nothing.
  — demonstrated by `[VC-3]`, `[VC-7]`
- `[SO-7]` Every screen showing an issue renders it the same way, from the issue store, with View
  issue and, when the client maps its source, a link to where it is fixed. — demonstrated by
  `[VC-6]`
- `[SO-8]` The Issues list names the movie or series an issue's path belongs to, with the episodes
  of a media file, instead of the path. — demonstrated by `[VC-9]`, `[VC-10]`

## Contracts

~~`[CT-1]` scheduled a job `Every` a duration after its last run finished.~~

### [CT-1.1] Manager

Kind: api · Anchor: `app/backend/internal/core/tasks/manager.go#Manager`

```go
// app/backend/internal/core/tasks/manager.go
type Job struct {
	Name     TaskName                         // a task_name value
	Schedule string                           // cron minutes and hours in server local time, such as "0 3 * * *"
	Backoff  func(failures int) time.Duration // wait after the nth consecutive failure; nil means Schedule
	Run      func(ctx context.Context, r *Report) error
}

type Failure struct {
	Reason  IssueReason
	Subject string
	Message string
	Params  map[string]string
}

func (f *Failure) Error() string

type Report struct{ /* … */ }

// Reconcile makes issues the current set of one of the job's scopes (`[CT-3.1]`).
func (r *Report) Reconcile(ctx context.Context, scope string, issues []Issue) error

type State int

const (
	Idle    State = iota // not due
	Pending              // due, waiting for the slot
	Running
)

type Status struct {
	Name       TaskName
	State      State
	Queued     bool      // one more run requested during this one
	StartedAt  time.Time // start of the last recorded run; zero when none has been recorded
	FinishedAt time.Time // end of the last recorded run
	Failures   int        // consecutive failed runs
	Failure    *StoredIssue // the job's `run` issue, nil after a success
	NextAt     time.Time  // when it is due; zero while Pending or Running
}

func NewManager(store *Store) *Manager
func (m *Manager) Register(j Job) *Handle // panics after Run, on a name registered twice, or on an invalid Schedule
func (m *Manager) Run(ctx context.Context) error
func (m *Manager) List(ctx context.Context) ([]Status, error) // in registration order
func (m *Manager) Request(name TaskName) bool // uses the named job's Handle; false if absent

type Handle struct{ /* … */ }

func (h *Handle) Request() // never blocks
func (h *Handle) Status(ctx context.Context) (Status, error)
func (h *Handle) Clear(ctx context.Context, scope string) error
```

```mermaid
stateDiagram-v2
  [*] --> Pending : never ran, or due
  [*] --> Idle : not due
  Idle --> Pending : due, or Request
  Pending --> Running : slot frees, in KD-3 order
  Running --> Idle : run ends, no Request during it
  Running --> Pending : run ends, Request during it (Queued)
```

- Call `Run` once per manager. It reads every registered job's `task_runs` row, then runs due jobs
  in the order of `[KD-3]` until `ctx` ends. It returns an error only when that first read fails,
  before any run.
- A `Request` made before `Run` is kept: the job is requested once `Run` has read `task_runs`.
- `Schedule` has five fields. The minute and hour fields are each `*`, `*/N` or a comma-separated
  list of values. The day-of-month, month and day-of-week fields must be `*`.
- A `Backoff` result that is not positive panics, as in `task.Run`
  (`docs/project_foundation.spec.md` `[CT-5]`).
- After a run that ends before `ctx`, the manager writes the job's row and reconciles its `run`
  scope: empty after a success, the failure otherwise (`[KD-5]`). `errors.As` finds a wrapped
  `*Failure`. A run cancelled by `ctx` records nothing, and `Run` waits for it to return. For a
  run that finishes before cancellation, `Run` waits for a bounded recording attempt.
- A failure is logged with the job's name. A database error while recording a run is logged, and
  the schedule continues from the run's result kept in memory. Status keeps the last recorded
  run and its failure together.
- `Report.Reconcile` and `Handle.Clear` use the issue source with the same name as the job. They
  reject the scope `run`, which only the manager writes. A `Report` is valid only during its run.

### [CT-2] Tables

Kind: schema · Anchor: `app/backend/internal/database/migrations/00002_tasks.sql`

The `tasks` migration creates `task_name`, `issue_source`, `issue_reason`, `task_runs` and `issues`
(`docs/database_schema.spec.md` `[CT-12.1]`, `[CT-14]`) and adds `unexpected_error` to
`issue_reason`. It precedes migrations that add jobs or issue sources. The task manager writes
`task_runs`. The issue store writes `issues` on behalf of its callers.

~~`[CT-3]` used UUIDs for stored issue ids.~~

### [CT-3.1] Issues

Kind: api · Anchor: `app/backend/internal/core/tasks/issues.go#Store`, `app/backend/internal/core/tasks/issues.go#Reporter`

```go
// app/backend/internal/core/tasks/issues.go
type Issue struct {
	Subject string
	Reason  IssueReason
	Params  map[string]string
}

func NewStore(pool *pgxpool.Pool) *Store
func (s *Store) Reporter(source IssueSource) *Reporter

type Reporter struct{ /* … */ }

func (r *Reporter) Reconcile(ctx context.Context, scope string, issues []Issue) error

type StoredIssue struct {
	ID          int32
	Source      IssueSource
	Scope       string
	Issue
	FirstSeenAt time.Time
	DismissedAt *time.Time
	NotifiedAt  *time.Time
}

// ListIssues returns issues by FirstSeenAt, newest first, dismissed ones only when asked.
func (s *Store) ListIssues(ctx context.Context, includeDismissed bool) ([]StoredIssue, error)
func (s *Store) DismissIssue(ctx context.Context, id int32) error
func (s *Store) RestoreIssue(ctx context.Context, id int32) error

// PendingIssues returns issues neither dismissed nor notified, by FirstSeenAt, oldest first.
func (s *Store) PendingIssues(ctx context.Context) ([]StoredIssue, error)

// MarkNotified sets NotifiedAt of an issue still first seen at firstSeenAt.
func (s *Store) MarkNotified(ctx context.Context, id int32, firstSeenAt time.Time) error

var ErrIssueNotFound = errors.New("issue not found")
```

`main` gives each non-job source a reporter bound to its own `issue_source` value. A reporter
does not register a job and rejects the scope `run` without writing anything.

A reconcile of `(source, scope)`, from `Reporter.Reconcile`, `Report.Reconcile`, `Handle.Clear`
or the manager recording a run, makes the stored set match in one transaction:

| Stored issue in `(source, scope)`   | Reconcile                                                                                    |
| ----------------------------------- | -------------------------------------------------------------------------------------------- |
| absent, subject in the set          | inserted, `first_seen_at` now                                                                |
| present, same subject and reason    | `params` updated. `first_seen_at`, `dismissed_at` and `notified_at` kept                     |
| present, same subject, other reason | `reason` and `params` updated, `first_seen_at` now, `dismissed_at` and `notified_at` cleared |
| present, subject not in the set     | deleted                                                                                      |

- A reconcile with an empty set deletes the scope's issues. It rejects a set naming one subject
  twice, and then changes nothing.
- A reconcile with the set already stored writes nothing.
- `DismissIssue` and `RestoreIssue` set and clear `dismissed_at`. Both return `ErrIssueNotFound`
  for an id no longer stored, such as an issue resolved since it was listed.
- `MarkNotified` serves the notifier (`[NG-1.1]`), which does not read `PendingIssues`.
  `MarkNotified` matches on `first_seen_at` too, so a reason change after the notifier read the
  issue (`[KD-9]`) leaves the new problem pending. A reason change advances `first_seen_at` even
  when wall time has not advanced at database precision. Acknowledging a gone or changed issue
  changes nothing, without error.

~~`[CT-4]` encoded issue ids as strings and rejected malformed ids with `InvalidArgument`.~~

### [CT-4.1] API

Kind: api · Anchor: `proto/armadarr/v1/tasks.proto`, `proto/armadarr/v1/issues.proto`

```proto
// proto/armadarr/v1/tasks.proto
service TaskService {
  rpc ListTasks(ListTasksRequest) returns (ListTasksResponse); // NO_SIDE_EFFECTS, every job's Status
  rpc RunTask(RunTaskRequest) returns (RunTaskResponse);       // Handle.Request of the named job
}

enum TaskState {
  TASK_STATE_UNSPECIFIED = 0;
  TASK_STATE_IDLE = 1;
  TASK_STATE_PENDING = 2;
  TASK_STATE_RUNNING = 3;
}

message Task {
  string name = 1;
  TaskState state = 2;
  bool queued = 3;
  google.protobuf.Timestamp started_at = 4;  // unset when no run has been recorded
  google.protobuf.Timestamp finished_at = 5; // unset when no run has been recorded
  int32 failures = 6;
  Issue failure = 7;                         // the job's `run` issue, unset after a recorded success
  google.protobuf.Timestamp next_at = 8;     // unset while pending or running
}

message ListTasksRequest {}

message ListTasksResponse {
  repeated Task tasks = 1; // in registration order
}

message RunTaskRequest {
  string name = 1;
}

message RunTaskResponse {}

// proto/armadarr/v1/issues.proto
service IssueService {
  rpc ListIssues(ListIssuesRequest) returns (ListIssuesResponse); // NO_SIDE_EFFECTS
  rpc DismissIssue(DismissIssueRequest) returns (DismissIssueResponse);
  rpc RestoreIssue(RestoreIssueRequest) returns (RestoreIssueResponse);
}

message ListIssuesRequest {
  bool include_dismissed = 1;
}

message Issue {
  reserved 5;
  reserved "message";

  int32 id = 1;
  string source = 2;
  string subject = 3;
  string reason = 4;
  google.protobuf.Timestamp first_seen_at = 6;
  optional google.protobuf.Timestamp dismissed_at = 7;
  string scope = 8;
  map<string, string> params = 9;
  string title = 10; // `[CT-6]`, set by ListIssues only
}

message ListIssuesResponse {
  repeated Issue issues = 1;
}

message DismissIssueRequest {
  int32 id = 1;
}

message DismissIssueResponse {}

message RestoreIssueRequest {
  int32 id = 1;
}

message RestoreIssueResponse {}
```

| RPC                            | Errors                                   |
| ------------------------------ | ---------------------------------------- |
| `RunTask`                      | `NotFound` for a name no job registered. |
| `DismissIssue`, `RestoreIssue` | `NotFound` for 0 or an unknown id.       |

`tasks.proto` imports `Issue` from `issues.proto`. Both services are private
(`docs/authentication.spec.md` `[CT-1]`).

### [CT-5] Screens

Kind: boundary · Anchor: `app/frontend/src/routes/settings/tasks/+page.svelte`, `app/frontend/src/routes/issues/+page.svelte`, `app/frontend/src/features/issues/issue-display.svelte`

`/settings/tasks`:

| Element | Behavior                                                                                                                                      |
| ------- | --------------------------------------------------------------------------------------------------------------------------------------------- |
| List    | One row per job, in `ListTasks` order: its label, its state, when its last run finished and how long it took, and its next run.               |
| State   | Running, with "1 more queued" when `queued`. Waiting for the running job when Pending. Otherwise the last run's outcome, Succeeded or Failed. |
| Failure | A failed job shows its failure as an issue (`[KD-14]`).                                                                                       |
| Run now | Sends `RunTask` with the job's name. Disabled while a run is queued or the job is Pending.                                                    |
| Refresh | The list reloads every 5 s while the area is open.                                                                                            |

The client labels each job, and shows a name it has no label for as is.

`/issues`:

| Element        | Behavior                                                                                                                                                                                |
| -------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| List           | One row per issue (`[KD-14]`), newest first, with its title, or its subject without one (`[CT-6]`), source label and age since first seen. Uses the source name if no label is defined. |
| Target         | Opening `/issues#<id>` marks that issue's row and scrolls to it. It turns on Show dismissed if the issue is already dismissed. An id not listed marks nothing.                          |
| Dismiss        | Each row's Dismiss sends `DismissIssue` and removes the row from the default list. With Show dismissed on, the row is marked dismissed.                                                 |
| Show dismissed | A toggle lists dismissed issues too, marked as dismissed, each with Restore, which sends `RestoreIssue`.                                                                                |
| Empty          | Without issues, the screen says nothing needs attention.                                                                                                                                |
| Failure        | A `NotFound` on Dismiss or Restore reloads the list. Another failure keeps the row and shows the Connect error.                                                                         |

Fix links (`[KD-15]`). The spec owning a source adds its rows here:

| Source                  | Reason                | Fix link                                                                          | Label         |
| ----------------------- | --------------------- | --------------------------------------------------------------------------------- | ------------- |
| `downloads.import`      | any                   | `/downloads?focus=<encoded scope>`                                                | Open download |
| `downloads.poller`      | any                   | `/settings/download-clients?edit=<scope>`                                         | Edit client   |
| `indexers.calls`        | any                   | `/settings/indexers?focus=<encoded scope>`                                        | Open indexer  |
| `subtitles.providers`   | any                   | `/settings/subtitles?focus=<account ID from scope>`                               | Open provider |
| `subtitles.translation` | any                   | `/settings/subtitles?focus=<gemini or google_translate from scope>`               | Open provider |
| `profiles.sync`         | any                   | `/settings/profiles`                                                              | Open profiles |
| `subtitles.search`      | `missing_subtitle`    | `/movie/<tmdb_id>?media=<media_file_id>` or `/tv/<tmdb_id>?media=<media_file_id>` | Open file     |
| `subtitles.check`       | `unverified_subtitle` | Same title and file selection as `missing_subtitle`                               | Open file     |

`docs/mockups/index.html` shows the Tasks area, the Issues screen and its navigation entry, and
issues on the screens of their objects, before the client lands.

### [CT-6] Issue titles

Kind: invariant · Anchor: `app/backend/internal/core/titlelabel/titlelabel.go#Resolver.Issues`

```text
title(issue)    = the movie or series whose path is the subject or a parent folder of it
episodes(issue) = episodes of the media file whose path is the subject
label           = Title (Year) S01E01–E02, S02E01        # year left out when unknown
```

- An issue whose subject is not a path inside a title folder has an empty `title`, such as a root
  folder, an unmatched folder, a client, an indexer or a file in a download.
- A subtitle issue names only the title: its subject is the sidecar path, not a media file.
- The episode list uses the notifier's ranges (`docs/notifications.spec.md` `[CT-4.1]`).
- The row shows the title in the text font and the subject in the monospace font.

## Acceptance

- ~~`[VC-1]` checked that a restart ran job B 12 h after its last run finished.~~
- `[VC-1.1]` Under `testing/synctest`, starting at midnight server local time, on a migrated test
  database whose `task_name`, `issue_source` and `issue_reason` the test extends with its own
  values: given a `task_runs` row for job A (`0 2 * * *`) that finished 22 h ago and none for jobs
  B (`0 */12 * * *`) and C (`0 2 * * *`), registered in that order, each of whose runs takes 1 h, the manager runs B from 0 h and C from
  1 h. Three `Request` calls for B during C's run make B run from 2 h, before A, which is due since
  2 h. Two `Request` calls for B during its own run make its `Status` report `Queued`, and B runs
  once more from 3 h, still before A, which runs from 4 h. No two runs overlap, and by 5 h B has run
  exactly three times. A new manager started at 5 h over the same table runs nothing before 12 h,
  when B is due. — demonstrates `[SO-1]`, `[SO-2]`
- `[VC-2]` Under the setup of `[VC-1.1]`, a job F with schedule `0 0 * * *` and a backoff of 1 h doubling,
  whose runs return at once, and whose first run returns
  `&Failure{Reason: "r1", Subject: "s1", Message: "m1"}`, whose second panics and whose third
  succeeds, runs at 0 h, 1 h and 3 h. After the first run, F's `run` scope holds one issue, subject
  `s1` with reason `r1`, and `task_runs` has `failures` 1. After the second, it holds only subject
  `F` with reason `unexpected_error`, and `failures` is 2. After the third it is empty and
  `failures` is 0. A fourth run, requested, that returns `ctx.Err()` once the manager's `ctx` ends
  leaves `task_runs` and the `run` scope as the third left them, and `Run` returns only after that
  run has returned. `Report.Reconcile` with scope `run` returns an error and writes nothing. —
  demonstrates `[SO-1]`, `[SO-3]`
- `[VC-3]` As in `[VC-1.1]`, given, in job J's scope `a`, issue A (`r1`, dismissed and notified), B
  (`r1`, notified) and C, and issue X in scope `b`: a run of J that reconciles `a` with A under
  different params, B as `r2` and a new D leaves A's `first_seen_at`, `dismissed_at` and
  `notified_at` unchanged with the new params, gives B a new `first_seen_at` with neither
  timestamp, deletes C, inserts D and leaves X. Reconciling the same set again changes no
  `first_seen_at`, and a set naming D twice fails and changes nothing. `Handle.Clear` of `b` then
  deletes X. — demonstrates `[SO-3]`, `[SO-5]`
- `[VC-4]` Through the generated Go client against the test database: after F's first run of
  `[VC-2]`, `ListTasks` returns F with its last run, `failures` 1, its failure and a next run 1 h
  after it finished. `RunTask` for F makes it run at once, and `RunTask` for an unregistered name
  returns `NotFound`. — demonstrates `[SO-4]`
- `[VC-5]` Through the generated Go client against the test database: after a run reconciles one
  issue, `ListIssues` returns it with its reason and params. `DismissIssue` hides it from `ListIssues`, and
  `include_dismissed` returns it with `dismissed_at`. `RestoreIssue` lists it again. After a run
  reconciles its scope empty, `DismissIssue` on its id returns `NotFound`. — demonstrates `[SO-5]`
- `[VC-6]` Client stories over router transports built from the generated services: a failed
  `profiles.sync` shows its failure's message, Open profiles to `/settings/profiles`, and View
  issue to `/issues#<id>`. Run now sends `RunTask` with the job's name, and is disabled for a job
  with a queued run. On the Issues screen, a `downloads.poller` issue with reason
  `client_unreachable` and scope `7` links Edit client to `/settings/download-clients?edit=7`, and
  an issue of an unmapped source has no fix link. Opening `/issues#<id>` of the stub's dismissed
  issue lists dismissed issues and marks its row. Dismiss on a row sends `DismissIssue` with its id
  and removes it. Restore sends `RestoreIssue`. A `NotFound` reply lists the issues again. —
  demonstrates `[SO-4]`, `[SO-5]`, `[SO-7]`
- `[VC-7]` Under the setup of `[VC-1.1]`, given in one scope issues P, Q (dismissed) and R (notified),
  `PendingIssues` returns only P. `MarkNotified` of P with its `first_seen_at` empties
  `PendingIssues`. When a reconcile 1 h later gives P another reason, `MarkNotified` with P's
  earlier `first_seen_at` changes nothing, and `PendingIssues` returns P. — demonstrates `[SO-6.1]`
- `[VC-8]` On a migrated test database, bind a reporter to a source present in `issue_source`
  but absent from `task_name`. Without starting the manager, reconcile a scope already used by a
  job's issue. A fresh store lists both sources' issues and the reporter writes no `task_runs`
  rows. Reconciling the reporter's scope empty removes only its own issue. A reconcile of `run`
  through the reporter returns an error and writes nothing. — demonstrates `[SO-3]`

- `[VC-9]` On a migrated test database with a movie and a series whose one file holds S01E02 and
  S01E03, `Resolver.Issues` names the movie for its folder and for a file inside it, the series for
  a subtitle sidecar, and `S01E02–E03` for the media file's path. It returns nothing for a
  non-path subject, a root folder, or a sibling folder whose name starts with the movie's. —
  demonstrates `[SO-8]`
- `[VC-10]` Client story: of two `missing_subtitle` issues, the one with a title shows the title and
  not its path, and the one without shows its path. — demonstrates `[SO-8]`

## Caveats

- `[C-1]` One run at a time means Sync now can wait behind a library scan already running, for as
  long as the scan lasts. The screens show the job as waiting.
- `[C-2]` If a source clears and later reports a problem again, it is a new issue and eligible
  for notification again.
- `[C-3]` An owner that stops covering a scope clears it, or its issues stay. The owner ensures
  in-flight work cannot reconcile the scope after that clear.
- `[C-4]` Renaming or removing a source leaves its issues until a migration deletes them. If the
  source is a scheduled job, the migration also removes the old `task_runs` row.
- `[C-5]` This spec lands before `docs/profiles.spec.md` and `docs/library/library.spec.md`, whose jobs
  register with the manager and whose reasons extend `issue_reason`.
- `[C-6]` Schedules follow the server's local clock. When daylight saving time skips a scheduled
  time, the job does not run at it that day. When it repeats one, the job runs twice.
