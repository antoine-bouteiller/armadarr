---
title: Home
status: implemented
author: Antoine Bouteiller
date: 2026-12-13
module:
  - app/frontend/src/routes/+page.svelte
  - app/frontend/src/features/home
  - app/frontend/src/components/navigation
  - app/frontend/messages
  - proto/armadarr/v1/system.proto
  - proto/armadarr/v1/download_clients.proto
  - proto/armadarr/v1/library.proto
  - app/backend/internal/core/system
  - app/backend/internal/services/system
  - app/backend/internal/core/downloadclients
  - app/backend/internal/core/library
  - app/backend/internal/services/library
  - app/backend/cmd/armadarr
  - app/backend/internal/server
  - docs/mockups/index.html
related:
  - docs/mockups/index.html
  - docs/tasks.spec.md
  - docs/download_clients.spec.md
  - docs/requests.spec.md
  - docs/library/catalog.spec.md
  - docs/authentication.spec.md
  - docs/styling.spec.md
  - docs/database_schema.spec.md
  - docs/project_foundation.spec.md
---

## Why

`/` is still a placeholder. The operator opens Armadarr to learn whether anything needs them and
whether the box is healthy: open issues, broken downloads, requests to approve, how fast
downloads are going, and how much CPU, memory and disk the host has left. Today each answer sits
on its own screen, and the host's load and free space sit on none. Home gathers them on the
private surface's start page and links each one to the screen that owns it.

- `[G-1]` One private page answers "does anything need me?" and "does the host have headroom?"
  without opening another screen.
- `[G-2]` Show the host's CPU, memory and free space per mounted filesystem, live.
- `[G-3]` Show total download speed over the last two minutes as soon as the page opens.
- `[NG-1]` Metric history beyond two minutes, alerts on load or free space, and notifications.
  The panel shows the present.
- `[NG-2]` Per-process metrics, for Armadarr, qBittorrent or ffmpeg.
- `[NG-3]` Acting on a problem from Home. Every action opens the owning screen.

## Design

- `[PI-1]` Home shows and links; it decides nothing. Issue rows read the issue store
  (`docs/tasks.spec.md` `[KD-16]`), every other row reads the RPC its owning screen reads, and each
  row opens that screen.
- `[PI-2]` Host metrics are measured on demand, never stored: nothing is sampled while no one
  watches, and nothing outlives the stream.

