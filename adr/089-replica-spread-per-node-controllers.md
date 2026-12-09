# ADR 089: Replica spread through per-node controllers

Status: Accepted. The four gaps shipped on release/v1.6.0 (store backed cleanup set, spread before home transport, one rollout record, capability filter), plus the cross-node cutover gate for blue-green and rolling (unit tested only). `placement.replica_spread` stays experimental and default off until a real multi-node run.

## Context

ADR 071 proposed spreading one stateless app's replicas over several nodes. Part of it shipped in 1.5.14 and 1.5.15 behind the runtime setting `placement.replica_spread` (bool, default off, seeded by `APP_PLACEMENT_REPLICA_SPREAD`). The built version differs from ADR 071 in a few places, and a few gaps keep it experimental. This ADR records the built shape as the decision and orders the remaining work.

What exists in the code today (read on `release/v1.5.17`):

- **Store.** `desired_services.replica_nodes` (migration `3352_replica_nodes.sql`, JSON array, default `[]`), exposed as `DesiredService.ReplicaNodes`. Index `i` is the node of replica `i`. Empty means every replica on `NodeID`. `UpdateServiceReplicaNodes` writes it in a transaction.
- **Planner.** `internal/api/replica_spread.go`: `PlanReplicaSpread` returns a node per replica or a refusal. It reads the live setting, refuses apps with volumes or bind mounts, local-only grants or a loopback bind address, applies the node selector, placement rules and policy, and calls `placement.PlanReplicas` with the current assignment so running replicas stay put. Fewer than two distinct nodes is a refusal.
- **Per-node controllers.** `cmd/levelrail/boot_source.go` `appControllersFor` sends a service to `spreadControllerFor` (`cmd/levelrail/boot_spread.go`) when `spreadWanted` is true: it already has `ReplicaNodes`, it has nodes waiting for cleanup, or the setting is on and replicas exceed one. Otherwise it builds the plain single-node controller.
- **Wrapper.** `internal/reconcile/application/spread_controller.go` `SpreadController` groups the plan by node and builds one sub controller per node through `SpreadDeps.Build`, passing `WithReplicaIndexes` so container names keep the global index. A node with no transport gets the node offline controller for its share only.
- **Merged status.** `aggregateSpread` folds the per-node results into one `Ready` condition under the plain application controller name, so status readers, the dashboard and the CLI need no change. Ready only when every node is ready; the first not ready node is named in the message.
- **Commit after proof.** `ReplicaNodes` is committed only after every node reports ready. Then ingress may route to the new nodes, finishers run, stale nodes are cleaned, and the post-deploy hook runs once.
- **One deploy metric.** A `deployCapture` recorder replaces each sub's deploy recorder, and the wrapper writes one deploy record per pass that deployed anywhere.
- **Fence per node.** Every sub is a normal application controller built from `appOptionsFor`, which includes `WithFence`. Each sub stamps its pass with `agent.FenceCtx` and the service's current placement token, so every node's agent sees the token on destructive calls. Agents keep the highest token per target, so one service token shared over several agents is correct.
- **Ingress pool.** `internal/reconcile/ingress/loadbalancer.go` resolves the node of each replica from `ReplicaNodes` and builds a health gated upstream pool that includes replicas on other nodes.
- **Cleanup tracking.** The store table `spread_cleanup_nodes` (read once per pass into `spreadCleanup` in `boot_spread.go`) replaced the earlier in-memory set of (service, node) pairs. `Track` stores a node a pass deploys to before it is committed; `Untrack` drops it after the commit; an unreachable or failed cleanup target is kept and retried after the retry wait; `Pending` feeds those nodes back into the stale list.
- **Tests.** `internal/reconcile/application/spread_controller_test.go` already holds `TestSpreadControllersSplitReplicasByNode`, `TestSpreadStatusAggregatesAcrossNodes`, `TestSpreadEmptyReplicaNodesUnchanged` and `TestSpreadFenceCarriedPerNode`, plus move, cleanup, hook and reshuffle cases. `spread_wiring_test.go` and `cmd/levelrail/boot_spread_test.go` cover node loss, delete and the boot wiring.

