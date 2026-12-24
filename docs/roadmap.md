---
title: Roadmap
description: What Levelrail has shipped by area, what is still open, and what is out of scope.
"og:url": "https://docs.levelrail.com/roadmap"
---

Releases are listed on the [releases page](https://github.com/glincker/levelrail/releases). "Shipped" on this page means built and merged. For the label and evidence behind each feature, see [feature status](/feature-status). Release-by-release detail is in the [changelog](/changelog). The decisions behind the build order are in the [ADRs](https://github.com/glincker/levelrail/tree/main/adr).

The 0.8 release line adds an Inbox for alerts and approvals, recoverable upgrades, secret rotation, and provider, region and zone labels on nodes.

The build did not follow the original phase plan in order. Parts of multi-node shipped while some single-node items (real public ACME renewal, a Linux idle-footprint measurement) are still open. The status sections below describe what is true today. The [Now, next, later](#now-next-later) section is a plan, not a schedule.

## Now, next, later

Last updated 2026-12-21. Levelrail is v2.x and single node is production ready. Everything below is planned, not promised: quarters are targets, items can move or drop, and nothing here is a commitment to a date. Items marked planned have no shipped code unless the line says so.

### Now (Q4 2026)

Goal: move beta features to stable. Reliability and evidence first.

- Real hosts: widen the multi-node runs and record a bare metal or VPS idle-footprint number. Join, mesh, a remote app and database moves ran on two real servers (2026-12-21); move downtime, drains, failure policies and three or more servers are not verified. Status: open, see [Open work](#open-work).
- Public ACME: renewal close to expiry, DNS-01 wildcards and a deliberate failure against the production CA. Status: open, one live run against Let's Encrypt on a public VPS is recorded in the [runbook](/acme-verification-runbook).
- Upgrade and downgrade testing across more releases with real data. Status: started, see [Upgrade safely](/upgrade-safely).
- Stacks hardening: stacks are experimental behind `APP_EXPERIMENTAL=iac`, with drift, approvals and rollback built. Status: shipping in the 0.8 line, see the [changelog](/changelog) and [ADR 042](https://github.com/glincker/levelrail/blob/main/adr/042-stacks-and-revisions.md).
- Public live demo: a hosted read-only instance you can try without installing. Status: the demo mode and the hosting runbook are shipped (see [Run a read-only demo](/run-a-read-only-demo) and [Host a public read-only demo](/hosted-demo)). A running public instance is not claimed here.
- Community and governance files: a code of conduct, contributing guide and security policy exist in `.github`. Still planned: a governance document and a maintainer and review policy.

### Next (Q1 2027)

Goal: fewer steps between a first deploy and a repeatable setup.

- Schema-driven config scaffold: generate starter `app.yaml` and stack files from the embedded JSON Schema, so field names and types come from one source. Status: shipped for `app.yaml` (`levelrail-cli apps init` and `init --commented` read the schema, see the [app spec reference](/app-spec-reference)). Still open: the bundled `stack init` starters are static files.
- Template coverage: deploy more of the templates in e2e tests. Status: open.
- Load and failover numbers: publish the first results from `levelrail-cli bench run`. Status: harness exists, no published results, see [benchmarks](/benchmarks).

### Later (Q2 2027)

Goal: widen what is proven, only after the earlier goals are met.

- Read-only incident and cost analysis agent: reads metrics, logs, deploys and spend data and writes a summary with suggested next steps. It is opt-in, off by default, and never changes anything; it stays a read-and-suggest layer, see [out of scope](#out-of-scope). Status: phase one shipped behind `APP_ANALYSIS_ENABLED=on` (stored deterministic reports, API, `analysis list|show|run`, read MCP tool). The model step and automatic triggers are not built.
- Database coverage: point-in-time restore and TLS for more engines than today. Status: open, depends on what each engine supports.
- Real pause or scale-to-zero for spend caps: needs an accepted ADR first, see [ADR 041](https://github.com/glincker/levelrail/blob/main/adr/041-spend-pause-scale-to-zero.md). Status: design.
- Control-plane high availability: see [ADR 037](https://github.com/glincker/levelrail/blob/main/adr/037-control-plane-ha-replication.md), [ADR 039](https://github.com/glincker/levelrail/blob/main/adr/039-control-plane-ha-wal-shipping-vs-postgres.md) and [ADR 047](https://github.com/glincker/levelrail/blob/main/adr/047-warm-standby-control-plane-promote-drill.md). Status: design and drill, not a release goal yet.
- Promoting multi-node and the other beta features to stable: only when Phase 5 evidence (upgrade testing, real-host runs, a published footprint number) is in. No date is set.

## Phase status

```mermaid
flowchart LR
  P0["Phase 0: Foundation<br/>Shipped"] --> P1["Phase 1: Single node<br/>Shipped"]
  P1 --> P2["Phase 2: Observability<br/>Shipped"]
  P2 --> P3["Phase 3: Multi-node<br/>Shipped, beta"]
  P3 --> P4["Phase 4: Platform surface<br/>Mostly shipped"]
  P4 --> P5["Phase 5: Hardening<br/>Open"]
```

Phase 5 (chaos testing, upgrade and downgrade testing across versions, security review, a published idle-footprint number, a shadow-running period) is the open work. Some of it has started: control-plane death survival, break-glass agent reconnect and a first live ACME run are covered, see [resilience](/resilience) and the [ACME runbook](/acme-verification-runbook). Upgrade testing has started too: a harness upgrades real released v0.8.5 to v0.8.8 binaries with seeded data and checks restore points, automatic restore and the downgrade refusal (see [Upgrade safely](/upgrade-safely#upgrading-real-releases-with-real-data)); a second test upgrades v0.8.2 data across real migrations (email providers backfill, spend cap guard mode, the migration list, the downgrade refusal and restores), see [Cross-release schema migration](/upgrade-safely#cross-release-schema-migration). No 0.9.x release has been run through the harness yet. On 2026-11-20 a real x86_64 host with systemd was upgraded from v1.4.1 to a release candidate and then to a second one with data kept, a restore point taken, the agent reconnected and a host reboot survived; the forced restore and downgrade refusal on a real host are still open.

## Shipped

### Deploy path

- App spec (`app.yaml` or `deploy.yaml`) parsing with an embedded JSON Schema. See the [app spec reference](/app-spec-reference).
- Docker Engine API wrapper, with no `docker` CLI shelling.
- Application reconciler with readiness probes gating every cutover and liveness probes on each pass. A container that OOM-kills or exits during the readiness wait fails immediately (`OOMKilledDuringReadiness`, `ExitedDuringReadiness`) instead of retrying a dead address.
- BuildKit builds with live build-log streaming over SSE. Railpack auto-detection, static sites (`build.type: static`), and dedicated [build nodes](/build-node-routing) with a registry-backed cache (a built-in registry can be enabled in Settings).
- Docker Compose as a deploy target for a supported subset of `compose.yaml`, and multi-service apps (`deploy-spec`) with per-service builds and deploys.
- Deploy strategies: rolling, recreate, blue-green. Rollback to retained images, deploy history, deploy comparison, and deterministic build-failure diagnosis.
- Pre and post-deploy hooks. A failing pre-deploy hook blocks cutover and keeps the old container serving.
- Git providers: GitHub (App flow, including GitHub Enterprise Server), GitLab, Bitbucket Cloud and Gitea, with HMAC-verified webhooks and webhook delivery history with replay. See [git integrations](/git-integrations).
- [Preview environments](/previews) per pull request (opt-in), with optional ephemeral databases and PR status comments. See [preview environments](/preview-environments).
- Embedded Caddy ingress: automatic TLS (internal issuer by default, public ACME toggleable), zero-config `sslip.io` hostnames, per-domain bring-your-own certificates. See [domains and ingress](/domains-and-ingress).
- Envelope-encrypted secrets with master-key rotation. See [security](/security).
- Codespaces: a dev container config in `.devcontainer` for a one-click dev setup.
- Read-only demo mode: `levelrail demo serve` over seeded fictional data, with a hosting runbook. See [Run a read-only demo](/run-a-read-only-demo).
- Container exec and an interactive terminal (dashboard or `apps exec --interactive`), gated to root-level tokens.
- [Service template](/templates-and-registry) catalog: all entries are listed in the [template catalog](/template-catalog), reversing the original non-goal in [ADR 015](https://github.com/glincker/levelrail/blob/main/adr/015-service-template-catalog-reversal.md).
- Ingress abuse defense with per-app rate limits and address and User-Agent deny lists, starting in log only mode with a replay before enforcing. See [ingress abuse defense](/abuse-defense).
- A chaos test matrix that maps daemon, disk, agent, image and OOM failures to the test that proves each one converges. See [chaos test coverage](/chaos-coverage).

### Data

- Nine managed database engines: Postgres, Redis, MySQL, MongoDB, MariaDB, KeyDB, Valkey, Dragonfly and ClickHouse, with scheduled backups, restore, verification, metrics and log search. Meilisearch, Qdrant, Typesense and Memcached are built but not yet verified on a live Docker daemon. See [managing databases](/managing-databases).
- Point-in-time restore for Postgres (opt-in WAL archiving, restore to a timestamp inside the recoverable window) and for MySQL and MariaDB (opt-in binary log archiving, restore into a new database), restore into a new resource, and app volume backups to S3-compatible targets. See [backups and storage](/backups-and-storage).
- TLS on newly created Postgres, Redis, MySQL, MariaDB and MongoDB databases. Databases created before this feature are not switched.
- Control-plane backups. See [control-plane backup](/control-plane-backup).

### Observability

- Node-local metrics (15s resolution) and log store with full-text and JSON search, federated across nodes, and a Prometheus remote-read endpoint. Deploy markers appear on metric charts.
- Crashloop detection with the last 200 log lines surfaced in the UI.
- Alerting with 25 rule kinds and 20 notification channel kinds, with retries for transient failures and delivery history.
- Attention list, [status page](/status-page), capacity forecast, right-sizing suggestions and certificate renewal visibility. See [observability](/observability).
- Email providers with a primary and an optional backup that takes over automatically, provider templates, branding, and a credential reveal behind a password and two-factor check. See [email notifications](/email-notifications).
- Monthly egress and cost caps per app and per project, with alerts at 50, 80 and 100 percent, a deploy guard with an audited override, a month-end forecast and a pause preview. See [spend caps](/spend-caps).
- Traffic export of one record per finished ingress request to PostHog, OpenTelemetry or a webhook, with no visitor identity unless a destination opts in. See [traffic export](/traffic-export).

### Multi-node

- Agent transport: in-process for a single node, gRPC with mTLS for remote nodes, with reconnection and version negotiation.
- Node registry, join tokens, cordon, drain, heartbeats and connection history.
- Guided add-node flow with provider, region and zone auto-detect from cloud metadata, preflight checks with fixes, and provider-aware spread (beta, see [add a node anywhere](/add-node-anywhere)).
- Manual placement, moving an app with its volumes, WireGuard mesh with cross-node service DNS, and distributed certificate storage.

Join, the mesh, a remote app and database moves have run on two real servers at different providers. See [what has been verified](/multi-node-quickstart#what-has-been-verified).

### Identity and access

- Multi-user accounts with TOTP and recovery codes, OIDC sign-in, scoped API tokens, named roles (admin, operator, viewer), and IAM-style resource-scoped policies. See [identity and access](/identity-and-access).
- Organizations, projects and environments with layered shared env vars, protected environments, two-person deploy approvals, environment promotion and cloning.
- Audit log with search, CSV export and retention.
- Team invites, rate limiting, security headers (HSTS is opt-in).
- A theauth-library auth path exists behind default-off flags. See [auth engine](/auth-engine).

### Operator surfaces

- Dashboard, `levelrail-cli` (profiles, `--output` and `--query`, shell completion, device login, `doctor`, `apps create --interactive`) and `install.sh`.
- Migration CLI: `levelrail-cli migrate coolify`, `dokploy` and `caprover`. See [Migrate to Levelrail](/migrate-to-levelrail).
- MCP server (`cmd/levelrail-mcp`): 276 tools, grouped into toolsets that an agent enables on demand. See [MCP tool surface](/mcp-tool-surface) for the exact, generated numbers, and the [AI assistant](/ai-assistant) page. Tokens are checked against the same abilities as the REST API. Every tool call is recorded with its tool name, argument names and outcome, API calls from the server carry the `mcp` client in the audit log, and a test fails when a tool registers around the audited path.
- `migrate verify`, a parity report that compares the source with this server before DNS moves, shown on the Cutover tab of the Migrate page. See [migration reference](/migration-reference).
- Cross-release schema migration tests that upgrade real v0.8.2 data across real migrations, with downgrade refusal and automatic restore. See [upgrade safely](/upgrade-safely).
- The dashboard Start tab follows the project and environment picker. See [projects, organizations and environments](/projects-and-organizations).

### Added on the 0.9.6 line

Merged on `release/v0.9.6`, covered by unit tests, with the labels in [feature status](/feature-status). None of these has a real-host run yet.

- Apps: expiry dates (stop at expiry, deletion after a grace period is off by default), a per-app build cache quota with a reclaim report, git submodules and LFS in push-deploy builds, persistent build settings, app bundle import with a dry run, and scheduled restarts.
- Ingress: per-domain proxy tuning presets and HTTP access log search from the dashboard, CLI and API.
- Compose: compose apps can deploy from git on push.
- Data: pre and post backup hooks, and a database engine parameter editor with staged changes and rollback when a change stops the database from starting.
- Jobs and approvals: job guard rails (overlap policy, timeouts, run retention, failing-job alert) and required approvers on protected deploys.
- CLI and monitors: `apps git-source ssh-key` verbs (show, generate, rotate, delete), and pause and resume for monitors.
- Boot: the runtime setting `boot.deferred_stages`, default off, starts the heartbeat, dynamic DNS, monitors and disk history after the HTTP listener is up. See [runtime settings](/runtime-settings).

### Shipped but off by default or beta

These exist and are tested, but are gated or carry a beta label. See [feature status](/feature-status) and [experimental features](/experimental-features).

- In-app AI chat, AI models on GPU nodes, [load balancer](/load-balancing), [platform as code](/platform-as-code) (all behind `APP_EXPERIMENTAL`).
- [Cloudflare Tunnel](/cloudflare-tunnel): no switch, off until you give it a token. Not yet verified with a real Cloudflare account.
- Release snapshots and environment bindings behind `APP_RELEASE_BINDINGS` (`off` by default, `shadow` records, `on` lets promote and rollback use a release). See [promotions and releases](/promotions-and-releases#release-bindings-app_release_bindings).
- Pipelines, feature flags, deploy freeze, supply chain scanning, [log archive](/log-archive), [scheduled deploys](/scheduled-deploys), deploy cost estimate.

## Open work

The first items in [Now, next, later](#now-next-later) (real public ACME, wider multi-node runs, upgrade and downgrade testing, load and failover numbers, template coverage) are open work too. Details that are not repeated there:

- Idle footprint on Linux: measured in a Docker Desktop container (not bare metal) with a harness and opt-in regression guard. A bare metal or VPS number is still open. See [performance](/performance).
- Template coverage: a sample of the templates is deployed by e2e tests, not the whole catalog.
- Other database engines: PITR covers Postgres, MySQL, MariaDB and MongoDB, and the remaining engines have no TLS by default.
- Real pause or scale-to-zero for spend caps: `pause` serves a maintenance response and does not stop containers. A real pause needs an ADR first.
- Remote Go build cache for CI: needs a storage bucket before it can be enabled.
- Load and failover numbers: the harness exists (`levelrail-cli bench run`), no published results yet. See [benchmarks](/benchmarks).

## Out of scope

- Container runtime: Docker Engine API only.
- Scheduler: no bin-packing or affinity rules. Resource-aware placement, failure-domain spread and autoscaling are built, see [ADR 033](https://github.com/glincker/levelrail/blob/main/adr/033-scale-out-roadmap-and-non-goal-reversal.md) and [ADR 036](https://github.com/glincker/levelrail/blob/main/adr/036-autoscaler-dry-runs-and-multi-ingress-readiness.md).
- Service mesh: WireGuard plus DNS only.
- Native Windows containers. Windows hosts run Linux containers as nodes, see [ADR 093](https://github.com/glincker/levelrail/blob/main/adr/093-windows-nodes.md).
- Managed cloud offering: not before the self-hosted version has real users.
- AI in the reconciliation path: AI is a read-and-suggest layer on top of the API.
- Kubernetes compatibility: no CRDs, no custom orchestration standard.

## See also

<CardGroup cols={2}>
<Card title="Feature status" href="/feature-status">

Maturity labels and the evidence behind each one.

</Card>
<Card title="Multi-node deployment" href="/multi-node">

Add and manage more than one server.

</Card>
</CardGroup>
