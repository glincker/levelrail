---
title: "Survive a node loss"
sidebarTitle: "Survive a node loss"
description: Join a second node, place apps on it, stop it on purpose, and watch what Levelrail reports, which apps it moves, which it asks you about, and how the node comes back.
"og:url": "https://docs.levelrail.com/tutorials/survive-a-node-loss"
---

A failure plan you have never triggered is a guess. In this tutorial you join a worker node, put two apps on it, set the failure policy to `auto`, then stop the node's agent and read what Levelrail does at each stage. Then you start the agent again and watch the node recover. The whole drill took about 15 minutes, most of it waiting for timers.

The worker here is an agent container started on the same machine as the control plane, so you can run the drill on one box. On a real second server the steps are the same, except that apps on a lost server stop answering instead of carrying on.

## Before you start

- A running Levelrail instance with Docker, and a root token for the CLI.
- Port 9443 reachable from the worker to the control plane ([multi-node quickstart](/multi-node-quickstart)).
- About 10 minutes for the grace period and the recovery hold.

<Steps>
<Step title="Join a worker node">

```bash
levelrail-cli nodes add --name drill-b
```

The command prints a single-use join token (valid 15 minutes) and the `docker run` line that enrolls the node. Run that line on the worker. Here the agent container gets a name and its own identity directory, so a restart keeps the same node:

```bash
docker run -d --name drill-agent --user 0:0 --network host \
  -v /var/run/docker.sock:/var/run/docker.sock \
  -v /var/lib/drill-agent-data:/var/lib/drill-agent-data \
  -e APP_CONTROL_PLANE_ADDR=<control plane>:9443 \
  -e APP_JOIN_TOKEN=<token> \
  -e APP_CA_FINGERPRINT=<fingerprint> \
  -e APP_NODE_NAME=drill-b \
  -e APP_AGENT_IDENTITY_FILE=/var/lib/drill-agent-data/identity.json \
  ghcr.io/glincker/levelrail-agent:<version>
```

```text
ID                        NAME           ADDRESS      STATUS  SCHEDULABLE  CERT    AGENT
local                     local (local)  this server  online  true         -       -
3cae71add5780f68254b8528  drill-b                     online  true         ok 89d  v1.7.4
```

Measured: online 6 seconds after the container started. The token is spent on enrollment. If you did not use it, `levelrail-cli nodes revoke-join-token --all` cancels it.

</Step>
<Step title="Place two apps on the node">

One app has no volume, one has a volume:

```bash
cat > app.yaml <<'EOF2'
version: 1
services:
  web:
    image: nginx:1.29-alpine
    port: 80
    volumes:
      - name: data
        path: /data
EOF2
N=<node id from nodes list>
levelrail-cli apps create --name drill-web --image traefik/whoami:v1.11.0 --port 80 --node-id $N
levelrail-cli apps create --name drill-notes --file app.yaml --node-id $N
levelrail-cli nodes resources $N
```

```text
KIND  NAME         DETAIL                                                    STATUS
app   drill-notes  nginx:1.29-alpine@sha256:5616878291a2...                 active
app   drill-web    traefik/whoami:v1.11.0@sha256:200689790a0a...             active
```