| Decision                    | Choice                                                                                                                                                                                                                                                                                | Rationale                                                                                                                                                                                                                                         |
| --------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `[KD-1]` Name               | The page is Home, at `/`, private surface only. The navigation entry, tab and heading read Home (`nav_home`: "Home", "Accueil"). The lede keeps the date.                                                                                                                             | The page shows the server's current state, not a daily digest.                                                                                                                                                                                    |
| `[KD-2]` Sections           | Needs you; Downloads; Server; Library; Recently added, laid out as `docs/mockups/index.html` shows.                                                                                                                                                                                   | The mockup is the visual reference (`docs/styling.spec.md`).                                                                                                                                                                                      |
| `[KD-3]` Needs you rows     | In order: the 3 newest open issues through the shared issue component (`docs/tasks.spec.md` `[KD-14]`), then "N more issues" with View all when more are open; one row per failed and per stalled download; one row for pending requests. With no row: "Nothing needs you right now." | Issues come first because each names its fix. Requests collapse to one row because approval happens on `/requests`.                                                                                                                               |
| `[KD-4]` Host scope         | CPU and memory are host-wide. Memory used is `MemTotal − MemAvailable`.                                                                                                                                                                                                               | qBittorrent, ffmpeg and PostgreSQL share the host, so Armadarr's own usage does not answer "is there headroom?". `MemAvailable` counts reclaimable cache as free, as `free` does.                                                                 |
| `[KD-5]` Filesystems        | Every filesystem mounted in the service's view, one row per device, at its shortest mount point. Pseudo and memory filesystems, and mounts hidden under another mount, are excluded (`[CT-2]`).                                                                                       | The operator chose every mount over only the paths Armadarr writes to. A bind mount such as `/nix/store` would otherwise repeat its device.                                                                                                       |
| `[KD-6]` Measurement        | Read `/proc/stat`, `/proc/meminfo` and `/proc/self/mountinfo`, and call `statfs(2)` through `syscall.Statfs`. No new dependency. On another OS, CPU and memory are unset and the list is empty.                                                                                       | The deployment is NixOS (`flake.nix`). A cross-platform library such as `gopsutil` would serve only `just dev` on macOS, at the cost of a large dependency.                                                                                       |
| `[KD-7]` Delivery           | `SystemService.WatchSystemStatus` streams one status every 2 s per subscriber (`[CT-1]`).                                                                                                                                                                                             | Same cadence as the queue poller (`docs/download_clients.spec.md` `[KD-4]`). Sampling stops when the page closes.                                                                                                                                 |
| `[KD-8]` Hung filesystems   | Each `statfs` runs in its own goroutine. A sample waits up to 1 s for each filesystem and reports it `unavailable` past that. While a call is in flight, no new call starts for that mount point: every sample, from any stream, waits on the running call.                           | `statfs` on an unreachable hard-mounted NFS share blocks in the kernel and cannot be cancelled. One hung mount must not stall the panel or pile up goroutines, and a slow mount must not read as unavailable because another tab probed it first. |
| `[KD-9]` Speed history      | The download queue keeps the last 60 totals, one per 2 s, in memory. `WatchQueue` sends them in its snapshot and each new total as an event (`[CT-3]`). A total sums the download speed of connected clients only.                                                                    | The chart is full on open, and the Downloads page can draw the same chart. Like the state `docs/database_schema.spec.md` `[KD-12]` keeps out of the database, the totals are short-lived and refill after a restart.                              |
| `[KD-10]` Load tones        | CPU, memory and each filesystem use the success tone below 85 % used, the warning tone from 85 %, and the failure tone from 95 %. A filesystem's free-space text takes its warning or failure tone.                                                                                   | A nearly full download disk is the problem that fails grabs ("No space left on device").                                                                                                                                                          |
| `[KD-11]` Library overview  | `LibraryService.GetLibraryOverview` returns the counts and the Recently added shelf in one call (`[CT-4]`).                                                                                                                                                                           | Summaries carry no `added_at` and no episode counts, so the client cannot derive either from `ListMovies` and `ListSeries`.                                                                                                                       |
| `[KD-12]` Missing subtitles | Once the subtitles job ships, its missing-subtitle issues collapse into one "Missing subtitles" row linking to `/subtitles`, and leave the issue rows.                                                                                                                                | One row per video would push every other issue off the page.                                                                                                                                                                                      |

## Outcome

- `[SO-1]` On the private surface, `/` is Home: the navigation, tab bar and heading say Home, and
  the page shows Needs you, Downloads, Server, Library and Recently added. — demonstrated by
  `[VC-1]`
- `[SO-2]` Needs you lists the newest open issues, failed and stalled downloads, and pending
  requests, each linking to its owning screen, and the lede counts them. — demonstrated by `[VC-2]`
- `[SO-3]` The download chart opens with up to two minutes of totals and advances every 2 s. —
  demonstrated by `[VC-3]`
- `[SO-4]` The Server panel shows host CPU, memory and free space per mounted filesystem, updated
  every 2 s and toned by load. — demonstrated by `[VC-4]`, `[VC-5]`
- `[SO-5]` A filesystem that stops answering shows as unavailable while the rest of the panel
  keeps updating, and a slow one shows its sizes in every open tab. — demonstrated by `[VC-6]`
- `[SO-6]` Library shows movie, series and episode counts, and Recently added shows the newest
  titles. — demonstrated by `[VC-7]`

## Contracts

### [CT-1] System service

Kind: api · Anchor: `proto/armadarr/v1/system.proto#SystemService`, `app/backend/internal/services/system/service.go#WatchSystemStatus`