Gaps found while reading the code:

1. **Restart leak.** The cleanup set lives in memory. If the control plane restarts while a node that holds an uncommitted or stale replica is down, the set is lost. When that node comes back, nothing lists it as stale, so its replica keeps running until the app is redeployed. `docs/runtime-settings.md` already states this limit.
2. **Home node offline blocks the whole service.** `appControllersFor` resolves the transport of `svc.NodeID` before it checks `spreadWanted`. When the home node is down the service gets only the node offline controller, so replicas on healthy nodes are not reconciled and the planner never replaces the lost node. The wrapper handles a lost non-home node correctly; the boot order skips it for the home node.
3. **Rollout state is written per node.** `WithRolloutRecorder` comes from `appOptionsFor`, so each sub stamps rollout state on the same deploy history row. Two nodes in different phases can overwrite each other (for example one `serving`, one still rolling). The deploy metric is already single; the rollout state is not.
4. **Capability is not part of the plan.** The planner does not check that a candidate node's agent can serve a spread share. With `agent.fence_required` on, a node whose agent lacks `CapFenceToken` fails every pass, the aggregate stays not ready, and the plan keeps choosing it.

## Decision

Keep the built shape: one `SpreadController` per spread service, one sub controller per node, merged status, commit after proof, one service fence token stamped by every sub. Close the four gaps before `placement.replica_spread` can leave experimental. The setting stays default off.

1. **Persist the cleanup set.** Replace the in-memory map with a store-backed set, written through on `Track`, `Untrack` and an unreachable cleanup, read by `Pending`. A small table `spread_cleanup_nodes (service_name, node_id, added_at)` with primary key `(service_name, node_id)` and a cascade on service delete. `Track` must commit before the sub deploys, so a crash after the deploy still leaves the row. The table is written only for nodes outside the committed placement, so the write rate is a few rows per rollout, not per pass.
2. **Spread before home transport.** In `appControllersFor`, evaluate `spreadWanted` before resolving the home node transport. A spread service always gets the wrapper; the wrapper's `Build` already returns the offline sub for an unreachable node. The planner then sees the home node as ineligible and moves its share. `NodeID` stays the anchor and is not rewritten by this change; only `ReplicaNodes` changes.
3. **One rollout record (built).** The wrapper owns rollout state the same way it owns the deploy metric: subs get a capturing rollout recorder, and the wrapper writes one state per pass, `serving` only when every node serves the release, a failure with the first failing node named otherwise.
4. **Capability filter.** The planner drops candidates whose agent cannot serve a share: no live transport, or no `CapFenceToken` while `agent.fence_required` is on. The refusal reason names the dropped nodes, so `apps get` explains why an app did not spread.

Settings, all runtime settings that apply live (env only seeds the default):

| Key | Kind | Default | Env seed | Meaning |
| --- | --- | --- | --- | --- |
| `placement.replica_spread` | bool | `false` | `APP_PLACEMENT_REPLICA_SPREAD` | Existing. Experimental, stays off by default. |
| `placement.replica_spread_cleanup_retry` | duration | `30s` | `APP_PLACEMENT_REPLICA_SPREAD_CLEANUP_RETRY` | Shortest wait before a cleanup of an unreachable node is retried, so a down node is not dialed every pass. |
| `placement.replica_spread_cleanup_max_age` | duration | `168h` | `APP_PLACEMENT_REPLICA_SPREAD_CLEANUP_MAX_AGE` | Age after which a cleanup row for a node that never returned is dropped and an event is raised instead. A removed node also clears its rows. |

Migrations: one forward-only migration adds `spread_cleanup_nodes`. No change to `desired_services`. On upgrade the table starts empty, which matches today's in-memory state after a restart.

## Alternatives rejected