Both deployments went live within a minute. The apps list shows `Attention needed` for apps on a remote node until the WireGuard mesh is on, because public hostnames reach remote apps through the mesh ([routing to apps on remote nodes](/multi-node#routing-to-apps-on-remote-nodes)). Add `--mesh` to `nodes add` for a real fleet.

</Step>
<Step title="Set the failure policy">

```bash
levelrail-cli nodes failure-policy set $N --mode auto --grace 60
```

```text
node 3cae71add5780f68254b8528: healthy (policy auto, grace 60s)
```

`auto` moves what is safe to move once the node has been silent longer than the grace period. The default grace is 300 seconds. 60 keeps the drill short.

</Step>
<Step title="Stop the node">

```bash
docker stop drill-agent
```

This is the moment the control plane stops hearing from the node. Everything below is timed from here.

</Step>
<Step title="Watch it fail">

Poll the node list and the failure timeline:

```bash
levelrail-cli nodes list
levelrail-cli nodes failure-timeline $N
levelrail-cli nodes health $N
```

```text
2026-12-15T20:02:55Z  fail app drill-web (no healthy node can take it)
2026-12-15T20:02:55Z  unreachable (mode=auto)
```

```text
TYPE        STATUS  REASON           MESSAGE
Heartbeat   False   HeartbeatStale   no heartbeat received for 2m3s, over the 45s timeout
Responsive  True    AnsweringInTime  node answers lookups in time
```

Measured, seconds after the stop:

| Seconds | What you see |
| --- | --- |
| 0 to 60 | Node still `online`. Nothing recorded yet. |
| 64 | Timeline records `unreachable (mode=auto)` and the failed plan for the stateless app. |
| 75 | The node list shows `offline` and not schedulable. |

The timeline lists newest first and records phase changes and each move, fence, wait or failure.

</Step>
<Step title="Read the plan before you act">

```bash
levelrail-cli nodes lost $N --dry-run
```

```text
dry run: nothing changed
node 3cae71add5780f68254b8528: unreachable (policy auto, grace 60s)
  no heartbeat for over 1m0s
  app      drill-notes              needs_decision [pending] node-local volumes: 1 on the failed node
  app      drill-web                reschedule [pending] no healthy node can take it: placement: no eligible node: no other node is registered
```

Two outcomes, one per app:

- `drill-web` has no volume, so it may be moved on its own. It stayed put because no other worker was registered and the control plane's own node does not take failover work.
- `drill-notes` has a volume. It is never moved automatically, because its data lives on the lost node. You choose: wait, restore it on another node from a backup, or mark the node lost. See [when a node stays unreachable](/node-placement-and-moves#when-a-node-stays-unreachable-beta).

`nodes failure --node $N` runs the same placement as a dry run. Failover needs a worker to land on and a traffic path from the control plane to it, so register a second worker and turn the mesh on (`nodes add --mesh`) before you rely on it:

```text
1 node(s) lost, 2 workload(s) displaced, 2 with nowhere to go
WORKLOAD     FROM                      TO      WHY
drill-notes  3cae71add5780f68254b8528  (none)  placement: no eligible node: no traffic path from the control plane (mesh off and no agent tunnel)
drill-web    3cae71add5780f68254b8528  (none)  placement: no eligible node: no traffic path from the control plane (mesh off and no agent tunnel)
```

Nothing was moved and nothing was deleted, so the volume stays where it is.

</Step>
<Step title="Bring the node back">

```bash
docker start drill-agent
```

The agent reuses its saved identity, so it returns as the same node with no new token.

```text
2026-12-15T20:06:25Z  resolved
2026-12-15T20:04:10Z  recovering
2026-12-15T20:02:55Z  fail app drill-web (no healthy node can take it)
2026-12-15T20:02:55Z  unreachable (mode=auto)
```

Measured, seconds after the start: `online` within 12, `recovering` recorded at 3, and `resolved` at 138, when the recovery hold ended. During the hold the node is `online` but not schedulable, so nothing new lands on a node that may drop again. Then the node is schedulable again. The apps answered again (HTTP 200 from `drill-web`) and `drill-notes` kept its data.

</Step>
<Step title="Clean up">

```bash
levelrail-cli apps delete drill-web --yes
levelrail-cli apps delete drill-notes --yes
levelrail-cli apps purge drill-web --confirm drill-web
levelrail-cli apps purge drill-notes --confirm drill-notes
docker rm -f drill-agent
levelrail-cli nodes delete $N --yes
levelrail-cli nodes revoke-join-token --all
docker volume rm app-drill-notes-data
rm -rf /var/lib/drill-agent-data app.yaml
```

Deleting an app holds its name for a week so you can undo it, which is why `purge` is there. The app's data volume stays after the app is gone, so remove it by name if you do not want it.

</Step>
</Steps>

## What to take from the drill

- The policy waits out the grace period, then records `unreachable` once. Pick a grace that is longer than your node's normal reboot.
- Apps with volumes and all databases always come back to you as a decision. Plan the restore before you need it ([recover an app after losing its volume](/tutorials/recover-an-app-after-losing-its-volume)).
- A returning node is held for about two minutes before it takes work again.

## Where to go next

- [Node placement and moves](/node-placement-and-moves): drains, moves with volumes and the failure policy settings.
- [Multi-node quickstart](/multi-node-quickstart): add a second server and the mesh.
- [Rehearse a control plane restore](/tutorials/rehearse-a-control-plane-restore): the same drill for Levelrail's own state.