```proto
// proto/armadarr/v1/system.proto
service SystemService {
  rpc WatchSystemStatus(WatchSystemStatusRequest) returns (stream WatchSystemStatusResponse);
}

message WatchSystemStatusRequest {}

message WatchSystemStatusResponse {
  SystemStatus status = 1;
}

message SystemStatus {
  optional double cpu_usage = 1; // 0..1 over the preceding interval, unset when unknown
  int32 cpu_cores = 2; // 0 when unknown
  int64 memory_used_bytes = 3; // MemTotal - MemAvailable, 0 when unknown
  int64 memory_total_bytes = 4; // 0 when unknown
  repeated Filesystem filesystems = 5; // by mount point
}

message Filesystem {
  string mount_point = 1;
  string fs_type = 2;
  bool unavailable = 3; // probe failed, timed out or returned unusable sizes; byte counts are 0
  int64 size_bytes = 4; // f_blocks * f_frsize
  int64 used_bytes = 5; // (f_blocks - f_bfree) * f_frsize
  int64 available_bytes = 6; // f_bavail * f_frsize
}
```

On open, the stream reads the CPU counters, then samples every 2 s and sends each status once its
filesystems answer or reach their 1 s deadline (`[KD-8]`). Each status carries CPU busy time over
the preceding interval, so the first arrives 2 to 3 s after open. Used percentage is
`used / (used + available)`, as `df` computes it. `SystemService` stays out of `publicServices`
because it names mount points (`docs/authentication.spec.md` `[CT-1]`).
`TestSurfacesMountSelectedServices` gains its procedure to keep it there.

### [CT-2] Host sampling

Kind: boundary · Anchor: `app/backend/internal/core/system/monitor.go#Sample`

```go
// app/backend/internal/core/system
type Monitor struct{ /* procfs root, statfs func, in-flight set */ }

func New(procRoot string, statfs func(path string) (Usage, error)) *Monitor

// Sample returns the status since prev and the counters for the next call.
func (m *Monitor) Sample(ctx context.Context, prev CPUCounters) (Status, CPUCounters)
```

- CPU: from the aggregate `cpu` line of `/proc/stat`, total sums `user` through `steal`, and busy
  is total minus `idle` and `iowait`. `guest` and `guest_nice` stay out because `user` and `nice`
  already count them. Cores count the `cpuN` lines.
- Filesystems: from `/proc/self/mountinfo`, unescape the octal escapes in mount points (`\040` is a
  space). Drop a mount that another mount covers at the same mount point, and every mount beneath
  a dropped one. Then drop the types `autofs`, `bpf`, `cgroup`, `cgroup2`,
  `configfs`, `debugfs`, `devpts`, `devtmpfs`, `efivarfs`, `fusectl`, `hugetlbfs`, `mqueue`,
  `nsfs`, `proc`, `pstore`, `ramfs`, `rpc_pipefs`, `securityfs`, `squashfs`, `sysfs`, `tmpfs`,
  `tracefs` and `binfmt_misc`. Keep one entry per `major:minor`, at its shortest mount point. Drop
  a filesystem that reports zero blocks.
- The in-flight set is process-wide and keyed by mount point, so concurrent streams share calls.

```mermaid
flowchart LR
    M["mount kept"] --> F{"statfs in flight?"}
    F -- "no" --> S["start statfs"]
    S --> W["wait, 1 s deadline"]
    F -- "yes" --> W
    W -- "answers" --> R["sizes"]
    W -- "error or deadline" --> U["unavailable"]
```

### [CT-3] Download speed history

Kind: event · Anchor: `proto/armadarr/v1/download_clients.proto#SpeedSampled`, `app/backend/internal/core/downloadclients/queue_events.go#Subscribe`

```proto
// proto/armadarr/v1/download_clients.proto
message QueueSnapshot {
  repeated ClientQueue queues = 1;
  repeated int64 speed_history = 2; // bytes per second, oldest first, at most 60
}

message SpeedSampled {
  int64 bytes_per_second = 1;
}

message WatchQueueResponse {
  oneof event {
    // existing events 1–5
    SpeedSampled speed_sampled = 6;
  }
}
```

