---
title: "Performance budget"
description: The rules every new control plane feature follows so idle cost stays flat as features grow.
"og:url": "https://docs.levelrail.com/performance-budget"
---

The control plane is meant to stay small on a 2 vCPU, 8 GB box. Measured: about 288 MiB idle RSS (v2.1.5, 2 vCPU 8 GB, 10 minutes after a restart, mesh on, see [Performance](/performance)). A v2.1.4 pre-release build read 348 MiB on 2026-12-28. The earlier 2 vCPU run of 2026-10-19 read about 200 MB RSS (peak 253 MB), 273 goroutines, 11 threads, 1.5 percent CPU. These rules keep that number from creeping up. Read them before adding a subsystem.

## Rules

1. **Lazy start.** A background loop starts only when its feature is enabled or has work. A disabled experimental feature must not start a goroutine, open a file or allocate a cache.
2. **One loop primitive.** Periodic work goes through `footprint.Every` (jittered first tick, one recorded entry per loop) or registers with `footprint.Track` and calls `Observe` per run. Do not add a bare `time.NewTicker` loop. Every loop appears on the Control plane health page with its interval, last run and cost.
3. **Context and shutdown.** Every loop takes a context and returns when it ends.
4. **Bounded memory.** Every cache has a size or age cap. Large data (search index, exports, archives) lives in SQLite or on disk, never only in RAM. Plugin panel responses and marketplace indexes are capped and expire.
5. **No per-request fan-out.** A request must not start work proportional to the number of apps, nodes or plugins. Aggregate in one query or read a cached snapshot.
6. **Paginate lists.** List endpoints take `limit` and `offset` with a hard cap of 500. Array responses set `X-Total-Count`; struct-shaped responses (orphans, storage orphans, sleep fleet and sleep overview) keep their fields and add a `page` block (`total`, `limit`, `offset`, `next_offset` until the last page) once `limit` or `offset` is sent. Paged routes show `limit` and `offset` in the OpenAPI document, and routes that honor `Idempotency-Key` list that header. UI lists over 50 rows are virtualized.
7. **Bounded streams.** Long lived streams use `startLiveSSE` so they count against `APP_MAX_LIVE_STREAMS`.
8. **MCP toolset budget.** New MCP tools must fit the per-toolset token budget in `internal/mcptools/budget_test.go`. Budgets are lowered, not raised.
9. **Retention.** New stored telemetry has a retention default and is pruned. The metrics database is capped at 1 GiB and pruned hourly.

## Memory limit

At boot the control plane sets a soft Go memory limit of 80 percent of the container (cgroup) or host memory, so the garbage collector works harder before the kernel OOM killer acts. Override the share with `APP_GOMEMLIMIT_PERCENT` (0 disables it), or set `GOMEMLIMIT` yourself, which always wins. Limits under 128 MB are ignored. `GOGC` stays at the Go default (100); set `GOGC` in the environment to trade memory for CPU.

## Shutdown

On SIGTERM the control plane first ends every live SSE stream (clients reconnect on their own), lets a running reconcile pass and any detached queued deploys finish for up to `APP_SHUTDOWN_DRAIN` (default 20s), stops starting new queued deploys, then waits up to 10 seconds for ordinary requests. A pass still running at the limit is cancelled and converges on the next boot, since reconcile is level-triggered. Keep systemd `TimeoutStopSec` above the drain.

## Guard

`go test ./cmd/levelrail -run TestFootprint` boots the real control plane (`run()` on a temp data dir, ephemeral ports, no Docker daemon needed) twice, with every experimental feature off and then on, settles 20 seconds, idles 60 seconds each (`APP_FOOTPRINT_IDLE_SECONDS`) and compares goroutines and RSS with `cmd/levelrail/testdata/footprint_baseline.json`. It fails when goroutines exceed the ratchet by more than 5 or RSS grows more than 15 percent. It is skipped under `-short` and runs in the nightly lane. After an intended change, re-record with `FOOTPRINT_RECORD=1` and say why in the commit. Baselines are per OS (`linux` and `darwin` are recorded); on a new OS the first run logs that it has none until recorded.

Because the harness runs the whole boot path, a new background loop shows up in its loop count and goroutine total. It does not exercise container work (no Docker), so use the health page of a real instance for the cost of a live reconcile.

## Page request budget

Each main dashboard page has a ceiling for API requests, response bytes and server time on a cold load. The fleet, the request list per page and every ceiling live in `cmd/levelrail/testdata/page_budget.json` (`APP_PAGE_BUDGET_FILE` points the test at another file).

Measured 2026-12-05 on an Apple Silicon laptop under heavy parallel load, with 20 apps, 6 databases, 3 nodes and 160 deploys, Docker unreachable:

| Page | Requests (ceiling) | Response KB (ceiling) | Server ms (ceiling) | Largest response |
|---|---|---|---|---|
| Home `/` | 5 (8) | 175 (260) | 53 (1000) | `home/bundle`, 97 KB |
| Apps list `/apps` | 13 (17) | 123 (150) | 53 (800) | `shell/live`, 83 KB |
| App overview `/apps/{name}/overview` | 13 (16) | 123 (150) | 385 (1500) | `shell/live`, 44 KB |
| App deploys `/apps/{name}/deploys` | 26 (28) | 101 (120) | 54 (500) | `shell/live`, 83 KB |
| App logs `/apps/{name}/logs` | 24 (28) | 100 (120) | 51 (500) | `shell/live`, 83 KB |
| Databases `/databases` | 8 (12) | 91 (110) | 45 (500) | `shell/live`, 83 KB |
| Nodes `/nodes` | 15 (19) | 94 (120) | 50 (500) | `shell/live`, 83 KB |

