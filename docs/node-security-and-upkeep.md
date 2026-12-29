---
title: "Agent trust, certificates and node upkeep"
sidebarTitle: "Certificates and upkeep"
description: "How agent trust works, fingerprint checks, certificate renewal, re-enrollment and revocation, node metrics, free space and OS patch status."
"og:url": "https://docs.levelrail.com/node-security-and-upkeep"
---

Check what an agent proved when it joined, keep its certificate current and watch node health.

## How agent trust works

An agent dials out to the control plane; nothing connects in. Trust is established once, by the operator, and then checked on every connection.

1. **Join token.** The operator mints a single-use token (15 minutes). It is stored hashed and spent before anything else happens, so a failed enrollment never leaves it reusable. Only the token's id is ever logged or shown in security events, never the token.
2. **CA fingerprint pin.** Before the agent sends the token it can check the control plane's CA against the SHA-256 fingerprint the join command carries (`APP_CA_FINGERPRINT`). With a pin, an impostor control plane is refused before it sees the token. Without one the agent refuses to enroll unless `APP_ALLOW_UNPINNED_ENROLL=1` is set; in that case it trusts the control plane on first use, says so in its log, and the node page shows **Not pinned**.
3. **Agent-side key.** The agent generates its own private key and sends a certificate request. The control plane signs it and never sees the key.
4. **Mutual TLS on every connection.** The agent verifies the control plane against the CA it stored at enrollment. The control plane verifies the agent's certificate on every handshake (chain to its CA, client auth usage, validity window), then again when the session opens, and checks that the certificate's fingerprint is the one recorded for that node (or the previous one, inside the renewal overlap). A revoked node is refused here too.
5. **Renewal.** At a fraction of the certificate's lifetime the agent renews over its authenticated connection (see [Automatic renewal](#automatic-renewal)).
6. **Revocation.** Revoking sets a flag the control plane checks on every connection and closes the live session at once. There is no CRL or OCSP: the control plane is the only verifier, so a flag is enough.

### Seeing what was verified

The node page's Agent card (root accounts) shows the control plane CA fingerprint, the agent certificate's fingerprint, serial, issue and expiry time with a lifetime bar, the next scheduled renewal, the last renewal and any renewal failure with its next retry, who generated the private key, and a 24 hour count of accepted and rejected connection checks. The status line is computed from recent real events: it reads **Connection verified: mutual TLS, certificate matches this node** only while the node is online and its newest accepted connection presented a certificate the node record still accepts.

Below it, a timeline lists security events, newest first, with a **Rejected only** filter. The same is available from the CLI:

```bash
levelrail-cli nodes security <id> [--rejected] [--limit N]
levelrail-cli nodes cert renew <id>
levelrail-cli nodes cert drill <id>
```

The **Rotation drill** button (and `nodes cert drill`) rotates the certificate end to end and reports each step: the node is online with a valid certificate, the agent was asked to renew, a new certificate arrived, the node is still connected. The previous certificate stays accepted through the grace window and is never revoked, so a failed drill leaves the node as it was.

To compare the CA fingerprint by hand, read it from the node page and compare it with `APP_CA_FINGERPRINT` in the agent's environment, or the value its enrollment command printed. They must match exactly.

Events recorded, each with a source address and a reason:

| Event | Outcome | Notes |
| --- | --- | --- |
| Enrollment and re-enrollment | accepted or rejected | Join token id, never the token. A refused token is recorded without a node. |
| CA pin at enrollment | accepted, warning | `pinned and verified`, `verified against the CA already on the node`, or `not pinned` (warning). |
| Connection check | accepted or rejected | Rejected reasons: `expired`, `not yet valid`, `certificate from a different CA`, `fingerprint does not match this node's record`, `unknown node`, `revoked`, `no certificate presented`. |
| Certificate issued | info | Serial, not before, not after and fingerprint, at enrollment, renewal and re-enrollment. |
| Renewal failed | failed | Recorded when the control plane refuses or fails to sign a renewal. |
| Revoke, renew requested, re-enroll token issued | info | The operator who did it. |