`Queue` records a total every 2 s on its own ticker, independent of each poller's backoff. A
client that is not connected contributes nothing. History starts empty at process start.
`Queue.Subscribe` returns the history with the snapshot, under the lock that publishes
`SpeedSampled`, so a subscriber neither misses nor repeats a total.

### [CT-4] Library overview

Kind: api · Anchor: `proto/armadarr/v1/library.proto#GetLibraryOverview`, `app/backend/internal/services/library/service.go#GetLibraryOverview`

```proto
// proto/armadarr/v1/library.proto
rpc GetLibraryOverview(GetLibraryOverviewRequest) returns (GetLibraryOverviewResponse) {
  option idempotency_level = NO_SIDE_EFFECTS;
}

message GetLibraryOverviewRequest {}

message GetLibraryOverviewResponse {
  int32 movie_count = 1; // movies in the catalog
  int32 series_count = 2; // series in the catalog
  int32 episode_count = 3; // episodes with a file
  repeated RecentTitle recently_added = 4; // newest added_at first, at most 12
}

message RecentTitle {
  LibraryMediaKind kind = 1;
  int32 id = 2;
  int32 tmdb_id = 3;
  string title = 4;
  int32 year = 5;
  string poster_path = 6;
  google.protobuf.Timestamp added_at = 7;
}
```

`added_at` is the catalog row's `added_at` (`docs/database_schema.spec.md`, `movies` and
`series`). A card opens the same title page the library grids open.

### [CT-5] Page data

Kind: boundary · Anchor: `app/frontend/src/routes/+page.svelte`, `app/frontend/src/features/home/home.svelte`

| Section        | Source                                                                                                                                       | Refresh |
| -------------- | -------------------------------------------------------------------------------------------------------------------------------------------- | ------- |
| Issue rows     | `ListIssues`, without dismissed issues, newest `first_seen_at` first                                                                         | on load |
| Download rows  | `WatchQueue` items with status failed or stalled                                                                                             | live    |
| Requests row   | `RequestAdminService.ListRequests`, pending only: count, the 3 oldest titles, the oldest's `requested_at` age                                | on load |
| Downloads      | `WatchQueue`: total speed as the last `speed_history` entry, chart (`[CT-3]`), the 4 newest `added_at` downloading, checking or queued items | live    |
| Server         | `WatchSystemStatus` (`[CT-1]`)                                                                                                               | 2 s     |
| Library, shelf | `GetLibraryOverview` (`[CT-4]`)                                                                                                              | on load |

The Downloads count and progress list use connected clients only. Needs you retains failed and
stalled items from the last known queue of an unreachable client. The lede counts open issues
plus the failed, stalled and requests rows. Before the first status, the Server panel shows
skeletons. An unknown CPU or memory value shows "—". While Home is open, a disconnected
system-status stream retries with capped backoff and resumes on the next status.

## Acceptance

- `[VC-1]` A client story renders `/` on the private surface at 1440 px and at 390 px: the heading
  is "Home", the Home navigation link has `aria-current="page"`, the tab bar shows Home, Movies,
  Series, Downloads and More, and the page has the regions Needs you, Downloads, Server, Library
  and Recently added. — demonstrates `[SO-1]`
- `[VC-2]` A client story with 5 open issues and 1 dismissed one, a failed download "Holdovers", a
  stalled download "Shogun" and 4 pending requests whose oldest is 2 days old shows, in order, the 3
  newest open issues, "2 more issues" linking to `/issues`, a Holdovers row and a Shogun row
  linking to `/downloads`, and "4 requests to approve" ending in "The oldest is 2 d old." linking
  to `/requests`. The dismissed issue is absent and the lede ends in "8 things to look at". With
  no data the list reads "Nothing needs you right now." and the lede ends in "all clear". —
  demonstrates `[SO-2]`
