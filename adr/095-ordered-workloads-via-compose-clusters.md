# ADR 095: Ordered workloads through compose clusters, sequential rollout first

Status: Accepted (2026-12-08)

Builds on ADR 071 and ADR 089 (replica spread) and the compose app support
in `internal/compose`. Does not supersede either.

## Context

Some services need stable member names and one member changed at a time:
clustered databases, Raft based stores, brokers with their own replication.
Two members restarting together can lose quorum.

What the code does today (`release/v1.6.3`):

- `internal/spec/workload.go` accepts `workload: ordered` with an `ordered`
  block (`replicas`, `start: sequential|parallel`, `partition`). It validates
  the block, refuses `domains`, compose and static builds and a non zero
  `rollout.max_surge`, and caps the name at 55 characters. Its own comment
  says "ordered is reserved and behaves like replicated".
- `internal/deploy/translate.go` only carries `per-node` into the stored
  service. An ordered service is stored as replicated with
  `svc.EffectiveReplicas()`, so `ordered.replicas`, `start` and `partition`
  are dropped. A spec that says `ordered.replicas: 3` and no top level
  `replicas` runs the default replica count. The spec says more than the
  platform does.
- No code outside `internal/spec` reads `WorkloadOrdered`.
- A compose app already gives each service its own name, its own named
  volumes, a node pin (`x-levelrail-node`, a node name or a label selector,
  `internal/compose/node_ref.go`) and start order through `depends_on` with
  `service_healthy` (`internal/reconcile/application/depends_on.go`, with a
  live `compose.depends_on_timeout`).
- `depends_on` gates when a dependent service's containers may start. It does
  not serialize updates: each service of an app reconciles on its own, and
  during a blue green update a dependency usually stays Ready, so the gate
  does not hold its siblings. This is from reading the reconciler, not from a
  test.

## Decision

Compose clusters cover the need for fixed size clusters, which is the common
case (three or five members, sized once). Write `db-0`, `db-1`, `db-2` as
three compose services, each with its own volume and node pin. Stable names,
stable volumes, stable placement and start order already work.

The one missing piece is one at a time updates. The smallest first slice is
an app level sequential rollout for compose apps, plus making the reserved
kind honest:

1. `workload: ordered` is refused by spec validation with a message that
   points to the compose cluster pattern in `docs/compose-apps.md`. Stored
   services are not touched: they were stored as replicated, so nothing that
   runs today changes. Only the next deploy of a spec that says `ordered`
   fails, with a clear fix. The `Ordered` type and constants stay reserved.
2. A compose top level extension `x-levelrail-rollout: sequential`. When a
   deploy changes more than one service of the app, the reconciler updates
   them one at a time: in `depends_on` order, then by service name. Member N
   starts only when member N minus 1 runs the new revision and its Ready
   condition is True. Services without changes are skipped.
3. If a member does not become Ready within the wait limit, the rollout
   stops, the remaining members keep their old revision, and the app shows a
   condition naming the member. It never continues past a failed member;
   the operator retries or rolls back.

A real `ordered` kind (one service, generated `name-0..N` members, per index
volumes, scale by count, `partition` canary) waits until users ask for
elastic member counts. It needs per index volume naming, scale down order and
per member DNS, which is far more than this slice.

## Alternatives rejected

- **Build the ordered kind now.** Largest option, and the fixed size case it
  serves first is already expressible. Revisit with real demand for scaling
  member count.
- **Keep `ordered` accepted and silently replicated.** The spec claims
  behavior the platform does not have; a user can lose quorum while
  believing updates are ordered.
- **Make `ordered` an alias for sequential rollout of a replicated service.**
  Replicas share one volume definition and are not individually addressable,
  so stable member identity would still be missing.
- **Per service `x-levelrail-update-after` links.** More flexible but easy to
  get into cycles and harder to read than one app level switch. Can be added
  later on top of the same gate.
- **Use `depends_on` chains for update order.** It only orders creation and
  would change start semantics for every app that already uses it.