- **Leave the cleanup set in memory and document it.** Already the state. A replica that keeps running outside the committed placement serves traffic only if ingress lists it (it does not), but it holds memory, a copy of the app's secrets and an old release. Not acceptable for a feature that is meant to leave experimental.
- **Derive cleanup from observed containers on reconnect.** On each agent reconnect, list containers labeled with the service and remove any replica index the committed placement does not put on that node. It needs no table and also catches containers the control plane never knew about. Rejected as the primary fix because it is a destructive sweep driven by labels on a node that just came back, which is exactly the window the fence token exists to guard, and it needs a new reconnect hook in the agent transport. It remains a candidate for a later doctor check that reports, not removes.
- **Store the cleanup list as a JSON column on `desired_services`.** Every write would rewrite the service row and race with the other service writers. A separate table with its own key does not.
- **One controller per node, no wrapper (ADR 071 item 3).** Each controller would write its own status and rollout under the same name, which is the problem gap 3 already shows on a smaller scale. The wrapper is the one place that sees every node.
- **A fence token per (service, node).** Needs a schema change and a protocol change, and buys nothing: agents already compare per target, and a placement change bumps the one service token for every node at once.

## Security

- More nodes hold the app's env and secrets while spread is on. The planner already refuses apps with local-only grants; that stays.
- Every destructive call from a sub carries the service fence token. The capability filter keeps nodes that cannot enforce it out of the plan when `agent.fence_required` is on, instead of failing them pass after pass.
- The cleanup table holds service and node ids only, no secrets.
- Cleanup runs only for nodes the store lists, never from container labels alone.

## Failure modes

- **Node offline (non-home).** The wrapper builds the offline sub for that node, the aggregate is not ready, the planner drops the node on the next pass, the new node is proven, `ReplicaNodes` is committed without the lost node, and a cleanup row is kept until the node returns. With the persisted set this survives a restart.
- **Home node offline.** Today the whole service is skipped (gap 2). After the fix it behaves like any other node, and `NodeID` stays as the anchor until a separate move changes it.
- **Agent lacks capability.** Before the fix: the node fails every pass and blocks the commit. After: the planner drops it with a refusal reason; if fewer than two nodes remain eligible the app stays on one node and says why.
- **Partial rollout.** One node becomes ready and another does not. Nothing is committed, ingress keeps the old placement, the kept replicas (`KeepReplicas`) keep serving on their old nodes, the hook stays owed, and the rollout state names the failing node. A release change mid spread keeps the old release replicas (covered by an existing test).
- **Scale down.** The planner drops the highest indexes. A node left without replicas becomes stale and is cleaned after the commit; if it is unreachable it gets a cleanup row.
- **Setting turned off.** Apps that already have `ReplicaNodes` keep going through the wrapper until their placement collapses back to one node, then the plain controller takes over.
- **Control plane restart mid rollout.** Uncommitted nodes are in the table (written before the deploy), so the next pass either commits them or cleans them.
- **Node removed for good.** Removing the node (API delete or provisioned destroy, both through the store) clears its cleanup rows; the max age drops rows for nodes that are gone without a removal, but never a node the service's current placement still names, and a deploy renews added_at.
- **Cleanup row cannot be stored.** The pass fails before any deploy to the node (`Track` returns an error), and a node the commit is about to drop is stored before the commit, so a crash between commit and cleanup cannot forget it.
- **Cleanup fails on a reachable node.** The row is kept (a failed attempt adds it when missing) and `attempted_at` is stamped, so the retry wait counts from the last attempt and `added_at` only drives max age.
- **App deleted while a node is down.** The row cascades away with the service, so a replica on that node is not cleaned up and must be removed by hand. Dropping the cascade would only leave rows no controller reads, so the limit is accepted for now.

- **Home node down after failover.** The wrapper does not turn the service not-ready for the unreachable home runtime: failover commits once the new nodes are proven and the service reads Ready. The home node is cleaned through the same retry wait as any other node (its row is written at the commit); only a home node still in the committed placement is cleaned immediately. A home node whose row is gone keeps the plain offline controller.
- **Node only named in `ReplicaNodes`.** Deleting it is refused (409 from the API, skipped by the never-connected expiry) while any service placement names it; stale nodes with no node row are not tracked or built.
- **Owed post-deploy hook.** The flag lives in shared state keyed by service so it outlives the per-pass controller rebuild, and it is consumed only after the commit succeeds.
- **Waiting cleanup rows.** The pass requeues at the earliest row's due time so event-driven mode does not wait for the full resync. Row removal always issues the DELETE.
- **Migrations.** 3366 stays as first shipped; 3367 adds `attempted_at`.