The log is bounded. Identical events inside `APP_NODE_SECURITY_COALESCE_WINDOW` (default `10m`) merge into one row with a count, a burst of identical rejections costs a handful of database writes however fast it arrives, each node keeps at most `APP_NODE_SECURITY_EVENTS_PER_NODE` rows (default `500`), and rows older than `APP_NODE_SECURITY_EVENT_RETENTION` (default `720h`) are deleted.

### When a fingerprint mismatch appears

- **The agent refuses to enroll and logs a CA fingerprint mismatch.** It aborted before sending its join token, so the token is still valid. Check that the fingerprint in the command is the one on the node page, that the agent is dialing the address you expect, and that nothing sits between them rewriting TLS. Do not remove the pin to make it work.
- **A connection is rejected as `fingerprint does not match this node's record`.** A certificate that chains to your CA but is not the one the node record holds reached the control plane. After a renewal the previous certificate is accepted for `APP_AGENT_CERT_RENEW_GRACE` (default `24h`), so a mismatch past that window means a stale identity file restored from a backup, or a copy of the identity on another machine. Re-enroll the node, which retires every earlier certificate.
- **Rejected as `certificate from a different CA`.** The control plane's CA was regenerated, or something else is presenting a certificate. Compare the CA fingerprint with the agent's.
- **Rejected as `not yet valid`.** The agent's clock is more than about an hour behind. Fix the clock.
- **Repeated rejections from an address you do not know.** They are coalesced and counted; nothing about them needs action unless the node itself stops connecting.

### Security note: what is and is not verified

Verified:

- The control plane's CA against the pinned fingerprint at enrollment, when a pin is given.
- The agent's certificate on every handshake: chain to the control plane's CA, client authentication usage, validity window. This is checked again when the session opens, independent of how the listener is configured.
- That the presented certificate's SHA-256 fingerprint is the node's current one, or its previous one inside the renewal overlap, and that the node is not revoked.
- The new certificate on renewal, by the agent, before it replaces the old one: it must name the node, match the local key, chain to the CA, and pass a test connection.

Not verified, or only partly:

- **Without a pin, enrollment is trust on first use.** An attacker in the path at that moment can impersonate the control plane.
- **The pin result is the agent's own report.** The control plane records what the agent says it checked and cannot prove it. A pin mismatch is only visible in the agent's log, because the agent aborts before sending anything the control plane could record.
- **Hostnames are not checked at enrollment.** The pinned CA is the trust anchor, not the address.
- **An open session is not re-verified.** Expiry is checked at the handshake, so a session that outlives its certificate stays open until it reconnects. Revocation does close the live session.
- **Rejections before the chain verifies are attributed by the certificate's claimed name.** That name is attacker controlled; a name that is not a known node is recorded without a node.
- **The security log is operational history, not a tamper-evident audit trail.** It lives in the control plane database; use the audit log for who did what.
- **Early-beta nodes.** A node enrolled when the control plane still generated keys shows "re-enroll required" and is never renewed. Use Re-enroll on its page; the new key is made on the node.
- **Clock skew.** Certificates are issued valid from one hour before issue time, so an agent clock up to about an hour behind still verifies them. Further behind, the agent refuses a new certificate (keeping the old one) and the control plane rejects the connection as not yet valid.

## Agent certificates: renewal and re-enrollment

Each agent authenticates with a client certificate issued by the control plane's own CA (90 days by default, `APP_AGENT_CERT_VALIDITY` on the control plane). The design and its rejected alternatives are in [ADR 021](https://github.com/glincker/levelrail/blob/main/adr/021-agent-cert-lifecycle.md).

### Seeing expiry