## Security

- No new privileges, capabilities, network paths or secrets. The gate only
  delays work the reconciler would do anyway.
- The extension is parsed like other `x-levelrail-*` keys and validated to
  one known value; unknown values are refused, not ignored.
- A stuck rollout cannot be used to keep an old, vulnerable revision forever
  without notice: the stopped condition is visible on the app and in deploy
  history.

## Failure modes

| Failure | Effect | Handling |
| --- | --- | --- |
| Member never Ready | Rollout stops at that member | App condition names it; retry or roll back |
| Member's node offline during rollout | That member cannot update | Rollout waits up to the limit, then stops as above; never skips |
| Control plane restart mid rollout | Gate state must survive | Progress is derived from each service's running revision and Ready condition, not held in memory |
| Second deploy during a sequential rollout | Two revisions in flight | The newest desired state wins (stale deploy guard, `internal/deploy/order.go`); the new rollout starts from the first member again |
| Spec with `workload: ordered` | Deploy refused | Message links the compose pattern |

## What cannot be verified locally

- Members on different nodes resolving each other by service name over the
  mesh, and staying reachable while a peer is replaced.
- A member's node going away and coming back with the same volume and name.
- Rollout timing with real image pulls on separate nodes.
- Whether the Ready condition of a member reflects the clustered service's
  own health (that depends on the user's healthcheck, which the docs must
  say).

## Testing plan

1. Unit: validation refuses `workload: ordered` with the new message; compose
   parse accepts `sequential` and refuses other values; the gate orders
   members by `depends_on` then name, waits on revision plus Ready, stops on
   timeout, survives a controller restart (fake condition reader and clock).
2. Single host: a three member compose cluster of a Raft based store with a
   real healthcheck, change the image tag, assert members restart one at a
   time and quorum holds (client writes keep succeeding).
3. Multi host: three nodes, one member pinned per node, same update, then
   stop one node mid rollout and confirm the rollout stops at that member and
   resumes after the node returns and a retry.

## Slices

Thresholds are env seeded defaults that the runtime settings API can change
live. Rough sizes include tests.

| Slice | Files | Size | Env |
| --- | --- | --- | --- |
| 1. Refuse `workload: ordered`, update the comment and docs | `internal/spec/workload.go`, its test, `docs/compose-apps.md` | ~80 | none |
| 2. Parse `x-levelrail-rollout`, carry it to the stored app | `internal/compose/compose.go`, `internal/compose/yaml.go`, `internal/deploy/translate.go`, one migration in `internal/store/migrations`, store scan | ~250 | none |
| 3. Sequential rollout gate in the application reconciler | `internal/reconcile/application/sequential_rollout.go` (new), wiring in `internal/reconcile/application/controller.go`, `cmd/levelrail` option wiring | ~450 | `APP_SEQUENTIAL_ROLLOUT_MEMBER_TIMEOUT` (default 10m) |
| 4. App condition, dashboard badge, docs for the compose cluster pattern | `internal/api` app status, `web/src/...` app status badge, i18n, `docs/compose-apps.md` | ~250 | none |

Slice 3 must confirm the reconciler can see which revision a service runs;
if it cannot, that read is added in slice 3 and the size grows. Slices 2 and
3 touch the stored service shape and run in order, not in parallel.

## Consequences

- Fixed size clustered services get a documented, supported path with one
  at a time updates, without a new scheduler.
- Specs that set `workload: ordered` stop deploying until rewritten, which is
  the honest outcome since the field never did what it said.
- Elastic member count stays unsupported.

## Open questions

1. Owner: refusing `workload: ordered` breaks the next deploy of any spec
   that uses it. There is no telemetry on how many do. Refuse now (this ADR),
   or warn for one release first?
2. Should `sequential` also apply to the first deploy, so a new cluster
   starts one member at a time without `depends_on` chains? Default here: no,
   first deploy keeps today's `depends_on` behavior.