## What cannot be verified locally

- Real cross-node traffic over the mesh to a replica on another host, and the health gated pool dropping it when the host dies.
- Fence refusal on a real agent after a restart with a remembered token.
- The restart leak and its fix: needs a control plane restart while a real node is down, then the node returning.
- Timing of the planner's replan against the real offline detection window.

The single-host fakes in the application package cover the logic, not these.

## Testing plan

Already in the tree and kept as the base (they pass today, so they stay as guards, not as new failing tests): `TestSpreadControllersSplitReplicasByNode`, `TestSpreadStatusAggregatesAcrossNodes`, `TestSpreadEmptyReplicaNodesUnchanged`, `TestSpreadFenceCarriedPerNode`.

New tests, each written failing first in its slice:

- `TestSpreadCleanupSurvivesRestart` (cmd/levelrail): track a node, build a new cleanup set from the same store, `Pending` still lists it.
- `TestSpreadTrackCommitsBeforeDeploy` (cmd/levelrail): the store row exists when the sub's fake runtime sees the first create.
- `TestSpreadHomeNodeOfflineStillWrapped` (cmd/levelrail): home transport fails, the controller list holds a `SpreadController`, not only the offline controller.
- `TestSpreadRecordsOneRolloutState` (application): two nodes, one ready and one rolling, exactly one rollout write per pass and it is not `serving`.
- `TestSpreadPlanSkipsNodeWithoutFenceCap` (api): with `agent.fence_required` on, a node without `CapFenceToken` is not in the plan and the refusal names it.
- `TestSpreadCleanupRowExpires` (store): rows older than the max age are dropped by the sweep.

Real two-node proof on oci1 plus a second node, run only after the owner approves any spend for the second node:

1. Install the release build on oci1, join the second node, turn `placement.replica_spread` on.
2. Deploy a stateless app with 2 replicas, check `ReplicaNodes`, one container per node, and the ingress pool listing both.
3. Stop the agent on the second node, confirm the app stays ready on oci1 through ingress and the planner moves the share.
4. Restart the control plane while the second node is down, start the node again, confirm its stale replica is removed within one retry interval.
5. Stop the home node's agent instead and confirm the replica on the other node keeps being reconciled.
6. Scale to 1, confirm cleanup on the dropped node. Turn the setting off, confirm the app collapses to one node.
7. Destroy the second node if it was created for the proof, record the rows in the real-host ledger.

## Slices

Each slice is 10 to 15 minutes, one commit, one push, one targeted `go test -run` on the touched package. Slices 2, 3 and 4 touch the reconciler wiring and run in order, never in parallel.

1. **Store table and settings.** New migration `internal/store/migrations/NNNN_spread_cleanup_nodes.sql`, new `internal/store/spread_cleanup.go` (add, remove, list, sweep by age), `internal/store/spread_cleanup_test.go` with `TestSpreadCleanupRowExpires`. Register the two new keys in `internal/runtimesettings` (deploys registry file) and add rows to `docs/runtime-settings.md` and `docs/environment-variables.md`.
2. **Persisted cleanup set.** `cmd/levelrail/boot_spread.go` (store-backed `spreadCleanup`, retry interval from the setting), `cmd/levelrail/boot_spread_test.go` with `TestSpreadCleanupSurvivesRestart` and `TestSpreadTrackCommitsBeforeDeploy`. Update the limit sentence in `docs/runtime-settings.md`.
3. **Spread before home transport.** `cmd/levelrail/boot_source.go` (`appControllersFor` order only), `cmd/levelrail/boot_spread_test.go` with `TestSpreadHomeNodeOfflineStillWrapped`.
4. **One rollout record.** `internal/reconcile/application/spread_controller.go` (capturing rollout recorder in `SpreadDeps`), `cmd/levelrail/boot_spread.go` (pass the real recorder to the wrapper), `internal/reconcile/application/spread_controller_test.go` with `TestSpreadRecordsOneRolloutState`.
5. **Capability filter.** `internal/api/replica_spread.go`, `internal/api/replica_spread_test.go` with `TestSpreadPlanSkipsNodeWithoutFenceCap`. The refusal text already reaches `apps get` and the app page through the existing placement fields; confirm the CLI and dashboard show it, add an i18n key in `web/src/locales/en/*.json` only if a new string is needed.
6. **Node removal clears rows.** Node delete path in `internal/store` (cascade or explicit delete) plus one test, and the event raised by the age sweep.
7. **Real proof.** The two-node plan above, ledger rows only, no code.