| Where | What you get |
| --- | --- |
| Dashboard | Every node row shows "Cert expires in N days", amber inside the warning window and red once critical, expired or revoked. The node page's Agent card (root accounts) shows the trust panel described in [How agent trust works](#how-agent-trust-works); the control plane's own node shows only its version and platform, because it has no agent certificate. |
| CLI | `nodes list` has `CERT` and `AGENT` columns; `nodes get` shows the details. |
| API | `GET /api/v1/nodes` and `GET /api/v1/nodes/{id}` carry `cert` (`state` is `ok`, `expiring`, `critical`, `expired`, `revoked` or `unknown`, plus `days_remaining`, `not_after`, `renewed_at`, `generation`, `key_origin`) and `agent` (`version`, `commit`, `os`, `arch`, `outdated`). |
| Alerts | A `node_cert_expiring` rule fires while any node's certificate is inside `APP_NODE_CERT_EXPIRY_WARNING` (default `504h`, 21 days; a rule's `for_duration` overrides it) or has expired. `APP_NODE_CERT_EXPIRY_CRITICAL` (default `168h`) sets when the badge turns red. |
| Attention | Expiring, expired and revoked certificates and outdated agents appear on the status page and in `levelrail-cli attention`. |

Healthy agents renew with about 30 days left, so either alert firing means renewal is failing. Existing nodes get an estimated expiry (enrollment time plus 90 days) until they next connect.

### Automatic renewal

When a certificate is two thirds of the way through its lifetime (`APP_AGENT_CERT_RENEW_FRACTION` on the agent, default `0.67`, plus up to 5% of the lifetime in jitter so nodes enrolled together do not renew together), the agent generates a fresh key and asks the control plane to sign it over its existing authenticated connection. Nothing needs restarting.

The schedule is derived from the certificate on disk, and the jitter from its serial number, so an agent restart, a reconnect or a control plane restart resumes the same schedule instead of starting over. After a successful renewal the agent never renews again sooner than one minute, so a misconfigured lifetime cannot turn into a renewal loop. **Renew now** on the node page (root accounts), `levelrail-cli nodes cert renew <id>` or `POST /api/v1/nodes/{id}/cert/renew` asks a connected agent to renew immediately; the request is audited and shown in the node's security events.

1. The control plane signs the request and records the new certificate. The previous one stays accepted for a grace window (`APP_AGENT_CERT_RENEW_GRACE`, default `24h`), so a lost response or a control plane restart never locks the node out.
2. The agent writes the new identity next to the old one (temp file, fsync, rename, the old one kept as `<identity file>.prev`) and tests it with a separate connection.
3. If the test passes the agent switches over and drops the backup. If it fails it restores the old identity and retries with backoff (1 minute doubling to 1 hour). The agent never runs without a valid certificate: the old one stays in use until the new one has passed its test connection.

The agent reports its next scheduled renewal and any failure (error, time, consecutive failures, next retry) to the control plane, so the node page shows them. A renewal that keeps failing is also what makes the `node_cert_expiring` alert and the attention item fire once the certificate is inside the warning window.

An agent stopped mid-renewal settles it on its next start: it keeps whichever identity the control plane accepts.

<Note>
Every agent key is generated on the node. An agent too old to send a certificate request is refused with an "upgrade the agent" error, its join token is not spent, and the attempt shows in the security log. Nodes enrolled by an early beta keep running until their certificate expires, are not renewed, and show "re-enroll required" until you use Re-enroll. There is no setting to turn this back on.
</Note>

### Re-enrolling a node

A node that was offline past its certificate's expiry, or whose certificate was revoked, cannot renew. Re-enroll it instead; it keeps its node ID, placements and history.

<Steps>
<Step title="Mint a re-enroll token">

Dashboard: open the node and click **Re-enroll node**. CLI: `levelrail-cli nodes reenroll-token <id>`. Both mint a single-use token bound to that node, valid for 15 minutes, and show the command once.

</Step>
<Step title="Run the command on the node">

