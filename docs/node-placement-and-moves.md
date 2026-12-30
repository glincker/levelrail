---
title: "Place and move apps across nodes"
sidebarTitle: "Placement and moves"
description: "Auto-placement, labels, taints, affinity, failure domains, dry runs, verified moves with volumes, zone drains and stranded capacity."
"og:url": "https://docs.levelrail.com/node-placement-and-moves"
---

Control which node runs what, and move apps with their data. [Verified moves](#verified-moves) is the usual starting point.

## Resource-aware placement (auto-placement)

When you create an app or database without specifying a node, the server decides placement.

- `APP_AUTO_PLACEMENT` (default enabled): if `false`, always place on the local node.
- If enabled, it filters out nodes that are cordoned, offline, missing a selector label, or cannot fit the workload's CPU and memory requests, then picks the node that keeps the most headroom. Ties go to the node with fewer resources, then to the lexicographically smallest node ID.
- When nodes exist but none has room, the create fails with `409` and the shortfall per node. With no usable node at all, it falls back to the local node.
- An explicit `node_id` (or an explicit empty string meaning "local, on purpose") always overrides auto-placement and is validated against cordoned and unknown-node checks.
- Create responses carry `auto_placed: true` with the `node_id` picked, and the dashboard shows a toast, so it is never a silent decision.

<Note>
By default this is a fit check plus a spread. Set the **Placement score mode** runtime setting (`placement.score_mode`, seeded by `APP_PLACEMENT_SCORE_MODE`) to `binpack` to fill the fullest node that still fits instead; it applies to the next placement without a restart. Capacity, the overcommit policy, unknown-capacity handling and the "why here" explanation are in [Resource-aware placement](/resource-aware-placement).
</Note>

GPU apps: a new app with `resources.gpu` is only auto-placed on a node with a working nvidia runtime and enough free GPUs (least loaded among those), falling back to the local host if it fits. If none fits, the create is refused with `409` and the reason per node; pass `node_id` to override. See [GPU scheduling](/ai-models#gpu-scheduling).

## Verified moves

A move relocates one app or database to another node, checking each step and rolling back when the target cannot run it.

<Tabs>
<Tab title="CLI">

```bash
levelrail-cli nodes move app web --to <node-id> --wait
levelrail-cli nodes move database main --to <node-id> --wait
```

Omit `--to` to let the scheduler pick the least loaded eligible node.

</Tab>
<Tab title="Dashboard">

The **Move** button on the app or database **Placement** card runs the same move and shows each phase live, with an **Automatic** target option.

</Tab>
<Tab title="API">

`POST /api/v1/apps/{name}/move` and `POST /api/v1/databases/{name}/move` with `{"node_id": "..."}` (an empty `node_id` means automatic). They return `202` with a `NodeMove`. Poll `GET /api/v1/node-moves/{id}`, or list with `GET /api/v1/node-moves?kind=&resource=&drain_id=&status=&limit=`.

</Tab>
</Tabs>

Errors: `400` (same node, label mismatch, cordoned or offline target, no eligible node), `404`, `409` (that resource is already moving) and `501` (not configured).

### Preview a move

A dry run runs the same checks as the move and changes nothing: no move is stored, nothing stops, no mesh port is reserved.

```bash
levelrail-cli nodes move database main --to <node-id> --dry-run
```

The API equivalent is `GET /api/v1/apps/{name}/move/preview?node_id=` (and the same under `/databases`), with the permission the move needs. The answer has:

| Field | Meaning |
| --- | --- |
| `from_node_id`, `to_node_id` | Source and chosen target. |
| `method` | `volume_copy` or `logical_dump_restore` for stateful resources. For stateless apps `image_stream` (sent from this server), `image_pull` (the target pulls it) or `none` (already there). A move never rebuilds. |
| `image_transfer` | How the image reaches the target. |
| `downtime` | `true` when the resource stops while its data is moved. |
| `data_size_bytes` | Latest sampled size, omitted when not every part has a sample. |
| `allowed`, `refusal` | Whether the move would be refused, with the same reason the move gives. |
| `retryable` | The move would keep retrying this one, for example an unreachable node. |

The CLI exits non-zero when `allowed` is `false`.

### Phases

A move walks `preflight`, `stop_source`, `copy_volumes`, `place`, `verify`, `stop_old`, `finalize`, then `done`. If something fails after the source was touched it enters `rollback`. The final `status` is `succeeded`, `failed` or `rolled_back`, and every step records its outcome (`ok`, `retry`, `waiting` or `failed`).

- Stateless (no volumes): stage, verify, switch, stop. The new copy is started and checked on the target before the old one is stopped, so there should be no downtime.
- Stateful (volumes, and every database): stop, copy, start. Downtime lasts until the copy finishes.

While the target comes up, ingress holds incoming requests instead of failing them.

### Tuning and guarantees

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_NODE_MOVE_VERIFY_TIMEOUT` | `5m` | How long the target has to become healthy before the move rolls back. |
| `APP_NODE_MOVE_MAX_ATTEMPTS` | `5` | Attempts for a retryable step. |
| `APP_NODE_MOVE_INTERVAL` | `3s` | Delay between attempts. |
| `APP_NODE_MOVE_SWEEP_INTERVAL` | `1h` | How often safety copies past their retention are looked for. |

- Moves resume after a control plane restart, and there is one move per resource at a time.
- Apps with host bind mounts are refused, because only Docker named volumes can be copied.
- A database moves with its data volume (and its WAL archive when point-in-time recovery is on). Apps that depend on it are restarted afterwards.
- Database files are only copied between nodes with the same CPU type. Between `amd64` and `arm64` the move dumps and restores the database instead, or is refused with the reason when the engine has no dump path here. When a node's CPU type is not known, the move is refused until its agent reports it. The preview and the drain plan show the same reason.
- The same rule covers databases running inside an app's own volumes (for example a template with an embedded Postgres, MySQL or MongoDB), found by the image or the mount path. There is no dump path for these, so a move, drain or volume restore to a different or unknown CPU type is refused. Dump the database from the running app and restore it on the new node.
- Before a stateful move touches a volume on the target, it removes any container of the same app or database that is still there. A move is only verified by a container that was not there before.
- A rollback first brings the resource back on the source, then removes the containers and volumes the move created on the target. A volume is only deleted when the source is running and has that volume too. If something could not be cleaned up, the move's `error` says what is left.

### The old copy stays on the source

A successful move never deletes the data on the server it left, so you have a fallback. This covers both kinds of move and both apps and databases. The finished move's last step (`nodes move --wait`, `nodes moves`) names the node and the volumes, and `apps set-node --with-volumes` prints the same. Deleting the app or database afterwards removes that old copy only with `delete_data`. `levelrail-cli volumes-orphaned` lists these copies and `volumes-orphaned-cleanup --node <node id>` removes app copies. Database volumes (`db-*`) are locked there while the database exists or can still be restored, and always on another server: remove them by deleting the database with `delete_data`.

Remove an app's old copy once the new copy is good, with `levelrail-cli volumes-orphaned-cleanup --names <volume>` (add `--node <node id>` for another server). A database's old copy goes when you delete the database with `delete_data`.

When a volume move leaves the old copy on the main server, the dashboard shows a notice with **Remove old copy**. It deletes only the old data, and refuses if a container still has the volume attached or the volume is protected.

### Safety copies

When a database moves by dump and restore to a node that still holds its data from an earlier stay, that data is first copied to a volume named `db-<name>-data-premove-<move id>` on the target. The move keeps it, whether it succeeds or rolls back.

- `levelrail-cli nodes moves` and `nodes move --wait` list every copy with its node. The API returns it as `safety_copy` on the move.
- The runtime setting `node_move.safety_copy_retention_days` removes copies that many days after the move ended. The default `0` keeps them until you remove them by hand. Each removal is recorded as a step of the move.
- A copy is not removed while the database is missing, stopped or moving, or when its own data volume cannot be confirmed.

## Labels and placement selectors

Label nodes, then restrict where an app or database may run with a selector.

```bash
levelrail-cli nodes labels <id> disk=ssd
levelrail-cli nodes placement app web disk=ssd
levelrail-cli nodes placement database main disk=ssd
```

- `GET` and `PUT /api/v1/nodes/{id}/labels` read and replace a node's whole label set. Keys are lowercase letters, digits, `.`, `_`, `-` and `/`, 1 to 63 characters. Values are letters, digits, `.`, `_` and `-`, 1 to 63 characters. At most 32 labels. Invalid input returns `400` with the reason.
- `GET` and `PUT /api/v1/apps/{name}/placement` (and the same for `databases`) read and set a `node_selector`. The response lists `eligible_node_ids` and the `rejected` nodes with a reason each. Setting a selector never moves anything by itself.
- The dashboard has a **Labels** card on the node page and a **Placement** card on the app and database pages.

### Taints: keep workloads off a node

A taint reserves a node. Apps and databases are not placed on a tainted node unless they tolerate the taint.

```bash
levelrail-cli nodes taint <id> dedicated=gpu:NoSchedule
levelrail-cli nodes taint <id> --clear
```

- A taint is `key`, an optional `value` and an `effect`. `NoSchedule` and `NoExecute` keep new placements off the node. `PreferNoSchedule` only ranks the node lower, which needs the decision engine. Moving workloads that already run on a `NoExecute` node is done with a drain.
- `GET` and `PUT /api/v1/nodes/{id}/taints` read and replace a node's whole taint set. Keys and values follow the label rules and at most 32 taints are allowed. Invalid input returns `400` with the reason.
- `nodes get` lists a node's taints.

### Tolerations and affinity for an app

An app can tolerate a taint, and can ask to run with or away from other apps.

```bash
# let the app run on nodes tainted dedicated=gpu:NoSchedule
levelrail-cli nodes placement app web --toleration dedicated=gpu:NoSchedule
# tolerate any value of a key
levelrail-cli nodes placement app web --toleration-exists dedicated
# node and app affinity from a file, or remove all rules
levelrail-cli nodes placement app web --affinity-file affinity.yaml
levelrail-cli nodes placement app web --clear-placement-rules
```

```yaml
node_required:            # the node must match every term
  - {key: disk, op: In, values: [ssd]}
node_preferred:           # a soft preference, weight 1 to 100
  - weight: 50
    term: {key: zone, op: In, values: [eu-1]}
apart:                    # stay off nodes (or zones) running matching apps
  - match: [{key: name, op: In, values: [db]}]
    topology: zone
```

- The same fields go under a service in `app.yaml` as `tolerations` and `affinity`.
- Preferences (`node_preferred` and weighted terms) need the decision engine. Without it they are ignored, and the dashboard status and startup log say so.
- `together` attracts an app to nodes running matching apps; `apart` repels it. Weight `0` makes a term required.
- Apps are matched by their labels and by `name=<app name>`.
- At most 8 affinity terms are allowed per app; set `APP_PLACEMENT_AFFINITY_MAX_TERMS` to change it. Invalid rules return `400` with the reason.
- `nodes placement app <name>` and the placement decision explain why a node was skipped.

### Failure domains: region, zone and provider

Three label keys have a meaning to the scheduler: `region`, `zone` and `provider`.

```bash
levelrail-cli nodes labels <id> region=eu zone=a provider=hetzner
levelrail-cli nodes zones
```

With the decision engine active, placement spreads across zones, regions and providers, and drains prefer another zone. Without it, zone labels are shown but do not change which node is picked. `GET /api/v1/nodes/zones` returns each zone with its nodes and workload counts, and the **Failure domains** card on the nodes page shows the same view, with a button to the node page when no zone is set yet.

For the guided add-node flow that detects these labels from cloud metadata, see [Add a node anywhere](/add-node-anywhere). An app whose replicas all share one zone gets a warning.

### Dry runs: where would it land, and what if a zone dies

Both checks use the real scheduler on a copy of the fleet and change nothing.

```bash
levelrail-cli nodes simulate --memory 512 --count 3
levelrail-cli nodes failure --zone a
```

- `nodes simulate` places `--count` identical apps in turn, each seeing the load the previous ones added, and prints the node, zone and reason for each, or why one is refused. `GET /api/v1/nodes/placement-simulation?cpu_milli=&memory_mib=&count=&selector=` returns the same.
- `nodes failure` removes a zone (or one node with `--node`), reschedules every app and database on it onto the survivors, largest memory request first, and lists those with nowhere to go. `GET /api/v1/nodes/failure-simulation?zone=a` returns the same.
- The same answer lists the data stored there (app volumes, writable host paths, databases) and whether a restore of its newest backup is proven. Only `proven` means a restore test passed recently. A backup whose only target is local is `local_only`, because it can be lost with the server. The server page shows this as **What you lose if this server dies**. It is a read only estimate: moving a workload does not move its data, which comes back only from a backup.
- The **What if** panel on the Failure domains card on the nodes page runs both.

This answers the scheduling question from reported capacity. It does not measure how long requests fail while a zone is lost; that run is not yet measured (see [benchmarks](/benchmarks)). Nodes that report no capacity are ranked last and flagged as unverified.

### When a node stays unreachable (beta)

An opt-in, deterministic policy decides what happens once a node has sent no heartbeat for longer than its grace period. The default is `off`; `notify` only reports it and `auto` also moves what is safe to move.

- Stateless apps (no volumes) are placed on a healthy node by the normal scheduler.
- Apps with node-local volumes and all databases are never moved automatically, because that would lose or split their data. They show as **needs your decision** with three choices: **Wait**, **Restore on another node** (places it on a healthy node, then restore its data from a backup there) or **Mark node lost**, which also moves the stateless apps now.
- A node that drops again while recovering does not cause new moves. When it returns, stale copies of anything moved are stopped first, and the node is made schedulable again after a hold period.
- After the control plane itself was down, every node gets a full grace period to report again before it counts as unreachable.
- While a node is offline, its apps and databases report `NodeOffline` instead of their last known status.
- Every automatic action is written to the audit log. The node page and `nodes failure-timeline <id>` read those rows back as a timeline, newest first: phase changes (unreachable, recovering, lost, resolved) and each move, fence, wait or failure.

```bash
levelrail-cli nodes failure-policy set <id> --mode auto --grace 300
levelrail-cli nodes lost <id> --dry-run
levelrail-cli nodes failure-timeline <id> --limit 20
levelrail-cli nodes failure-resolve <id> app <name> --wait
```

Defaults come from `APP_NODE_FAILURE_MODE`, `APP_NODE_FAILURE_GRACE` (5m), `APP_NODE_FAILURE_GRACE_WINDOWS` (30m, the default for Windows nodes, which are often desktops that sleep), `APP_NODE_FAILURE_RECOVERY_HOLD` (2m) and `APP_NODE_FAILURE_INTERVAL` (15s). The timeline returns 50 steps by default (`APP_NODE_FAILURE_TIMELINE_LIMIT`) and never more than `APP_NODE_FAILURE_TIMELINE_MAX_LIMIT` (200). The node page has a **Failure handling** card with the same settings, and unresolved nodes appear on the attention list. To watch a node fail and recover on a real server, follow [survive a node loss](/tutorials/survive-a-node-loss).

### The spread scheduler

A move or drain with no explicit target uses the same eligibility rules as auto-placement and picks the eligible node with the most headroom, breaking ties by load and then node id. See [Resource-aware placement](/resource-aware-placement).

## Moving an app with its volumes

<Tabs>
<Tab title="Simple move">

`PUT /apps/{name}/node` (CLI: `levelrail-cli apps set-node <name> <node-id>`) changes only `node_id`. The reconciler creates fresh empty volumes on the new node and the old volumes stay behind. Fine for stateless apps, wrong for apps with state.

</Tab>
<Tab title="Move with volumes">

`POST /api/v1/apps/{name}/move-with-volumes` does a proper migration.

- Dashboard: **Move** on the app's Placement card, then pick **Move to**. When the app has data volumes the dialog names them and says it is stopped while they are copied. The move is verified at each step and rolled back if the target cannot run the app.
- CLI: `levelrail-cli apps set-node <name> <node-id> --with-volumes`. It polls `GET /apps/{name}/moves/{id}` until complete, then prints the finished move record (or the failure reason and the step it reached). `apps clear-node <name> [--with-volumes]` is the counterpart for returning to the local node.

</Tab>
</Tabs>

### Steps

1. Stop: the app is suspended and its containers torn down on the current node (synchronously), so nothing writes to volumes during archival.
2. Move each volume: every named volume is tarred from the source node and untarred on the destination, one at a time, over the same transport volume backups use. No S3 bucket is needed, because both nodes' Docker daemons are directly reachable from the control plane.
3. Update placement: only after all volumes copy successfully does `node_id` change.
4. Resume: the suspension clears and the reconciler starts the app on the new node with the already-populated volumes.

### Tracking progress

Every step is recorded on a `store.AppVolumeMove` row. Poll with `GET /apps/{name}/moves/{id}` or check history with `GET /apps/{name}/moves`. If step 2 fails on the second of three volumes, the row shows:

- `stop_app: succeeded`
- `move_volume:app-<name>-cache: succeeded`
- `move_volume:app-<name>-uploads: failed`
- (nothing past that)

Only one move of an app runs at a time, a second one is refused with a 409. If the control plane restarts during a move, the move is recorded as failed at the step it reached and the app stays stopped. Start it where its files are complete, or finish the move, on the Recover page or with [`levelrail-cli recover interrupted`](/recovery#moves-and-restores-a-restart-cut-off).

<Warning>
There is no health gate after the move. If any step before the placement change fails, the app is started again on its source node (a `resume_on_source` step) and `node_id` stays the same. An app that was stopped before the move stays stopped. A destination volume that already holds files is copied aside first, checked against the source file count and size, and put back on failure (see [volume restores](/restore-and-retention#what-a-volume-restore-does)). Retrying is safe: archiving is read-only. Clean up unreferenced volumes on the destination by hand if needed.
</Warning>

<Accordion title="Special cases">

- No named volumes, or already on the destination node: takes the simple move path. The response comes back `status: "succeeded"`, no polling needed.
- Bind mounts (`app.yaml` host-path mounts): never moved by this path. Archive and restore primitives exist only for Docker-managed named volumes.

</Accordion>

## Viewing what's placed on a node

There is no dedicated "workloads on this node" list. These show it indirectly:

- Network page and `levelrail-cli nodes topology`: every node with the apps and databases placed on it. See [Network topology](/network-topology).
- App and database detail pages: a Placement card shows the current node, the selector, eligible nodes and the move action.
- Placement names: an app or database with no explicit node shows "This server" plus the hostname rather than a blank. API responses carry `node_name` and `node_is_local` beside `node_id`. "Unassigned" appears only when the stored node no longer exists, with a "Move to this server" action.
- Nodes page: one row per node with status, usage bars, resource count, agent version and last seen, and a menu for cordon, drain and delete (delete asks you to type the node name).
- Drain and delete: both enumerate everything on the node server-side, which is why deleting a node with placements fails instead of orphaning them.

## Rolling zone drain, canary agent updates and stranded capacity

- `lrail nodes drain --zone ZONE [--min-available N] [--dry-run]` drains a zone one node at a time, fewest workloads first. It waits for each drain to finish, stops at the first failure and refuses to start if fewer than N nodes outside the zone would stay online.
- Label a node `levelrail.io/agent-canary=true` to make it the canary: other nodes hold their automatic agent update until every canary runs the target version and is online. Update anyway still overrides.
- Set `nodes.agent_update_wave_size` to a number above 0 to stage updates by count instead: the first N nodes in id order update first and every other node waits until they run the target version and are online. If a wave node rolls back to its previous binary, the rollout halts, the other nodes stay on their version, and `GET /api/v1/nodes/version-skew` shows the failed node and the reason under `rollout`. The default 0 keeps every node updating as soon as it is allowed. Update anyway still overrides.
- Staged waves, status and control. `nodes.agent_update_wave_percent` sizes a wave as a percent of the fleet (the larger of the two wins), `nodes.agent_update_wave_count` sets how many waves (2 to 20, default 2) and `nodes.agent_update_wave_soak_seconds` sets how long a wave must run the new version before the next starts. Each wave waits for every earlier wave to be online on the target, using the node status and version the control plane already tracks. When a wave node rolls back, the rollout pauses by itself, writes an audit entry and sends a notice to every enabled notification channel that is not project scoped. `lrail nodes agent-update rollout [status|pause|resume|abort]` (API: `GET /api/v1/agent-update/rollout`, `POST .../pause|resume|abort`) shows or changes it. Resume continues without the failed node; abort stops the rollout for that version. A new release starts clean. Status also shows on the version skew card. This is covered by unit tests with a fake fleet only; it has not been proven on real hosts, and the notice reuses the existing channel sender without a dedicated channel toggle.
- `nodes simulate` and `GET /api/v1/nodes/placement-simulation` now include a per node report of reserved versus used memory, with the stranded amount.

For a short walkthrough of staged waves see [Staged agent update waves](/agent-update-waves).

## Next steps

<CardGroup cols={2}>
  <Card title="Multi-node" href="/multi-node">
    Add a node and check its health.
  </Card>
  <Card title="Mesh and internal DNS" href="/node-mesh">
    Private networking between nodes.
  </Card>
  <Card title="Certificates and upkeep" href="/node-security-and-upkeep">
    Agent certificates, trust, metrics and patches.
  </Card>
  <Card title="API and CLI" href="/multi-node-api">
    Endpoints and commands for scripting.
  </Card>
</CardGroup>