Slice 4 as built: `WithSpreadCapture` (an explicit option, not a side effect of `WithDeployRecorder`) installs the wrapper's capture as the only rollout recorder of a sub, whatever option follows. The capture records the image of each write and bypasses the primary gate, so failures from non-primary nodes are kept, only from the sites where the plain controller fails a deploy (never a steady-state crash, quarantine, inspect blip or transient error). The wrapper writes once per pass for the image the service still wants: `serving` when all nodes are ready, the first captured failure, or the first captured non-serving state such as `mismatch`. It writes nothing for recoverable errors or while a pass is in progress, and skips the write when the desired state changed during the pass. Inspect failures are thresholded and healed on the aggregate result with the plain controller's tracker and the same runtime setting.

## Cross-node cutover gate (built, unit tested only)

A spread sub that runs blue-green or rolling no longer retires its old release on its own. It starts and proves the new replicas, keeps the old ones, and reports ready. The wrapper retires the old release (`FinishSpread`, with a drain window and the cutover gate record) only after every node reports ready and the placement is committed. The gate and the pin are recorded then, not per node.

When a node returns an error while an earlier node already deployed the new release next to a still running old one, the wrapper rolls the pass back: every node that was ready removes its new replicas (`AbortCutover`, fenced), so only the old release serves and the rollout record names the failing node. The armed state lives in `SpreadCutoverState`, shared across the per-pass rebuild, and is cleared on a successful cutover or an abort. A node that is only waiting on its readiness probe (no error) does not abort, so a slow node cannot livelock the others.

Limits: recreate stops everything on the node first and a pinned host port cannot run two releases, so both stay ungated. A first deploy (no old release running) is not rolled back. A failed rollout redeploys the proven nodes on the next pass, which costs one extra start per retry. Ingress still pools replicas by health, so the window where proven new replicas run next to old ones on a healthy pass is short but not zero until a real run measures it. Not proven on a real host.

## Consequences

Spread keeps one wrapper and one status, which is what the dashboard, CLI and status readers already expect. The persisted cleanup set adds one table and a few writes per rollout. Home node loss stops being a full outage for spread apps. The setting stays experimental until slice 7 has real rows, and ADR 071's per-app opt-in and `apps.replica_spread_min_nodes` remain unbuilt.

## Open questions

1. Should the home node's loss eventually move `NodeID` too, or does `NodeID` stay the anchor until an explicit move?
2. Is a report-only doctor check for stray replica containers (the rejected label sweep) worth adding after slice 2?
3. Blue-green and canary under spread. Settled in slice 4: blue-green (the default strategy) already runs per node on each sub's replica indexes and is kept. Canary runs as a hidden `--canary` clone app with its own weight routing, so `spreadWanted` keeps a clone on the plain single-node controller (unless it already has a spread to unwind).
4. Which second node is used for the proof, and does the owner approve its cost?
5. Is the 168 hour max age right, or should a cleanup row live until the node is removed?

## As built: a node that stops answering

A pass waits `placement.replica_spread_node_wait` (default 2m) on one node, then goes on. The call is left running rather than cancelled, and no second call is made to that node for the same app until it returns.

- The app is not ready (reason `NodeStuck`, message names the node), so nothing is committed and the old release keeps serving behind the cutover gate.
- Recreate and fixed host port apps stay one node at a time: a stuck node holds the later ones.
- With a pre-deploy hook, a stuck primary node holds every other node.
- A stuck cleanup is never reported done: the cleanup row stays and a ready app reports `NodeCleanupStuck`.
- A call left running is cancelled when the app is deleted, stopped or changed. Delete and moves cancel it, wait, and stay pending while it has not returned.
- Not proven on real hosts.