- Requests are every `/api/` call, event streams included, that the built dashboard sends in the first 4.5 seconds (`settle_ms`) of a cold load in headless Chromium.
- Response size is the decoded body, before gzip. Server time is the sum of the page's requests replayed one at a time over loopback, median of 3 rounds. Streams count as requests only.
- `go test ./cmd/levelrail -run TestPageRequestBudget` seeds the fleet, boots the real control plane and replays the recorded lists. It fails on a ceiling, or when a request no longer answers with the recorded status. `APP_PAGE_BUDGET_TIME_FACTOR` (for example `2`) is the knob for slow CI, `-race` and loaded laptops: it scales the time ceilings only. Do not edit the recorded ceilings to make a slow runner pass.
- The Go test cannot see a query newly added to the web app. After changing what a page fetches, run `PERF_PAGE_BUDGET=1 scripts/perf-measure.sh` (needs Python 3 with playwright; not part of CI): it fails on an unlisted request or too many of them. Add `PAGE_BUDGET_WRITE=1` to re-record the lists, then adjust ceilings by hand and say why in the commit.

### Idle tabs

A tab left alone for 60 seconds with a healthy change stream sends fewer requests than before: home 81 to 57, apps list 65 to 40, app overview 140 to 104 (seeded budget fleet, headless Chromium, `PERF_IDLE_SECONDS=60 PERF_IDLE_ONLY="home,apps list,app overview"` with the page budget run; ceilings are `idle_requests` in the fixture). Lists on a topic the stream covers (apps, nodes, deploys, builds, pipelines, backups, inbox, certificates) poll only as a fallback, every `dashboard.stream_fallback_seconds` (default 120), and only when the stream tells this caller it nudges that topic; a caller limited to some apps keeps normal polling for topics it is not nudged on. When the stream drops the lists poll at their normal pace again and every list reads once on reconnect. After `dashboard.idle_pause_seconds` (default 600, 0 to keep polling, for a wall display) without input a tab stops interval polling and catches up on the next input; the stream stays open. `events.changes_settle` (250ms) groups a burst of writes into one nudge, `events.changes_min_gap` (1s) spaces nudges of one topic, and the dashboard refetches a topic at most once per second. Alert history (inbox topic) and the deploy lists on the app actions card and the project wall are covered too. Lists that show crashes, health or node heartbeat (apps list and summary, attention failing apps and nodes, fleet tiles) keep their normal pace because those states never publish. Lists that are not on the stream (docker health, emergency lock (also polls while the tab is idle), doctor, system status, silences, domain checks, metrics) still poll.

Every page shares three shell requests: `GET /api/v1/shell` before first paint, the `GET /api/v1/shell/live` bundle of background reads after it (each entry replayed as the caller with its own gates; the dashboard serves those exact URLs from it once, within `VITE_SHELL_LIVE_WINDOW_MS`), and the change stream. Entry timeout (at most 3.5s, under the dashboard's 4s wait), size and the skip after a timeout come from `shell.live_section_timeout`, `shell.live_max_entry_bytes` and `shell.live_slow_skip`; an entry that timed out is left out of the bundle for that long so a slow read is not started twice. Home and the app overview add one page bundle each, `GET /api/v1/home/bundle` and `GET /api/v1/apps/{name}/bundle`, built the same way (fixed server side lists, each entry gated as the caller, served once from the dashboard's fetch wrapper, same three settings). At most `shell.live_bundle_concurrency` (default 8) entries of one bundle call run at once and `shell.live_total_concurrency` (default 32) across all callers; entries not started within the dashboard's wait are left out and fetched on their own. An entry larger than `shell.live_max_entry_bytes` is cut off while it is read, not buffered whole. Reads with a time range, streams and calls that need an id from another answer stay separate. The app overview still takes the most server time.

Deploy history is read in pages (`deploy.history_page_size`, 25 by default, 200 at most) from the `(service_name, started_at, id)` index without the config snapshot. With 500 attempts the list reads and decorates 26 rows, and the status and timeline routes read one row and one bounded window, never the whole history (`TestDeployHistoryReadsStayBounded`).

`BenchmarkDashboardHomeLoad` in `internal/api` still times the home page's fleet queries at 200 and 1000 apps, and [Dashboard at scale](/performance) covers browser timings at 1000 apps.

## Loops and caches in practice

- Sweeps, schedulers and retention loops use `footprint.Every` or `footprint.Track`; the reconcile pass itself is one `reconcile pass` entry. The archive sweeper holds no timer while the archive policy is off and wakes when the policy is saved. The deploy URL syncer does one cleanup pass and exits when `APP_DEPLOY_URL_KEEP` is 0.
- Caps in force: search ranks at most 500 candidates per query; the IAM parse cache holds 2048 documents and 4 MiB and never stores a document over 64 KiB; an account export is refused above 32 MiB and at most 64 export jobs are held in memory; marketplace indexes are limited to 1 MiB; plugin panel responses are limited by `MaxPanelBytes`.
- MCP: `list_apps`, `list_deployments`, `list_deploy_attempts` and `list_audit_log` accept `fields` (comma separated keys kept per item) so an agent can ask for names and statuses only. No toolset may exceed 4000 estimated tokens (`deploys` is 3.9k after canary, import and schedule tools moved to their own toolsets).