```bash
APP_CONTROL_PLANE_ADDR=<control-plane-host>:9443 \
APP_REENROLL_TOKEN=<token> \
APP_CA_FINGERPRINT=<fingerprint> \
./levelrail-agent reenroll
```

The agent verifies the control plane against the CA in its existing identity file (or the fingerprint when the file is gone), generates a new key, and saves the new identity. A running agent picks it up at its next reconnect, so no restart is needed; a stopped agent just needs starting.

</Step>
</Steps>

A token minted for one node cannot re-enroll another, and a join token cannot be used to re-enroll. When the agent sees its certificate expired or refused, it logs the exact re-enroll command instead of retrying in a tight loop.

### Revoking a certificate

**Revoke certificate** on the node page, `levelrail-cli nodes revoke-cert <id>`, or `POST /api/v1/nodes/{id}/revoke-cert` makes the control plane refuse the node's certificate and closes its live session immediately.

<Warning>
Workloads already on the node keep running but can no longer be managed. Only a re-enroll token brings the node back.
</Warning>

### The agent CA

One CA per control plane signs the control plane's agent listener certificate and every agent certificate. It is an ed25519 root named `levelrail-agent-ca`, created on first start and valid for 10 years. Nothing rotates it on a schedule: replacing it is a deliberate operator action, and agent certificates (90 days by default) are the part that renews on its own.