- `[VC-3]` Under `testing/synctest`, a queue has client A connected at 3 MB/s, client B connected
  at 2 MB/s, and client C unreachable with a last known 9 MB/s. After three ticks, a new
  subscriber's snapshot has `speed_history` `[5000000, 5000000, 5000000]` and its first event is
  the fourth total, and an existing subscriber has received three `SpeedSampled` of 5000000. After
  61 ticks the history holds 60 entries. — demonstrates `[SO-3]`
- `[VC-4]` `Monitor` over a fixture procfs root: two `/proc/stat` readings 100 jiffies apart in
  `user` through `steal`, 25 of them busy, plus 10 `guest` jiffies that `user` already counts, give
  `cpu_usage` 0.25 and the fixture's 4 cores. `meminfo` with `MemTotal` 16 GiB, `MemFree` 1 GiB
  and `MemAvailable` 10 GiB gives 6 GiB used. A `mountinfo` with ext4 `/` and `/nix/store` on
  259:1, tmpfs `/run`, proc `/proc`, nfs4 `/mnt/media` on 0:52, ext4 `/mnt/my\040disk` on 259:3, a
  squashfs snap, and ext4 `/home` on 259:2 covered by a tmpfs at `/home` with ext4 `/home/media`
  on 259:4 beneath it lists exactly `/`, `/mnt/media` and `/mnt/my disk`, with the stub `statfs`'s
  sizes. — demonstrates `[SO-4]`
- `[VC-5]` A client story of the Server panel with filesystems at 50 %, 92 % and 96 % used shows
  their bars in the success, warning and failure tones, the 92 % and 96 % free-space text in their
  tone, and "—" for CPU when `cpu_usage` is unset. — demonstrates `[SO-4]`
- `[VC-6]` Under `testing/synctest`, the stub `statfs` blocks on `/mnt/media`. The first status
  arrives 3 s after open with `/mnt/media` unavailable and `/` sized. Two later statuses, one from a
  second stream, do not call `statfs` on `/mnt/media` again. Once the call returns, the next status
  sizes it. When the stub instead answers `/mnt/media` after 300 ms, two streams sampling on the
  same tick both size it from one call. — demonstrates `[SO-5]`
- `[VC-7]` `GetLibraryOverview` over a test database with movies M1 and M2, series S1 added after
  both, 3 episodes with a file and 2 without returns counts 2, 1 and 3, and `recently_added` S1,
  M2, M1. With 13 titles it returns the newest 12. — demonstrates `[SO-6]`

## Caveats

- `[C-1]` Metrics come from Linux only (`[KD-6]`). Under `just dev` on macOS, the Server panel
  shows "—" and no filesystem.
- `[C-2]` The panel shows the service's mount namespace. `ProtectHome=true` in `flake.nix` covers
  `/home`, `/root` and `/run/user`, so filesystems mounted there do not appear (`[CT-2]`).
- `[C-3]` ZFS datasets have distinct device numbers, so each appears as its own row and repeats
  the pool's free space.
- `[C-4]` A `statfs` blocked in the kernel keeps its goroutine until the mount answers: at most one
  per mount point. While it hangs, each status waits the 1 s deadline (`[KD-8]`).
- `[C-5]` The rename changes text that shipped criteria assert. When Home ships, update
  `docs/styling.spec.md` `[VC-2.1]`, `[VC-4.1]`, `docs/authentication.spec.md` `[C-9]`,
  `docs/requests.spec.md` `[KD-11]` and `[C-4]`, the `nav_today` and `nav_go_to_today` messages,
  and the tests that assert "Today".
- `[C-6]` The Missing subtitles row (`[KD-12]`) waits for the subtitles job. Until then no source
  reports missing subtitles.
- `[C-7]` `TestMemoryBudget` (`just memory`, `docs/project_foundation.spec.md` `[CT-10]`) owns the
  idle memory budget and must still pass with the always-on speed history. It opens a queue stream but no system-status stream, so
  it does not measure the cost of a system-status subscriber.