- **Where it lives.** The certificate is `agent-ca.crt.pem` in the control plane data directory. When the secrets manager is available the CA private key is stored sealed with your other secrets, and a plain `agent-ca.key.pem` left from an older install is sealed on the next start (the log says when the plain file can be removed). The key is never sent to an agent.
- **Back it up.** Without the CA key a restored control plane generates a new CA and every node must be re-enrolled. The escrow bundle carries it; see [Disaster recovery](/disaster-recovery).
- **Check it.** The CA fingerprint is on the node page and in `levelrail-cli nodes security <id>`. It must equal `APP_CA_FINGERPRINT` on the agent.
- **If the CA is replaced.** Existing agent certificates no longer chain to it and are rejected as `certificate from a different CA`. Mint a token with `levelrail-cli nodes reenroll-token <id>` for each node and run the printed command on it.
- **One node only.** To cut a single node off, use `levelrail-cli nodes revoke-cert <id>` (see [Revoking a certificate](#revoking-a-certificate)) rather than touching the CA.

### Agent version

Every agent reports its version, commit, OS and architecture when its session opens. Set `APP_AGENT_MIN_VERSION` on the control plane (for example `v0.9.0`) to flag older agents, and agents too old to report a version, as outdated in the node list, node page, CLI and attention list. Unset, no agent is flagged. Upgrading agents is still manual: stop the agent, replace the binary, start it again.

## Node-level metrics

```bash
levelrail-cli nodes metrics <id> --metric cpu_percent
```

`GET /api/v1/nodes/{id}/metrics` returns summed container metrics, not host metrics, except for disk.

| Metrics | Source |
| --- | --- |
| `cpu_percent`, `memory_usage_bytes`, `network_rx_bytes`, `network_tx_bytes`, `disk_read_bytes`, `disk_write_bytes` | The *sum* of every placed app service's per-container samples. Not a read of the host's free or total memory or CPU. |
| `disk_used_bytes`, `disk_total_bytes` | Real per-node host readings written by `HostDiskCollector`. |

- `memory_limit_bytes` is excluded because summing unconstrained container limits would multiply the host's memory by N.
- The dashboard labels summed metrics with "summed across N containers".
- `resource_count` is how many placed services contributed a sample in the queried range, a rough occupancy signal.
- Databases placed on a node are excluded from the sum (only app services are included). Including them is separate future work.

### Fleet-wide utilization

```bash
levelrail-cli nodes resource-usage
levelrail-cli nodes capacity-forecast <id>   # projects when disk or memory runs out
```

`GET /api/v1/nodes/resource-usage` is the fleet-wide counterpart: one snapshot with every node's latest CPU, memory and disk reading plus a rollup, read by the node list's CPU/Memory/Disk columns and the dashboard's fleet summary card. The same caveats apply: CPU and memory are summed from containers, and disk is a real host reading that today is populated only for the node running the control plane. See [Observability](/observability) for the response shape.

### Capacity guardrails and free space

Each node is watched for disk, inode, memory and swap headroom against warn and critical thresholds (env defaults `APP_NODE_DISK_WARN_FREE_PCT`, `APP_NODE_DISK_CRIT_FREE_PCT`, and the matching `INODE`, `MEM` and `SWAP` variables; per-node overrides live in the node's Capacity card). Warn raises an attention item and a notice. At critical, new builds and deploys on that node are refused with a clear reason while the running version keeps serving.

The Free space button previews a cleanup grouped by class, then asks for confirmation. Only dangling images, idle build cache and stopped containers are removed. Images kept for rollback and volumes are shown but never deleted. Auto-clean is opt-in per node and off by default. On a remote node the same cleanup runs through its agent and keeps every container the control plane still wants. An agent too old to advertise `node_cleanup` only reports capacity and blocks, so upgrade it or free the space on the host.

```bash
levelrail-cli nodes capacity <node>              # use "local" for the control plane node
levelrail-cli nodes cleanup <node> --dry-run     # preview
levelrail-cli nodes cleanup <node> --yes         # remove the safe classes
```

## OS and hardware facts

A server's page shows its operating system and kernel, and warns when the OS release has reached end of support or is close to it. The warning window is the `doctor.host_eol_warn_days` setting (default 90 days).

Linux agents also report hardware health: degraded arrays, filesystems remounted read only, memory errors, temperatures and, where `smartctl` can read them, disk SMART data. A fault on another server raises a **Hardware fault** item in the attention list for root users, and `GET /api/v1/nodes/{id}/hardware` (root) returns the last report. An agent in a container, or a server without readable SMART data, is marked as partial coverage. SMART is read at most once an hour (`APP_AGENT_SMART_INTERVAL`, `APP_AGENT_SMART_TIMEOUT` on the agent).

To install updates from the dashboard, see [Server patching](/server-patching).

## OS patch status

```bash
levelrail-cli nodes patch-status <id>
```

`GET /api/v1/nodes/{id}/patch-status` reads the latest OS patch sample. Collection runs every `APP_OS_PATCH_CHECK_INTERVAL` (default 1 hour), with a lookback of up to 48 hours to cover slow or just-restarted collectors.

| Response | Meaning |
| --- | --- |
| `checked: false` | No sample yet, no supported package manager detected, or the collector has not run. |
| `checked: true, total: 0` | Genuinely up to date. |
| `checked: true, total: N` | Updates available, with a separate `security` count (the number worth acting on urgently). |

The dashboard renders this as a single status badge, not a chart, since it is one current fact.

## Configuration baseline

Each server records hashes of its SSH, Docker, account, key, firewall and cron configuration (every `nodes.baseline_interval`, default 1 hour). The **Configuration baseline** card on the server page shows what was added, removed or changed since the copy you accepted. Review it and choose **Accept as baseline**. Until you accept one, changes on that server are not reported. Only an instance admin can read or accept it.

```bash
levelrail-cli nodes baseline <node>
levelrail-cli nodes baseline accept <node> --revision <revision>
```

The revision comes from the first command. If the server changes in between, the accept is refused so you can review it again.

## Next steps

<CardGroup cols={2}>
  <Card title="Multi-node" href="/multi-node">
    Add a node and check its health.
  </Card>
  <Card title="Placement and moves" href="/node-placement-and-moves">
    Decide where things run and move them safely.
  </Card>
  <Card title="Mesh and internal DNS" href="/node-mesh">
    Private networking between nodes.
  </Card>
  <Card title="API and CLI" href="/multi-node-api">
    Endpoints and commands for scripting.
  </Card>
</CardGroup>
