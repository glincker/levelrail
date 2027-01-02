---
title: "Feature status"
description: "Check the status of each Levelrail feature: stable, beta or hide-behind-flag labels, with the test, end-to-end, docs and real-host evidence behind each one."
"og:url": "https://docs.levelrail.com/feature-status"
---

Use this page to check the status of each feature.

<CardGroup cols={3}>
<Card title="Stable" icon="circle-check">

Unit tests, a doc page, and a live end-to-end test or a documented live verification.

</Card>
<Card title="Beta" icon="flask">

Works and is tested, but has no end-to-end test and no run on real infrastructure.

</Card>
<Card title="Hide-behind-flag" icon="flag">

Off by default. See [Experimental features](/experimental-features).

</Card>
</CardGroup>

<Note>
Stable rows today include the GitHub webhook deploy, deploy approvals, Postgres PITR and backups, GitHub previews, IAM, pipelines, deploy freeze, feature flags, supply chain checks, sleep when idle, the status page, and generic webhook and SMTP notification channels. The [Summary](#summary) table has the exact label and evidence for each row.
</Note>

This page labels every major feature by how much evidence backs it today. The evidence was first gathered on 2026-09-26. E2E rows were re-checked against main on 2026-10-05. Last full review 2026-11-09. Template and tool counts refreshed for release 1.4.0. Counts come from the generated pages linked below. Every claim cites a path, and where evidence is missing the page says so.

## How to read the labels

| Label | Meaning |
| --- | --- |
| **stable** | Unit tests, a doc page, and either a live end-to-end test in `test/e2e` or a documented live verification. |
| **beta** | Works and is tested, but has no end-to-end test and no record of a run on real infrastructure. Expect rough edges. |
| **hide-behind-flag** | (called experimental in the flag table and in [Experimental features](/experimental-features)) Hardware-dependent or outside the core single-node story, or too thinly evidenced. Off by default. Turn it on in Settings, Beta features, with `levelrail-cli settings beta-features set`, or list it in `APP_EXPERIMENTAL` (see [Experimental features](/experimental-features)). Beta features behind a toggle are off by default too. |

**Stable scope.** Single node is stable. Multi-node, stacks and flagged features are beta or experimental. A stable label means tests plus a live end-to-end run on one machine; it does not mean a run on a fresh production host, which tier 4 below tracks. The resilience row is beta for that reason. A draft of the terms a stable line would carry is in [Support policy](/support-policy).

Evidence tiers used below, weakest to strongest:

1. Unit: `*_test.go` against fakes or `httptest` servers.
2. Live Docker: tests named `*_Live_*` or `*_live_test.go` that skip when no Docker daemon is reachable and run against a real local daemon (for example `internal/pipeline/live_test.go`, `internal/backup/pitr_live_test.go`). `nightly.yml` has a `docker` lane, but `test/e2e` itself is only named in the flake sweep (`.github/workflows/nightly.yml:111`).
3. E2E: `test/e2e/*_test.go`, which drive the real HTTP API and a real reconciler against real containers on one machine.
4. Real infrastructure: a fresh VPS, a real public domain, real vendor endpoints. Almost no feature has this evidence in the repository. [Multi-node](/multi-node) enrollment is the one documented exception so far, verified locally across two real Docker daemons (see its own section below), not against a real VPS or a real WAN. Real public ACME now has one recorded run against a live public VPS (`docs/acme-verification-runbook.md`, 2026-10-05); the e2e suite itself still "does not yet exercise a full multi-node mesh or real ACME against a live domain".

Because tier 4 is empty for almost every row, the "real infra" column below reads "none found" outside multi-node. What matters is the gap between tier 3 and tiers 1 and 2.

## Summary

Rows are grouped by product; see [products](/products).

### Levelrail AP1 Apps

| Area | Label | One-line justification |
| --- | --- | --- |
| Pages (static sites) | beta | Unit tests in `internal/pages`, `internal/pagespreviews` and `internal/staticroutes`, and an offline framework detection matrix (`test/e2e/static_matrix_test.go`). On a real host (2026-11-20) `pages deploy` created, built, published and served a site over HTTPS with a Let's Encrypt certificate on an automatic hostname, and the site was deleted cleanly. Remaining gap: no e2e test from create to custom domain, no run on an owned custom domain, and the password gate and forms have no real host run. See [Pages](/pages) and [forms](/forms). |
| External apps | beta | A Compose stack or container that another tool runs, shown with status, logs, start and stop. Unit and component tests (`internal/api/external_apps_test.go`, `internal/store/external_apps_test.go`, `internal/docker/external_test.go`, `web/src/components/externalApps/ExternalAppControls.test.tsx`). No e2e test. See [external apps](/adopt-docker-host#external-apps). |
| Network shares (NFS, CIFS) | beta | Unit tests (`internal/api/network_shares_test.go`, `internal/api/app_shares_test.go`, `internal/sharemount/sharemount_test.go`). No e2e test. See [network shares](/network-shares). |
| Compose apps | beta | Fake-runtime test: a translated compose healthcheck gates deploy success (`internal/reconcile/application/compose_healthcheck_gate_test.go`). No live Docker test and no run on a fresh real host. See [compose apps](/compose-apps). |
| Git deploys (webhook, git push remote) | stable (GitHub webhook, git push remote), beta (GitLab, Bitbucket, Gitea webhooks) | A live push-to-running-container test (`test/e2e/reconcile/webhook_test.go`); GitLab and Bitbucket lifecycle e2e replay synthetic webhooks (`test/e2e/preview_environments_gitlab_bitbucket_test.go`). Git push to your own server is behind `git-push`, see [Git push deploy](/git-push-deploy). `git remote add --apply` and `rotate --apply` are unit tested with fakes (`cmd/levelrail-cli/git_remote_test.go`). `--credential-helper` keeps the token out of `.git/config`. It is unit tested only, and no real git push has used the helper. The Gitea and Forgejo clients ran against real local containers (`scripts/qa/forge-gitea.sh`): OAuth app creation, code flow with refresh, signed push and pull request deliveries, commit status, comment update and repository listing passed on both. That run drove the clients directly, not a full control plane, and does not cover Gitea Actions, self-managed upgrades or the dashboard. See [git integrations](/git-integrations). Verified: on a real server (2026-12-12), a git push over the public HTTPS name built and deployed a Dockerfile app, a second push rolled a new container, a failing build was rejected while the old release kept answering, a push to another branch was refused, wrong and revoked tokens were refused, and the git token got 401 on the apps API. Not verified: pushes from another machine, tags and multi branch pushes, deploy freeze, the size limit and 429 rate limit, rollback after a push deploy, Procfile and Railpack builds, the dashboard Source tab. The `git-push` toggle is on by default since this release; a Settings choice, on or off, always wins. |
| Railpack builds | beta | Live builds that skip without Docker: Node, Go, Java, Python, Ruby and PHP (`internal/build/railpack_test.go`, `TestClient_BuildRailpack_Live_*`). Each builds a small fixture and checks the image serves HTTP. The Ruby and PHP tests have not been run in the review that wrote this row (no Docker daemon was available), so they are not counted as a recorded run. The build log names the builder that ran and why (`internal/build/builder_notes_test.go`): built and unit tested, with no real BuildKit run of that log line yet. |
| Functions | beta | Unit tests for the runtime, queue, limits and dev loop (`internal/functions`) and API tests (`internal/api/functions_test.go`, `functions_invoke_test.go`). No e2e test and no run on a real host. See [functions](/functions). |
| App controls in the dashboard: one-off command (Exec tab), per-service replicas and restart (Services tab), Logs service selector | beta | Component and unit tests with mocked fetch (`web/src/components/RunCommandCard.test.tsx`, `web/src/components/ServiceActions.test.tsx`). The Logs selector has render cases only; navigation on change is untested. No e2e test, no browser check at 390px or 1280px, no run on a live server. |
| Previews | stable (GitHub), beta (GitLab, Bitbucket, Azure DevOps) | Lifecycle e2e exists for GitHub, GitLab and Bitbucket (`test/e2e/preview_environments_*_test.go`), but they replay synthetic webhooks, not a real forge. Azure DevOps has unit tests with fakes only (`internal/api/preview_environments_azure_test.go`) and no live run. Kept beta for the forges with less usage. |
| Preview label gate and draft skip | beta | Unit tests: `internal/api/preview_label_gate_test.go`, `internal/api/preview_exclude_services_test.go` and `internal/webhook/pull_request_test.go`. A preview can be limited to pull requests carrying a chosen label, draft pull requests are skipped, and chosen services can be left out of a preview. Settings are in the dashboard preview scope fields. Gap: no e2e test and no run against a real forge with these options set. See [Preview environments](/preview-environments). |
| Retained deploy copy cleanup on app delete | beta | Unit tests: `internal/api/apps_delete_retained_test.go` and `internal/api/apps_delete_retained_sync_test.go`. Deleting an app removes its retained deploy copies and the stored push repository. On a real host (2026-11-20) three deletes at 45, 75 and 100 s after a push, and three deletes with a wake request in flight, left no copy, container or route behind. Gap: the rollback image `levelrail-rollback/<app>:dep_<id>` of a deleted push app was left on disk, and whether the janitor reclaims it was not checked. No e2e test. |
| Pipelines | stable | Live Docker test (`internal/pipeline/live_test.go`) and a live e2e run (`test/e2e/pipeline_run_test.go`). |
| Deploy freeze | stable | Live e2e proves a freeze blocks then allows a real deploy (`test/e2e/deploy_freeze_test.go`), documented in `docs/deploy-safety.md`. |
| Post-deploy watch and auto rollback | stable (hard signals), beta (latency signal) | Live e2e on a real Docker engine and real ingress: a 5xx spike and a post-cutover crashloop each roll back to the previous pinned image, recorded in deploy history, the gate timeline, the audit log and a notification, and a healthy release is left alone (`test/e2e/reconcile/deploy_safety_live_test.go`, `deploy_watch_rollback_live_test.go`). The soft p95 latency signal is unit tested only. |
| Feature flags | stable | Live e2e drives create, evaluate with a read-only token, kill switch, rollout, per-app scoping and delete through the API, the real CLI binary and the MCP read tools (`test/e2e/feature_flags_test.go`). Per-app only: no per-environment or attribute targeting (`docs/feature-flags.md`). |
| Forms | stable | Unit tests and the API, doc page [Forms](/forms). Verified: on a real server (2026-12-12), posts gave 303 or 200 JSON, the spam trap and link spam were stored as spam, the rate limit answered 429 with `Retry-After`, invalid fields gave 422, a disallowed origin gave 403 and the CSV export neutralised formulas. Not verified: notification channels, retention deletion, the row cap, the dashboard tab, posts over a public hostname, multipart. |
| Sleep when idle | stable | Unit tests across scheduler, API, CLI and web, and a documented live run against a real Docker daemon and the real ingress (`scripts/verify-sleep-live.sh`, 10 checks: idle stop, wake on request, hold mode, manual wake, fleet counts), plus a run on a 2 vCPU Linux host after an upgrade from 1.6.0. Per app and off by default (`docs/sleep-when-idle.md`). |
| One deploy diff view | beta | Unit tests only (`web/src/lib/deployDiff.test.ts`, `web/src/components/DeployDiffPanel.test.tsx`). The deploy compare page shows image, config and env changes in one card with a jump strip, and never renders a secret, database or vault value. Uses the existing compare endpoint. Not checked in a browser. |
| CI/CD hub (API and page) | beta | Unit tests for the hub API (`internal/api/hub_test.go`, `internal/api/hub_status_test.go`) and web component tests. No e2e test and no run on a real host. |
| Pipeline step cache | beta | Unit tests for keys, hits, restore keys and the pull request read-only rule (`internal/pipeline/stepcache_test.go`) and the API (`internal/api/pipelines_step_cache_test.go`). Not run on a real host. See [Pipelines](/pipelines). |
| Migration verify parity report | beta | Unit tests in `internal/migrateverify` (comparison and probes). No e2e test, and no run against a live Coolify, Dokploy or CapRover source is recorded. See [migration reference](/migration-reference). |
| App export as plain compose | beta | `apps export <name> --format compose` writes docker-compose.yml, .env.example and README.md with no secret values (`cmd/levelrail-cli/apps_export_test.go`, `internal/api/app_export_test.go`). No e2e test. |
| Cutover verifier | beta | Read-only checks for a domain moved onto this server: DNS, proxy, redirect, certificate, HSTS, response and www/apex pair, each with a next step (`internal/cutoververify/verify_test.go`). Runner and readiness tests in `internal/cutover`. No e2e test and no run against a live domain move: pending run. |
| Coolify import during migrate | beta | `migrate coolify` maps applications (HTTP and command health checks, memory and CPU limits, shared custom networks reported), databases, scheduled tasks, backup schedules, S3 destinations and one-click services (staged as compose files). Tests use fixtures (`cmd/levelrail-cli/migrate_coolify_test.go`, `coolify_map_test.go`, `coolify_exit_test.go`). No run against a real Coolify instance: pending run. See [Coolify and Dokploy details](/migration-reference-coolify-dokploy). |
| Vercel cutover runbook | beta | The DNS switch and rollback steps in [Migrate from Vercel](/migrate-from-vercel) are written steps, not code. The emitted `MIGRATION.md` lists per-app follow-ups (ports, repository, secrets), not a cutover checklist. The read-only checks come from the cutover verifier row above. No move run against a real Vercel project: pending run. |
| Vercel platform import | beta | `import platform vercel` reads projects, env keys and domains through the Vercel API, read-only, with a dry run first (`internal/platformimport/vercel_test.go`, fakes only). No run against a real Vercel account: pending run. See [Migrate from Vercel](/migrate-from-vercel). |
| App expiry | beta | Unit tests (`internal/api/app_expiry_test.go`, `internal/rollback/host_app_expiry_test.go`, `internal/store/app_expiry_restore_test.go`). An app can get an expiry date; at expiry it is stopped after a notice. Deletion after a grace period is off by default and never happens when data or dependents are attached. No e2e test and no real-host run. |
| App bundle import | beta | Unit tests (`internal/api/app_import_bundle_test.go`). `apps import-bundle` and a dashboard dialog import an app exported from another instance, with a dry run and size limits. The bundle carries no secrets and replacing an app needs explicit confirmation. No e2e test. |
| Compose apps from git | beta | Unit tests (`internal/api/compose_git_source_test.go`). A push to the configured branch deploys the compose file through the same checks as a pasted one, one at a time per app. Follows the existing compose apps label. |
| SSH deploy key CLI | beta | Unit tests (`cmd/levelrail-cli/apps_git_source_ssh_key_test.go`, `internal/api/git_ssh_key_test.go`). `apps git-source ssh-key show`, `generate`, `rotate` and `delete`, and `apps create` accepts ssh:// repositories. |
| Image size history | beta | Unit tests written (`internal/api/app_image_history_test.go`). Not live tested. See [deploying apps](/deploying-apps#image-size-log-search-and-build-context). |
| Deploy log search | beta | Unit tests written (`internal/api/deploy_log_search_test.go`). Not live tested. |
| Build context warning | beta | Unit tests written (`internal/contextsize/size_test.go`). Not live tested. |
| Quiet apps | beta | Unit tests written (`internal/api/apps_quiet_test.go`). Not live tested. |
| Delivery failure reasons | beta | Unit tests written (`internal/api/delivery_failures_test.go`). Not live tested. |
| Inventory export | beta | Unit tests written (`internal/api/inventory_export_test.go`). Not live tested. |

### Levelrail DB1 Databases

| Area | Label | One-line justification |
| --- | --- | --- |
| MySQL and MariaDB PITR, TLS on new databases | beta | Live e2e through the real API, reconciler and bucket: binlog replay into a new database keeps a row written after the base backup and drops one written after the target (`test/e2e/pitr_mysql_test.go`), and new instances serve the platform certificate while older ones are untouched. One local Docker run, not yet in the nightly lane; DDL inside the replay window is untested. |
| MongoDB backup, verify, restore and TLS on new databases | beta | Live e2e: dump, verify and restore-as-new through the API (`test/e2e/engine_parity_test.go`), and a new instance accepts TLS while an older one does not. Point-in-time restore into a new database from captured oplog: live local mongo:7 test (`internal/backup/mongo_pitr_live_test.go`). |
| Encrypted database dumps | stable | Per-target age sealing of dumps with transparent restore, drill and verify decryption. Unit tests (`internal/backup/encrypted_dump_test.go`, including a case that fails closed without the key) and live Docker tests (`internal/backup/sealed_live_test.go`): a sealed volume backup, destroy, restore and drill, with a damaged object refused on restore, plus a plain Postgres dump drill that refuses a tampered dump. The live tests skip when Docker cannot start the image. Verified: on a real server (2026-12-12), turning encryption on stored a Postgres backup as an age file with no plain SQL, export downloaded it still encrypted, and a clone from that backup restored it with matching row count and checksum. Not verified: restore with a key moved off the server, rotation, importing a dump file, the dashboard. |
| Database explorer (CLI and API) | stable (CLI and API), beta (dashboard) | Unit tests and the API, doc page [Database explorer](/database-explorer). Verified: on a real server (2026-12-12), `databases schema --columns` listed tables, columns, keys and indexes, read only mode rejected a delete, the 1000 row cap reported truncation, a 15 second timeout cancelled a 60 second query, a cell was cut at 64 KiB and audit rows were written. Not verified: the dashboard grid, filters, relationships view and copy as CSV. |
| Database engine parameters | beta | Unit tests (`internal/dbparams/dbparams_test.go`, `internal/api/database_params_test.go`, `internal/reconcile/database/params_rollback_test.go`). Per-engine allowlist with typed values and memory ceilings. Changes are staged and applied after confirmation, and a change that stops the database from starting is rolled back to the previous set. Not run against real engines on a real host. |
| Database report | beta | Unit tests written (`internal/api/database_report_test.go`). Not live tested. |
| Schema export | beta | Unit tests written (`internal/api/database_schema_export_test.go`). Not live tested. See [database viewer](/database-viewer#export-the-schema). |
| Ask a database a question | beta | Unit tests written (`internal/nlquery/service_test.go`, `cmd/levelrail-cli/databases_ask_test.go`). Not live tested with a real AI provider. See [database ask](/database-ask). |
| Terminal session recording | beta | Unit tests written. No real host run. Off by default. See [terminal recording](/terminal-recording). |

### Levelrail BR2 Backups

| Area | Label | One-line justification |
| --- | --- | --- |
| Compose database backups | beta | Proven on a real host (arm64 Ubuntu VM, 2026-11-08) for Postgres: a scheduled backup ran unattended, and a typed-confirm restore took a safety dump first and returned the table to its earlier rows, against a local S3 compatible bucket. MySQL and MariaDB compose services are built and tested only. Unit tests for the endpoints (`internal/api/compose_db_backups_test.go`), the runner (`internal/backup/compose_service_runner_test.go`), the store (`internal/store/compose_service_backup_test.go`) and the dashboard card (`web/src/components/ComposeDbBackupsCard.test.tsx`). No `_live_test.go` covers these paths, and the restore (`internal/api/compose_db_backups_restore_test.go`, `internal/backup/compose_service_restore_test.go`, `cmd/levelrail-cli/app_compose_backups_restore_test.go`) is also unit tested; the real-host run covers Postgres only. See [compose apps](/compose-apps). |
| Standing backup policy for new databases and volumes | beta | Off by default (`backup.auto_protect` plus `backup.auto_protect_target`). Unit tests (`internal/api/backup_autoprotect_test.go`) cover policy off, no target, unknown target, a new database and only newly created volumes. It only adds a schedule on an existing target with the default schedule and bounded retention, never deletes, and writes an audit row. Not run on a real host and no end-to-end test. |
| Saved storage keys for backup targets | beta | A backup target can use a key from a saved connection by reference. Tests cover create, refusals and delete guards (`internal/api/backup_targets_connection_test.go`, `internal/api/connections_compatible_test.go`, `internal/objectstore/storagecreds_test.go`), the CLI (`cmd/levelrail-cli/backup_targets_test.go`) and the dashboard form (`web/src/components/backups/TargetSetupForm.test.tsx`). No e2e test and no run against a real bucket with a borrowed key is recorded. See [reuse a saved storage key](/backups#reuse-a-saved-storage-key). |
| Upgrade restore points and post-upgrade verification | stable | Unit tests (`internal/selfupgrade/restorepoint_test.go`) plus a harness that upgrades the real v0.8.5 to v0.8.8 binaries (last run 2026-10-30, all passed) with seeded data, then checks the restore point, an automatic restore after a failed verification and a refused downgrade (`scripts/upgrade-harness.sh`, `TestReleaseUpgradeHarness`). A populated-database test (`internal/store/migrations_populated_test.go`) seeds a synthetic v0.9.2 SQLite database and checks out-of-order migrations on it; no real production database was used. A second test upgrades v0.8.2 data across real migrations (email providers backfill, spend cap guard mode, migration list, downgrade refusal, automatic restores; `TestReleaseUpgradeSchemaMigration`). A manual `restore-point` across a schema change used to re-migrate the database; that is fixed (commit `a4dc676bb`) with a regression test in `cmd/levelrail/restore_schema_guard_test.go`. A real host run (x86_64 Linux with systemd, 2026-11-20) upgraded a published v1.4.1 install with data to a release candidate and then to a second one: a backup was copied off the host first, the backup restore check passed, a restore point was created, the agent reconnected, and the public routes and containers matched the baseline after each step. On 2026-12-12 two upgrades between development builds on a real test server (vps3) each took a restore point and a pre migration snapshot before the schema changed. Not verified: the forced failed verification restore and the downgrade refusal have only run in the harness, not on a real host; a systemd restart and agent reconnection were not checked in the 2026-12-12 runs; the signature check was skipped for the local candidate. See [Upgrade safely](/upgrade-safely). |
| PITR and database backups (Postgres) | stable | Live e2e restores before a marker row through the real API with an S3 compatible bucket (`test/e2e/pitr_test.go`), plus live Docker dump and restore tests. |
| Rollback with data impact panel | beta | Unit tests only (`web/src/lib/rollbackImpact.test.ts`, `web/src/components/RollbackWithDataDialog.test.tsx`). The dialog compares the release it rolls back to with the live one and lists the image and the env keys and config fields a rollback restores, and what stays as it is. Not checked in a browser or against a real rollback. |
| Rehearsed releases | beta | Unit tests (`internal/policy/rehearsal_test.go`, `internal/api/deploy_policy_rehearsal_test.go`, `internal/api/migration_rehearsal_test.go`). No e2e test and no real host run. The rule is off by default. See [Rehearsed releases](/rehearsed-releases). |
| Volume export and import | beta | `apps volumes export` writes a volume as tar.gz. Import into an empty volume, refusal over a populated one without overwrite, unsafe entry rejection and a size cap are unit tested (`internal/backup/volume_transfer_test.go`), with API and CLI tests (`internal/api/volumes_transfer_test.go`, `cmd/levelrail-cli/apps_volumes_test.go`). No e2e test and no run on a real host. |
| Backup hooks | beta | Unit tests (`internal/api/backup_hooks_test.go`, `internal/backup/quiesce_test.go`). Pre and post backup commands run inside the app container. A failed or timed out pre command aborts the backup, and the post command always runs. No e2e test and no real-host run. |
| Move backup schedules to another target | beta | Unit tests written (`internal/api/backup_target_move_test.go`, `internal/store/backup_target_move_test.go`, `web/src/components/MoveBackupTargetDialog.test.tsx`). Not yet compiled or run, no end-to-end test and no run on a real host. Existing backup copies are not moved. See [move schedules](/backups#move-schedules-to-another-target). |
| Backup coverage days | beta | Unit tests written (`internal/api/database_backup_days_test.go`). Not live tested. See [coverage days](/backups#coverage-days-and-restore-estimate). |
| Restore time estimate | beta | Unit tests written (`internal/api/database_restore_estimate_test.go`). Not live tested. |

### Levelrail DG1 Domains

| Area | Label | One-line justification |
| --- | --- | --- |
| API keys for app domains | beta | Unit tests written. No real host run. See [app API keys](/app-api-keys). |
| Public ACME certificates | beta | One recorded run against a public CA on 2026-10-05 (`docs/acme-verification-runbook.md`) and local CA tests (`internal/ingress/acme_live_test.go`). Real renewal and DNS-01 wildcards are not verified. The default is an internal certificate until ACME is enabled. |
| TLS report | beta | Unit tests written (`internal/tlsreport/tlsreport_test.go`, `internal/api/domain_tls_report_test.go`). Not live tested. See [domains](/domains#check-tls-on-every-domain). |
| Deploy URL copies | beta | Setting that keeps old deploy copies private by default, with an immutable hostname per recent successful deploy (`internal/deployurls/deployurls_test.go`, `internal/api/deploy_url_settings_test.go`, `internal/store/deploy_url_settings_test.go`). No e2e test and no run on a real host. |
| Fallback certificates | beta | Names a public CA can never sign get a certificate from Caddy's internal issuer instead (`internal/ingress/acme_fallback.go`, `acme_fallback_test.go`). A Docker-gated live test exists (`acme_fallback_live_test.go`, skipped in short mode). Against a live CA: pending run. |
| Ingress abuse defense | stable | Unit tests in `internal/abuse` (rate limit, deny lists, modes, replay, fail open). A live test boots the embedded proxy with the abuse handler and checks that enforce answers 429 with `Retry-After` (`internal/ingress/abuse_live_test.go`, skipped under load). Limits are runtime settings (`abuse.*`) read by the policy API and the ingress limiter, so a saved value takes effect on the next policy save and proxy refresh (unit tested, not run against live traffic). See [ingress abuse defense](/abuse-defense). Verified: on a real server (2026-12-12), enforce mode at 5 requests per second answered 46 of 60 quick requests with 429 and `retry-after`, the counters matched the tally, and another client was not affected. Not verified: deny CIDR and User-Agent lists, log only replay, behaviour behind a proxy or the tunnel, the dashboard card. |
| Per-domain proxy tuning | beta | Unit tests (`internal/ingress/domain_tuning_test.go`, `internal/api/domain_tuning_test.go`, `cmd/levelrail-cli/domains_tuning_test.go`). Presets for APIs, uploads, live streams and websockets with bounded timeouts, and a degraded status when the ingress rejects a tuned config. Not run against live traffic. |
| Wildcard preview domains | experimental | Unit and API tests for the `previews.domain*` settings, host assignment, the setup, status and check endpoints, the wildcard certificate subject, the CLI (`levelrail-cli domains preview-domain`) and the dashboard card, all against fake DNS providers and a fake ACME issuer. Not yet proven with a real wildcard certificate and a real DNS provider. Off while `previews.domain` is empty. See [preview domains](/preview-domains). |
| Domain Connect one-click DNS | experimental | Unit and API tests for discovery, the guarded fetcher, flow state, the start, return and status routes, the CLI (`levelrail-cli domains connect`) and the audit rows, all against a fake provider. The flow is unproven on a real DNS provider, and the signer service is not deployed. Off while `domainconnect.enabled` is false. See [domains and ingress](/domains-and-ingress). |

### Levelrail PT1 Tunnels

| Area | Label | One-line justification |
| --- | --- | --- |
| [Cloudflare Tunnel](/cloudflare-tunnel) | hide-behind-flag | Reconciler, API and CLI unit tests, no e2e and no real Cloudflare account run. No experimental switch any more; off until a token is set. The label changes after a real account test. |

### Levelrail LB1 Balancer

| Area | Label | One-line justification |
| --- | --- | --- |
| Split testing on static sites and image resize | beta | Unit tests: `internal/splittest/static_test.go`, `internal/staticroutes/imageresize_test.go`, `internal/ingress/static_image_test.go`. On a real host (2026-11-20) a split on a static site worked and a resized image was served at the requested width, not upscaled past the original, with bad width values and non-images returned unchanged. A split on a static site needs an explicit domain, with only the automatic host the start call answers 409. No e2e test. See [Split testing](/split-testing) and [Pages](/pages). |
| Load balancer | hide-behind-flag | Live e2e with real traffic and drain (`test/e2e/loadbalancer_test.go`), but gated behind `load-balancer` and not exercised across real hosts. |

### Levelrail NC2 Nodes

| Area | Label | One-line justification |
| --- | --- | --- |
| Automatic cleanup (janitor) | beta | Unit tests for every stage and safety rule, API test, CLI, MCP read tool, doc page (`docs/janitor.md`). On a real host (2026-11-20) the default action after an upgrade was checked: it now removes instead of previewing, orphan volume deletion stays off, and a run with free space above the budget removed nothing. Remaining gap: no run with the disk actually under pressure, and the remote node path is not yet run on a real host. Kept beta (2026-12-12 real server run): only build cache removal was proven, and the preview and `--yes` of a node cleanup disagreed. Not verified: dangling images, stopped container removal, orphan volume quarantine, the dashboard. |
| Resilience check (data plane without the control plane) | beta | Proven in tests: route table keeps answering through a stalled control plane, sealed snapshot restores with the database down, the dry run flags stale or corrupt snapshots. New containers use restart policy `unless-stopped` (setting `containers.restart_policy`; older ones keep `no` until redeployed), proven on a real reboot (2026-11-20): after a host reboot all 19 containers on the test host were running again, 9 through the engine restart policy and 10 managed databases started by the reconciler (they had policy `no` then). New managed databases are now created with `unless-stopped`, and running ones are switched in place on the next reconcile pass without a restart (proven with a fake runtime). Re-run on a real host on 2026-12-09: after a full reboot a managed Postgres on the new policy and a running app came back, and a stopped app stayed stopped. A SIGKILL of a single replica under light traffic gave about 1.2 seconds of failed requests before the restart policy recovered it. A kill under heavy load is not proven. Agents do not buffer telemetry (it stays node local, size not reported). |
| Docker engine version check (`docker_version`, doctor) | beta | Unit tests (`internal/api/doctor_docker_version_test.go`) cover a warning below the minimum major (default 24, set by `APP_READINESS_MIN_DOCKER_MAJOR`), and unknown on Podman or when the version cannot be read. Wired into the doctor checks in `internal/api/doctor_engine.go`. No live run on a real engine: pending run. |
| Node capacity guardrails | beta | Unit tests for thresholds and for preview-then-confirm cleanup against a fake Docker client (rollback images and volumes untouched). Cleanup also runs on remote nodes whose agent advertises `node_cleanup` (unit test of the agent op, not yet run against a real remote host); older agents monitor and block only. No live disk-fill run yet. |
| Cleanup center | stable | Unit tests per target and the API and CLI, doc page [Cleanup center](/cleanup-center). Verified: on a real server (2026-12-12), `cleanup list` showed 22 targets, a preview matched the real run (2 rows, 4096 bytes), an audit log retention under 90 days was refused with 400, and runs appeared in history. Not verified: changing retention or mode, event webhooks and failure notices, the row cap, the dashboard. |
| Multi-cloud node onboarding | beta | Unit tests for metadata parsing (fake servers per provider), preflight judging, provider and zone spread, API, CLI, MCP read tool and dashboard; the two-Docker-daemon join test also checks preflight facts and label hand-off. No real cloud metadata endpoint and no real WAN mesh have been exercised. See [add a node anywhere](/add-node-anywhere). |
| Cloud provider plugins | beta | Plugins that create and delete servers at providers that are not built in. Needs the experimental `plugins` feature and plugin egress mode `proxy`. Tests cover manifest and install rules (`internal/plugin/cloud_provider_test.go`) and the lifecycle against a fake cloud (`internal/plugin/fakecloud_host_test.go`), plus tests beside each plugin in `plugins/`. No run against a live cloud account is recorded. See [multi-cloud provisioning](/multi-cloud-provisioning). |
| Provider hubs | beta | Per-provider pages with accounts, servers, spend and actions. API tests (`internal/api/aws_hub_test.go`, `internal/api/digitalocean_hub_test.go`, `internal/api/hetzner_hub_test.go`, `internal/api/node_provider_hub_test.go`) and web component tests (`web/src/components/providerHub/ProviderHubPage.test.tsx`, `HubActions.test.tsx`). No e2e test and no run against a real provider account is recorded. |
| Multi-node and WireGuard | beta | Opt-in node failure policy (fakes only, no real hosts). Join flow verified locally across two real Docker daemons (enrollment, cordon, drain with real container relocation); the WireGuard mesh itself is still unverified, and cross-host remote transport has only the two-node replica spread run (see Replica spread). |
| Server links | beta, off by default | Link two Levelrail servers and share read-only project status. Needs the decision engine on a Linux server. Tests use a fake link process (`internal/api/server_links_test.go`, `internal/link`, `cmd/levelrail-cli/server_links_test.go`). No e2e test. See [server links](/server-links). |
| One image for Intel and ARM servers | beta, off by default | Per-app build setting, needs the built-in registry. Tests use a fake registry and fake builders (`internal/build/multi_platform_test.go`) and a fake node (`internal/agent/image_rename_test.go`). Not run on real servers of both CPU types yet. Doc: [Build center](/build-center#one-image-for-intel-amd-and-arm-servers). |
| Buildah on nodes | hide-behind-flag | Unit tests (`internal/build/buildahdriver/driver_test.go`) and placement by driver (`internal/build/placement_driver_test.go`). Run once, rootless with buildah 1.42.1, on one Lima VM. Not run on remote hosts, rootful, with a registry push or for multi-platform images. |
| Chaos test matrix | beta | Fast tests on fake Docker and agent clients (`test/chaos`, `internal/reconcile`) plus live tests against one local Docker daemon (`test/e2e/reconcile/chaos_live_test.go`). Faults are injected at the runtime boundary: dockerd is not stopped and no real disk is filled. Disk full under the Caddy certificate store and the backup writer is a refusal-side case (`TestChaos_FullDataVolumeUnderCertStoreAndBackupWriter` in `test/chaos/chaos_test.go`). Not run on a real host. See [chaos test coverage](/chaos-coverage). |
| Deferred boot stages | beta, off by default | Unit tests (`cmd/levelrail/boot_deferred_test.go`). Runtime setting `boot.deferred_stages`, default `false`, read at start. When on, the heartbeat, dynamic DNS, monitors and disk history start after the HTTP listener is up, and `GET /readyz` lists the stages still pending. See [runtime settings](/runtime-settings). |
| OS updates on other servers | beta | Off until a root user turns it on for each server. Unit tests written (`internal/api/node_patch_remote_test.go`, `internal/agent/host_patch_test.go`). Not yet compiled or run, no end-to-end test and no run on a real host. See [other servers](/server-patching#other-servers). |
| OS updates on several servers, one at a time | beta | Stops at the first failure, the control plane host goes last. Unit tests written (`internal/api/node_patch_batch_test.go`, `web/src/components/nodes/PatchServersDialog.test.tsx`). Not yet compiled or run, no end-to-end test and no run on a real host. See [several servers](/server-patching#several-servers-one-at-a-time). |
| Hardware health on every server | beta | Unit tests written (`internal/agent/hardware_report_test.go`, `internal/api/node_hardware_test.go`, `internal/attention/node_hardware_test.go`). Not yet compiled or run, no end-to-end test and no run on a real host. |

### Levelrail P2 Placement

| Area | Label | One-line justification |
| --- | --- | --- |
| One-shot and scheduled jobs | beta | API unit tests (`internal/api/jobs_test.go`, `jobs_oneshot_test.go`); no e2e test and no run on a real host. See [jobs](/jobs). |
| Autoscaling (Resources > Scale) | stable (one node) | Unit tests for the decision and controller (`internal/autoscale/decide_test.go`, `controller_test.go`), API (`internal/api/autoscale_test.go`, `autoscale_signals_test.go`), store, CLI (`cmd/levelrail-cli/apps_autoscale_test.go`) and the web panel (`web/src/components/AppScalePanel.test.tsx`, `autoscale/AutoscaleForm.test.tsx`). Docs: `docs/autoscaling.md`. Verified: on a real single node server (2026-12-12), a memory policy scaled an app from 1 to 2 replicas within 30 seconds, held at the maximum with a recorded reason, refused a manual scale while managed, and scaled back from 2 to 1 after the stabilization wait. Not verified: CPU and request metrics, spend cap pause, schedules, multi node, the dashboard card, the default 5 and 10 minute waits (shortened by flags). |
| Replica spread (`placement.replica_spread`) | experimental | Unit tests with fake runtimes cover per-node controllers, merged status, persisted cleanup and the cross-node cutover gate (the old release stays until every node reports the new one healthy, and a failed node rolls the new replicas back). Off by default. Run for real on 2026-12-09 on two joined agent nodes (one on a separate cloud host): replicas spread over both, and with one node's agent frozen a redeploy updated the healthy node within 15 seconds while the old release stayed as the rollback target, then the frozen node caught up after it resumed. Nodes joined with a token have no address, so traffic to a replica on another node has no path without the mesh. No fence refusal proof yet. |
| Per-job retry and cancel, job placement | beta | Unit tests for reopen, refusals and cancel (`internal/pipeline/retry_test.go`), placement (`internal/pipeline/placement_test.go`) and the routes (`internal/api/pipelines_test.go`). Not run on a real host. See [Pipelines](/pipelines). |
| Scheduled app restarts | beta | Unit tests (`internal/api/scheduled_restarts_test.go`). Cron or interval schedule with a minimum gap; protected, frozen, stopped or deploying apps are skipped. Setting a schedule needs deploy access. No e2e test. |
| Job guard rails | beta | Unit tests (`internal/scheduledtask/guards_test.go`, `internal/store/scheduled_task_guards_test.go`, `internal/alerting/job_failing_test.go`). Overlap policy (allow, skip, queue one), timeouts, run retention and a failing-job alert, in the job editor. Follows the existing jobs label. |

### Levelrail SK1 Secrets

| Area | Label | One-line justification |
| --- | --- | --- |
| Scan gate fail closed (`supply_chain.gate_on_scan_failure`) | experimental | Unit tests for scanner error, timeout and unreadable report under `closed`, the override and the legacy env seed (`internal/supplychain/gate_closed_test.go`). Off by default (`open`). Dashboard control beside the scan gate (`web/src/components/ScanFailurePolicy.test.tsx`), not checked in a browser. No e2e test and no run on a real host. See [supply chain](/supply-chain). |
| Env contract | beta | Unit tests for rules, the check and seeding (`internal/envrules`, `internal/envcontract`, `internal/api/env_contract_seed_test.go`). The contract is checked before deploy and on the env write paths: env apply, merge, revision restore, secrets, app update, vault env, connections and rollback to a release (`internal/api/env_contract_write.go`). An IaC apply goes through those app routes (`internal/api/iac_env_contract_test.go`). Automatic rollbacks are not checked, on purpose. See [Env contract](/env-contract). No e2e test and no run on a real host. |

### Levelrail I2 Incidents

| Area | Label | One-line justification |
| --- | --- | --- |
| App health and advisory alerts | beta | Unit tests in `internal/alerting/app_health_test.go`. An alert fires when an app fails its health check and when a running image matches an advisory. On a real host an `app_unhealthy` alert fired about 10 s after the app became unhealthy and resolved about 47 s after the fix. Gap: that run had no notification channel attached, so delivery was not exercised, and the advisory alert has no real host run. See [Alerts](/alerts). |
| Status page incident templates | beta | Unit tests in `internal/api/status_page_templates_test.go` for saving and reusing incident templates. Gap: no e2e test, no real host run. See [Status page](/status-page). |
| Project scoped notification channels | beta | Unit tests in `internal/api/notification_channel_project_test.go` for limiting a channel to one project's apps. Gap: no e2e test, no real host run, and the vendor channel caveats in the rows below still apply. |
| Notification channels: generic webhook and email over SMTP | stable | Live e2e against a local receiver and a local SMTP server: delivery, retry of a transient failure and delivery history (`test/e2e/notification_channels_test.go`). Both are open protocols with no vendor account, so a local fake exercises the real contract. |
| Notification channels: 15 vendor kinds and browser push | beta | Slack, Discord, Telegram, Pushover, PagerDuty, Teams, Resend, ntfy, Gotify, Mattermost, Lark, Rocket.Chat, Opsgenie, Webex and Google Chat now have e2e against local fakes that check each vendor's documented payload shape and auth header. No real vendor has accepted a send, so they stay beta. Browser push is tested with a recording sender only. |
| Status page | stable | Live e2e enables, authors and serves it publicly (`test/e2e/status_page_test.go`). Off until enabled. |
| Resource advisor | stable (findings and preview), beta (apply and automatic apply) | Unit tests for every rule and threshold in `internal/resourceadvisor` and API tests for apply, dismiss and snooze; CLI and MCP read tool; dedicated doc page. Behind the `resource-advisor` toggle, off until idle cost is measured. [Resource advisor](/resource-advisor) Verified: on a real server (2026-12-12), findings matched `docker stats` for running apps, new apps showed "not enough data", apply without `--yes` changed nothing, and dismiss, snooze and restore worked. Not verified: `apply --yes`, automatic apply, database sizing, savings with node prices, the dashboard. |
| Email providers: primary and backup failover, branding, credential reveal | beta | Unit tests for the provider registry, retry and failover matrix (`internal/email/failover_test.go`). No email provider test in `test/e2e`, and no live provider account has been exercised. See [email notifications](/email-notifications). |
| Traffic export | stable (webhook), beta (PostHog, OpenTelemetry) | Unit tests in `internal/trafficexport` (pipeline, sinks, visitor identity). See [traffic export](/traffic-export). Verified: on a real server (2026-12-12), a webhook sink received a test record and ndjson records with the auth header, with no IP, cookie, query or user agent by default, and the opted in fields appeared with the IP truncated; a stopped listener showed the last error and failed counter. Not verified: PostHog and OpenTelemetry sinks, queue drop under load, private target refusal. |
| Traffic analytics (request classes, Top pages) | beta | Unit tests for the classifier (`internal/trafficclass`), the edge handler and rollups (`internal/ingress/traffic_class_test.go`), the store, the API (`internal/api/app_visitors_test.go`) and the CLI (`cmd/levelrail-cli/apps_visitors_test.go`), plus web component tests. Behind the `traffic-analytics` toggle, off by default. No e2e test and no run on a real host. [Traffic analytics](/traffic-analytics) |
| Visitors (people and sessions) | beta | Counted at the ingress (`internal/ingress/visitors.go`) and unit tested (`internal/ingress/visitors_test.go`, `internal/api/app_visitors_test.go`). Not run against live traffic. |
| HTTP access log search | beta | Unit tests (`internal/ingress/access_log_search_test.go`, `internal/api/access_log_search_test.go`, `cmd/levelrail-cli/logs_access_test.go`). Search the proxy request log by status, host, path and time from the dashboard, CLI and API, limited to the apps the caller can read. No e2e test. Search viewer filtering stays unverified (2026-12-12): no viewer token could be minted, so the CLI search results were checked only as a root caller. |
| Monitor pause and resume | beta | Unit tests (monitor PATCH audit row in `internal/api/monitors_test.go`, CLI command tree entries). Pause and resume from the CLI and dashboard. |

### Levelrail CT1 Costs

| Area | Label | One-line justification |
| --- | --- | --- |
| Spend caps | beta | Arithmetic on measured egress and cost. Unit tests in `internal/spendcap` (controller, guard mode, override) and `internal/spendguard`. No e2e test and no run against real traffic or a real bill. `pause` serves a maintenance response and does not stop containers unless the `spend.pause_stops_apps` setting is on (off by default). See [spend caps](/spend-caps). Kept beta (2026-12-12 real server run): throttle and pause on an egress budget worked and lifted within 8 seconds, but the `block_deploys` refusal was not proven. |
| Spend budget lock | beta | A monthly limit on the cloud servers Levelrail creates. Unit and API tests cover enforcement, scopes, concurrent creates, the create rate limit, audit rows and root-only writes (`internal/spendguard/guard_test.go`, `internal/api/spend_budget_test.go`), with web component tests for the provider hub budget bar (`web/src/components/providerHub/ProviderHubPage.test.tsx`). No e2e test and no run against a real cloud account is recorded. See [spend budget lock](/spend-budget-lock). |

### Levelrail IA2 Approvals

| Area | Label | One-line justification |
| --- | --- | --- |
| CI OIDC deploy trust (GitHub Actions, GitLab CI, CircleCI) | beta | Unit tests only for all three providers (`internal/api/ci_oidc_test.go`, `ci_oidc_gitlab_test.go`, `ci_oidc_stack_provider_test.go`). No e2e test and no run against a real CI provider. See [use any CI](/use-any-ci). |
| Deploy approvals | stable | Live e2e proves a second user's approval is the only thing that cuts over (`test/e2e/protected_environment_test.go`). |
| IAM | stable | Broadest unit coverage in the repo, plus live e2e where a deny policy blocks a real action and a token allow policy scopes one (`test/e2e/iam_policy_enforcement_test.go`). |
| Account recovery | beta | Recovery status, a test email to your own address and an inbox reminder. Unit and API tests (`internal/authrecovery/recovery_test.go`, `internal/api/account_recovery_test.go`) and web component tests (`web/src/components/security/AccountRecoveryCard.test.tsx`, `web/src/components/dashboard/RecoveryChip.test.tsx`). No e2e test and no run on a real host is recorded. See [account recovery](/account-recovery). |
| SAML single sign-on and SCIM provisioning | beta | Built on the sign-in library, behind the `saml-scim` feature toggle, off by default. SAML was run against Keycloak 26.0.8 and SimpleSAMLphp 1.15 and generic OIDC against Keycloak 26.0.8 in a local lab (2026-10-20, `scripts/sso-lab.sh`). Not tested against Okta or Entra ID. See [Identity and access](#identity-and-access). |
| Deploy policy rules: latest tag, digest pin, resource limits, recent backup | beta | Table unit tests per rule in `internal/policy/policy_test.go` and `internal/policy/backup_test.go`, plus an API test that refuses a deploy of an app with a volume and no backup and allows it after a successful one (`internal/api/deploy_policy_backup_test.go`). All are off until a mode is set. The backup rule has not run on a real host. No run against a live control plane. [Deploy policies](/deploy-policies) |
| Per-token allowed networks | beta | API tests for IPv4, IPv6 and v4-mapped addresses, spoofed `X-Forwarded-For` from an untrusted peer and a trusted proxy, rotation keeping the list, the session-only update route, the Basic-auth password path used by Loki, a limited token refused when minting a session link, and a store error failing closed (`internal/api/token_networks_test.go`). Empty list means any address. No e2e test, no run behind a real reverse proxy. [Token expiry and rotation](/token-expiry-and-rotation) |
| Emergency lock | beta | API tests for root-only access, typed confirmation, reason and step-up on both lock and unlock, other sessions and tokens ending while the acting session stays, CI exchange and owner-less tokens revoked while the control plane's own short-lived tokens stay, a 207 with failure counts and an audit row on partial failure, and deploy-shaped paths refused with 423 (create app, image update, IaC apply, stack apply, saved overrides, webhook pushes refused rather than held) in `internal/api/emergency_lock_test.go` and `emergency_lock_paths_test.go`, plus the freeze check in `internal/deploy`. The host `emergency-unlock` command has no test and was never run on a real host. Deploys queued before the lock run after the unlock. The dashboard has a lock and unlock card under Security, Policy and a banner while locked (component tests in `web/src/components/security/`, not yet checked in a browser). No `levelrail-cli` verb. [Emergency access](/emergency-access) |
| Required approvers | beta | Unit tests (`internal/api/deploy_approvers_test.go`). Protected environments can require N distinct approvers; the requester never counts and each vote is rechecked at release. Extends the deploy approvals row, which has the live e2e (`test/e2e/protected_environment_test.go`); the N-approver rule itself has no e2e test. |
| Approval step-up | beta | Approving or rejecting a deploy, including batch approvals, asks for a fresh sign in check, and each batch row is decided on its own visibility check. API tests `TestDeployApprovalDecisionNeedsStepUp`, `TestBatchApprovalNeedsStepUpForEveryApp` (`internal/api/deploy_approvals_step_up_test.go`). Independent security review passed. API tokens are exempt in 2.0. |
| Project access and guest isolation | beta | Project routes check the caller's project access: 83 routes sit behind one wrapper and a static registration check fails when a new write route skips it (`internal/api/project_route_access_test.go`). A guest with granted projects cannot read apps, databases, environments, pipelines or topology of other projects. App import is limited to the caller's projects (`internal/api/app_import_project_scope_test.go`). Independent security review passed on each change. Guest offer card checked on a real server. |
| Agent token read classification | beta | Every GET route is classified for agent tokens: dashboard-only reads are refused, open reads must be read, sensitive read or public, and alert history for agents hides apps and production databases they cannot reach (`internal/api/agents_reads_test.go`). Independent security review passed. |
| Alert action links | beta | A used link stays spent across a restart (spent ids are stored), a busy store answers try again instead of accepting the link, and the prune window tolerates clock drift between nodes (`internal/alerting/action_links_test.go` `TestActionLinksSpentSurvivesRestart`, `internal/api/action_links_unavailable_test.go`, `internal/store/action_link_spent_test.go`). Independent security review passed. |
| Volume wipe | beta | Wipes a stopped app's volume only with the typed name and a fresh sign in check. Protected environments, protected and mail volumes are refused, the grant is single use, and every refusal is audited (`internal/api/volume_wipe_test.go` `TestVolumeWipeGuards`, `TestVolumeWipeSucceedsOnceAndConsumesStepUp`, `TestVolumeWipeRefusals`). Grow answers 409 with the reason for local volumes. Independent security review passed. |

### Levelrail IR1 Images

| Area | Label | One-line justification |
| --- | --- | --- |
| Supply chain | stable | Live e2e proves the gate blocks and an override works through the real API (`test/e2e/supply_chain_test.go`). SBOM and scan stay off by default (`docs/supply-chain.md`). |
| CVE exceptions on the scan gate | experimental | Unit tests for an excepted critical passing and being recorded, expiry blocking, validation and per-app isolation (`internal/supplychain/exceptions_test.go`) and the API with audit events (`internal/api/supplychain_exceptions_test.go`). Nothing exists until an operator adds one. Dashboard panel to list, add and remove (`web/src/components/SupplyChainExceptionsPanel.test.tsx`), not checked in a browser. No e2e test, no CLI verb yet and no run on a real host. See [supply chain](/supply-chain). |
| Scheduled rescan of running releases (`supply_chain.rescan_hours`) | experimental | Unit tests with a fake scanner for off by default, the host-busy skip, the per-pass cap, serving release only, new criticals reported and cleared by a redeploy (`internal/supplychain/rescan_test.go`) and the `vuln_new_critical` alert evaluator (`internal/alerting/vuln_watch_test.go`). Off by default. The Supply chain card on an app edits the rescan setting, the per-pass cap and the image SBOM switch (web unit tests with mocked responses, not checked in a browser). No e2e test and no run on a real host. See [supply chain](/supply-chain). |
| Scanner image pinned by digest | experimental | Unit tests that the defaults carry `@sha256:` and that the doctor `scanner_image` check warns, not fails, on a bare tag (`internal/supplychain/config_digest_test.go`, `internal/api/doctor_scanner_image_test.go`). Digests were read from the registry, not pulled and run on a real host. |
| Helper and agent images pinned by digest | beta | Helper images pull by pinned digest, and nodes added over SSH pull the agent image by digest, keeping foreign refs unchanged (`internal/sshprovision/pin_flow_test.go`, `internal/sshprovision/agent_image_test.go` `TestAgentImagePinsAPIChosenImage`, `TestAgentImageKeepsForeignRefs`). Independent review passed. |
| ko driver | hide-behind-flag | Unit tests against a fake binary only (`internal/build/kodriver/driver_test.go`). No real host run. |
| Elastic build runners | hide-behind-flag | Unit and API tests against a fake provisioner only (`internal/api/build_runners_elastic_test.go`, `internal/api/build_runners_worker_test.go`). Off by default and dry run by default. No real cloud account has been used, so no runner has been created or destroyed on real infrastructure. |
| Build cache quota | beta | Unit tests (`internal/build/app_cache_quota_test.go`, `internal/api/build_center_cache_quota_test.go`). Per-app quota with a reclaim report in the build center and CLI verbs. No e2e test and no real-host run. |
| Git submodules and LFS in builds | beta | Unit tests (`internal/sourcecache/submodules_test.go`). Push-deploy builds can fetch submodules and LFS objects over https only, with size, depth and host limits as runtime settings. Not run against a real repository host. |
| Persistent build settings | beta | Unit tests (`internal/store/app_build_settings_test.go`, `internal/api/apps_build_settings_test.go`, `cmd/levelrail-cli/apps_build_settings_test.go`). Per-app builder, Dockerfile path, target stage, no-cache and Railpack provider pin, in the dashboard, CLI and API. Held deploys keep the settings they were approved with. No e2e test. |

### Levelrail AC1 Catalog

| Area | Label | One-line justification |
| --- | --- | --- |
| Template upgrades fleet view and bulk low risk upgrade | beta | `GET /api/v1/template-upgrades` and `POST /api/v1/template-upgrades/bulk` (dry run by default, confirm token, app cap, freeze, emergency lock and deploy policy gates, per-app audit rows). Tested through the router (`internal/api/template_upgrade_fleet_test.go`) with a fake template; the apps start and then roll back because no runtime is attached. Not run against real containers. |
| Templates | stable | Catalog entries (the generated count is in the [catalog](/template-catalog)). Unit tests check shape and unique IDs, and there is a local deploy smoke (`docs/templates-status.md`). 346 entries have a recorded real-engine pass and 228 are marked preview, with no recorded pass yet (see the [catalog](/template-catalog)). Verified on a real host: on 2026-12-12 the OpenClaw template deployed healthy and the Hermes template ran on a test server (vps3), both bound to 127.0.0.1 only. Not verified: most catalog entries have no recorded real-engine pass, so a preview entry can fail to start, and the catalog is not tested on every architecture. |
| Plugin outbound host enforcement | beta | Enforced by default (`plugins.egress_mode` is `proxy`, live setting). Unit tests in `internal/plugin` (sidecar start, fail closed with no image, mode resolution, network replacement) and `internal/plugin/egress` (policy, proxy, counters). Not yet run on a real host with a real plugin. An explicit `open` opts out. See [plugins](/plugins). |
| Templates added in 0.9.0 | beta | Observability, mail, self-hosted app, database and data store templates in `internal/catalog`, checked by the catalog tests (`internal/catalog/catalog_test.go`). They are not in the recorded 2026-10-25 deploy smoke, so each one is unproven on a real host. |

### Levelrail SA1 Stacks

| Area | Label | One-line justification |
| --- | --- | --- |
| Platform as code (iac) | stable (CLI diff, apply, export), experimental (behind the `iac` flag) | Live e2e covers export, plan and apply (`test/e2e/iac_apply_test.go`), but the apply path changes many resources in one run and stays gated behind `iac`. Verified: on a real server (2026-12-12), `diff` exit codes 2 and 0, schema errors with file and line, `apply` creating a project and a healthy app, an env change rolling a new container, `export` round tripping with an unchanged diff, and `apply --source --prune` removing a managed app. Not verified: stacks, databases and cloud kinds, git sync, the GitHub Action, importers, secret references, deleting without `--source`. The canvas stays beta. The `iac` toggle is on by default since this release; a Settings choice, on or off, always wins. |
| TypeScript IaC package (`@levelrail/iac`) | experimental | Unit tests in `sdk/iac-typescript` (golden YAML, byte-stable synth, guards) and a Go parity test (`internal/iac/sdk_golden_test.go`) that parses and builds the goldens with the real parser. Not published, no CLI verb, no run against a live control plane. [IaC in TypeScript](/iac/typescript) |
| Database backup schedules in IaC | experimental (behind the `iac` flag) | Unit tests in `internal/iac/database_backup_test.go` (plan, apply, idempotent replan, unknown target, invalid cron, export) against the in-memory fake. Not run against a live control plane. [IaC resources](/iac/resources#database) |
| Apps built from a repository in IaC (`spec.source`) | experimental (behind the `iac` flag) | Unit tests in `internal/iac/app_source_test.go` (create, first build, repository change, refusals, export then empty plan) against the in-memory fake, and `internal/api/iac_source_access_test.go` for the caller checks. No build and no run against a live control plane. Vault references, GPU requests, the pre-deploy snapshot policy and database placement in files have the same unit level tests. [IaC resources](/iac/resources#build-from-a-repository) |
| Saved IaC plans (`apply --dry-run --out`, `apply --plan`) | experimental (behind the `iac` flag) | CLI unit tests in `cmd/levelrail-cli/apply_plan_file_test.go` against a fake control plane (no secrets in the file, 0600, stale and tampered refusals, flag rules). The hash check on the server is the existing one; no run against a live control plane. [How apply works](/iac/how-it-works#saved-plans) |
| Deploy policy in IaC plans and apply writes | beta | `diff` and `apply --dry-run` report deploy policy findings for new apps and image changes (warn as a warning, enforce as an error item), and plain app create or image change over the API now runs the same gate, which closes a bypass where apply-driven image changes skipped policy. Tests in `internal/api/deploy_policy_iac_test.go` against the in-memory router. A plan for an app built from a repository checks every rule except those on the image itself. Config changes other than the image, and git builds, are still not gated on that path. No run against a live control plane. [Deploy policies](/deploy-policies) |
| IaC overlays (`apply --overlay`) | experimental (behind the `iac` flag) | CLI unit tests in `cmd/levelrail-cli/apply_overlay_test.go` (merge by kind and name, list replace, null removal, unknown target, placeholders). Client side only, no run against a live control plane. [Templates](/iac/templates#overlays) |

### Levelrail PN1 Networks

| Area | Label | One-line justification |
| --- | --- | --- |
| Private networks | beta | Unit tests (`internal/privnet/privnet_test.go`); containers of a compose app share one by service name (see [compose apps](/compose-apps)). No cross-node e2e and no real host run. See [private networks](/private-networks). |

### Levelrail OB1 Buckets

| Area | Label | One-line justification |
| --- | --- | --- |
| Log archive | stable (manual dump), beta (scheduled archive and retention) | Unit and e2e tests (`test/e2e/log_archive_test.go`), dedicated doc page (`docs/log-archive.md`). Verified: on a real server (2026-12-12), `logs dump --wait` to a bucket on the built in storage wrote a gzip NDJSON object, fetched back with the marker lines present and the documented shape. Not verified: the scheduled tick, retention deletion, the dashboard. The built in storage cannot be picked directly as a target, it needs a custom destination, so see [log archive](/log-archive). |

### Levelrail OC1 Console

| Area | Label | One-line justification |
| --- | --- | --- |
| AI assistant (MCP server) | beta | 378 tools in toolsets an agent enables on demand (exact, generated numbers on the [MCP tool surface](/mcp-tool-surface) page), 31 test files in `internal/mcptools`. One local end-to-end run on 2026-11-29 (see the AI assistant section), no run on a real host. Kept beta (2026-12-12): server and mode gating were verified on a real server (read only lists 15 tools and refuses write tools, standard adds 4 write tools), but the refusal of a write by a read token was not proven and no real MCP client app was tested. |
| AI assistant (in-app chat) | beta (behind the `ai-chat` toggle) | Tested against fake Anthropic responses only (unit, plus a real-HTTP e2e session lifecycle test with a fake provider); `docs/ai-assistant-chat.md` now documents it. |
| AI models (GPU) | hide-behind-flag | Needs NVIDIA hardware, every test uses fakes, docs state v1 scope is NVIDIA on Linux only. |
| Canvas | beta | Visual project editor behind the `canvas` toggle, off by default. Unit and component tests only (`web/src/lib/canvasDraft.test.ts`, `web/src/components/canvas/canvas.test.tsx`); it reuses the platform-as-code plan and apply, so it also needs `iac` on. An e2e (`test/e2e/canvas_test.go`) drives draft files, plan, apply, audit and the viewer and flag-off refusals over real HTTP with no container engine; browser walks on a real server (2.0 build, December 2026) passed for the wall changes view at 390 px and the guest offer card. Compose paste, saved views and templates on an empty map ran only against a local dev server. [Canvas](/canvas) Kept beta. |
| Fleet map and leadership views | beta | Every project on every server, with failure what-ifs, move follow and cancel, and private network lines. Unit and component tests only (`web/src/components/fleetMap/FleetMap.test.tsx`, `web/src/components/canvas/zones/areaFailure.test.tsx`). Not checked on a real multi-server host. [Canvas](/canvas) |
| Fleet summary API and CLI | beta | `GET /api/v1/fleet/summary` and `levelrail-cli fleet summary`. Unit tests only (`internal/api/fleet_summary_test.go`). No run on a real host. [API reference](/api-reference) |
| CLI console | beta | Unit tests for the line parser, command policy, redaction and runner, API tests for the gate order, step-up, rate limit and token revocation. Behind the `cli-console` toggle, off by default. No e2e test and no run on a real host. [CLI console](/cli-console) Kept beta (2026-12-12): it needs a dashboard sign in, step up and a browser WebSocket, so only the step up refusal for API tokens was seen on a real server. |
| Dashboard first-run checklist | beta | Unit tests only (`web/src/lib/firstRunChecklist.test.ts`, `web/src/components/dashboard/FirstRunChecklist.test.tsx`). Before the first app, the dashboard lists the deploy, domain, backup and alert steps from the real setup guide, and Hide uses the guide's own hide switch. Not checked in a browser or on a real host. |
| First-run setup (onboarding) | beta | Full-screen setup for a new account. API and component tests (`internal/api/onboarding_test.go`, `internal/setupguide/setupguide_test.go`, `web/src/components/onboarding/OnboardingFlow.test.tsx`). No e2e test. See [getting started](/getting-started). |
| Launcher | beta | One tile per app with its status and an Open button. Component test only for the tile (`web/src/components/launch/LaunchTile.test.tsx`). No e2e test. See [launcher](/launcher). |

## Stable criteria per row

A row becomes stable only when its evidence is linked here. The bar by kind of row:

| Row kind | Evidence needed for stable |
| --- | --- |
| Any row | Unit tests, a doc page, and a live end-to-end test or a documented live run, as in the labels above. |
| Storage and databases (PITR, backups, engines) | A restore through the real API from a real bucket, and an upgrade run that keeps the data. |
| Identity (SSO, SCIM, OIDC) | A run against each identity provider named in the docs, not only a local lab. |
| Notification channels and email providers | One accepted send per vendor, or a local receiver for open protocols. |
| Node and network (multi-node, mesh, private networks) | A run across real hosts over a real network. |
| Builds and certificates (Railpack, ACME) | A live build per language, or a real renewal and wildcard run. |
| CI and forge integrations | A run against the real forge or CI provider. |
| Flagged features | The proposed proof in [Experimental features](/experimental-features#graduation-criteria-proposed). |
| Anything that changes many resources or touches secrets | An authz review on top of the above. |

Single node stays the stable scope; a row that is stable here is stable on one machine.

## Identity and access

What exists for sign-in, authorization and audit, with the label each one carries. Only IAM and the SAML and SCIM toggle have their own label in this page; the rest is core sign-in that ships on by default and has unit tests, with `test/e2e/auth_lifecycle_test.go` covering sessions.

| Capability | Maturity | Notes |
| --- | --- | --- |
| Password sign-in | core, on by default | Local accounts with sessions. |
| Passkeys (WebAuthn) | core, on by default | Register and sign in, with a guard for passkey-only rules (`internal/api/passkey_guard_test.go`). |
| TOTP two-factor | core, on by default | Recovery codes included (`internal/authengine/mfa_test.go`). |
| OAuth and OIDC sign-in | core, on by default once a provider is configured | 20 named providers plus generic OpenID Connect (`internal/store/oauth_identity.go`). Unit tests use a fake identity provider; the generic OIDC provider was also run against Keycloak 26.0.8 (code flow with PKCE, account creation, group to role mapping, domain refusal, no root from SSO). Not tested against Okta, Entra ID, Google or Cognito. [OIDC](/sso-oidc) |
| SAML single sign-on | beta | Built on the sign-in library, behind the `saml-scim` feature toggle (Settings, Beta features), off by default. Verified against Keycloak 26.0.8 and SimpleSAMLphp 1.15 in a local lab on 2026-10-20; not tested against Okta or Entra ID. [SAML](/sso-saml) |
| SCIM provisioning | beta | Same toggle and same caveats. Users and groups under `/api/v1/scim/v2`. [SCIM](/scim) |
| IAM policies | stable | See the IAM label above. |
| Teams and roles | on by default | Owner, admin, developer and viewer roles per team. [Teams and roles](/teams-and-roles). Custom roles and per-environment grants are experimental (`access-roles`). |
| Audit log | on by default | Every mutating request recorded, hash chain you can verify (`GET /api/v1/audit-log/verify`), CSV export, retention, and forwarding through [Data export](/data-export). |

LDAP directory sync is not supported.

## Evidence per area

Test counts are `*_test.go` files in the named directory. "CLI" and "web" list test files found in `cmd/levelrail-cli` and `web/src`.

### AI assistant (MCP server and in-app chat)

- Unit: `internal/ai/` (5 files: `anthropic_test.go`, `classify_test.go`, `engine_test.go`, `eval_injection_test.go`, `toolcaller_test.go`); `internal/mcptools/` (31 files, for example `modes_test.go`, `tools_apps_clone_images_test.go`); API `internal/api/ai_chat_test.go`, `internal/api/ai_settings_test.go`; CLI `cmd/levelrail-cli/settings_ai_assistant_test.go`; web `web/src/components/AiChatMessageList.test.tsx`, `AiToolCallCard.test.tsx`, `web/src/queries/aiAssistant.test.ts`, `web/src/components/AiChatHistoryMenu.test.tsx`.
- E2E: `test/e2e/ai_chat_test.go` drives create/send-message/get/list/delete over real HTTP against a real `*api.Router` and `ai.Engine`, with a fake `ai.Provider` and `ai.ToolExecutor` (no live Anthropic call). MCP server itself: `go run ./test/mcp-e2e` builds the control plane and `levelrail-mcp` into a temp dir, boots the control plane on loopback with no Docker (degraded mode), registers a throwaway admin through the setup token, creates a read-only and a read/write/deploy token, and drives the MCP binary over stdio with a real MCP client. Run once on 2026-11-29, scope: local build, no Docker, read-only tools. Result: 15 checks, 15 passed. Read-only token saw 164 tools with `--all`, a write token saw 206. Read calls that passed: `list_apps`, `get_system_doctor`, `get_system_status`, `whoami`, `get_onboarding_status`; `get_app_traffic` on an unknown app returned a clean 404 tool error. Refusals proved: a write tool is hidden from the read-only token and calling it returns forbidden (missing `write`), a read tool that needs root (`list_nodes`) returns forbidden for a read token, and a direct API write with the read token returns 403. Not covered: there is no hub read tool, and the env contract reads were not exercised; no app exists in that run, so app-scoped reads only cover the not-found path; no write tool was executed; no real host.
- Docs: `docs/ai-assistant.md` covers `levelrail-mcp`; `docs/ai-assistant-chat.md` covers the in-app chat.
- Real infra: none found.
- Label: MCP server beta (the tool registry is well tested and one local end-to-end run passed, but the surface is large and only a few read tools were exercised end to end). In-app chat beta, behind the `ai-chat` toggle (depends on an external model provider, no evidence beyond fakes).

### AI models (GPU inference)

- Unit: `internal/models/` (13 files, for example `gpunodes_test.go`, `engines_test.go`, `gateway_test.go`, `prober_test.go`); API `internal/api/models_test.go`, `models_hf_test.go`, `models_keys_test.go`; CLI `models_test.go`, `models_keys_test.go`, `models_preflight_test.go`; web `ModelRow.test.tsx`, `ModelCacheCard.test.tsx`, `ModelKeysPanel.test.tsx`, `ModelPreflightPanel.test.tsx`.
- E2E: none. No live Docker test either.
- Docs: `docs/ai-models.md`. It states v1 supports NVIDIA GPUs on Linux only.
- Real infra: none found. No test touches a real GPU.
- Label: hide-behind-flag. Correctness depends on driver, container toolkit and VRAM behavior that no test in the repo observes.

### Load balancer

- Unit: `internal/loadbalancer/` (4 files: `check_test.go`, `config_test.go`, `history_test.go`, `status_test.go`); API `loadbalancer_test.go`, `loadbalancer_history_test.go`, `loadbalancer_list_test.go`; CLI `lb_test.go`, `lb_history_test.go`, `lb_list_test.go`; web `LoadBalancerOverview.test.tsx`, `web/src/lib/loadBalancer.test.ts`; MCP `tools_loadbalancer_test.go` and two more.
- E2E: `test/e2e/loadbalancer_test.go` (`TestLoadBalancer_Live_RealTrafficAndDrain`, plus a gate-off test that expects 404). Live Docker: none beyond that.
- Docs: `docs/load-balancing.md`.
- Real infra: none found.
- Label: hide-behind-flag. Multi-replica routing is built on embedded Caddy and verified on one machine only.

### Pipelines

- Unit: `internal/pipeline/` (14 files, including `engine_test.go`, `definition_test.go`, `trigger_event_test.go`, `pathtrigger_test.go`, `sync_test.go`); API `pipelines_test.go`, `pipelines_events_ci_test.go`, `pipelines_iam_test.go`, `pipelines_sync_test.go`; CLI `pipelines_test.go`, `pipelines_all_test.go`, `pipelines_sync_test.go`; web has six `Pipeline*.test.tsx` files.
- Live Docker: `internal/pipeline/live_test.go` runs a two-job pipeline with artifact handoff and a failing step, then checks nothing leaks.
- E2E: `test/e2e/pipeline_run_test.go` (`TestPipelineRun_Live`).
- Docs: `docs/pipelines.md`.
- Real infra: none found.
- Label: stable.

### Email delivery

Seven providers behind one registry (`internal/email`): SMTP, AWS SES over the API, AWS SES over SMTP, Resend, Postmark, SendGrid and Mailgun. Settings page groups Sender, Provider, Delivery limits and Security, with a status header, a typed-failure test send, a SPF/DKIM/DMARC sender-domain check, and a searchable delivery log (`/settings/email-log`, retention `APP_EMAIL_LOG_RETENTION_DAYS`). Transient failures retry with backoff. Alert kind `email_delivery_failing` is registered with no default rule.

- Unit: `internal/email/failover_test.go` (primary and backup matrix), `internal/email/regions_test.go` (region list, SES SMTP host, provider registry, failure classification, retry, caps), `internal/store/email_deliveries_test.go` (retention, recipient privacy), `cmd/levelrail/boot_email_provider_test.go`; web `EmailSettingsSchema.test.ts`.
- CLI: `email settings get|set`, `email test`, `email check-domain`, `email log`. Docs: `docs/email-notifications.md`.
- Real infra: none. Provider calls are not exercised against live accounts.
- Label: beta.

### Notification channels (all 18)

Kinds, from the `NotifyKind` constants in `internal/alerting/rules.go`: generic, slack, discord, telegram, email, pushover, pagerduty, teams, resend, ntfy, gotify, mattermost, lark, rocketchat, opsgenie, webex, googlechat, webpush. That is 18, matching the README and comparison count. `webpush` (browser push, `internal/webpush/`) is the newest and the only kind whose destination isn't an operator-supplied URL: it fans out to every registered browser subscription instead.

- Unit: `internal/alerting/` (28 files). Payload tests live in `notify_test.go` (`TestNotifyTelegram_PostsChatIDAndText`, `TestNotifyResend_PostsAuthHeaderAndPayload`, `TestNotifyOpsgenie_PostsAuthHeaderAndPayload`) and `TestNewNotifier_AllValidKinds_Recognized` (`notify_test.go:1095`). That table test covers a subset of the kinds, so the rest rely on their own payload tests, and coverage is thinnest for pushover, pagerduty and teams.
- API `notification_channels_test.go`; CLI: no dedicated channel test file found; email retry tests at `notify_test.go:569-629`.
- E2E: `test/e2e/notification_channels_test.go` with a local fake-vendor harness (`notification_harness_test.go`: httptest receivers, a host redirect for the fixed PagerDuty, Opsgenie and Resend endpoints, a minimal SMTP server). Through the real router it creates a channel, sends a test, checks the vendor payload and auth header, injects one 503 (or SMTP 421) and expects a retry, and for the generic webhook, Slack, Discord, PagerDuty and SMTP also injects a hard outage and expects exactly 3 attempts and a failed delivery row. A second test sends a failed-deploy outcome through the deploy dispatcher to Slack (with a transient 503) and PagerDuty, and checks the `deploy-failed` history rows. Not covered: the alert-rule engine path (rule fires, then notifies) is still unit-only.
- Docs: covered in `docs/integrations.md` and `docs/observability.md`.
- Real infra: none found. Every vendor kind was tested against a local fake, not the real vendor. A fake proves the request matches the vendor's documented contract, not that a real account accepts it (rate limits, regional endpoints such as Opsgenie EU, signing and account setup are untested). The e2e found one real mismatch: ntfy JSON was posted to the topic path, where ntfy publishes it as literal text; it now posts to the server root with the topic in the body.
- Label: generic webhook and SMTP email stable. The 15 vendor kinds and browser push stay beta: run a manual send test per vendor before calling any of them stable.

### Multi-node and WireGuard mesh

- Unit: `internal/network/` (13 files), `internal/agent/` (about 20 files including `grpc_transport_test.go`, `pki_test.go`, `renew_test.go`, `mesh_dispatch_test.go`), `cmd/levelrail/mesh_test.go` (skips without Docker); CLI `nodes_*_test.go` (about 14 files); reconcile `internal/reconcile/mesh/controller_test.go`.
- Live Docker: `internal/agent/live_test.go`, `internal/agent/build_live_test.go`, `internal/reconcile/application/placement_live_test.go`.
- E2E: `test/e2e/node_placement_test.go`. Its own header says one Docker daemon cannot exercise the NodeID-to-remote-agent resolution and that it only proves each controller uses the runtime it was built with.
- Docs: `docs/multi-node.md`.
- Real infra: the join flow was verified against two real agent processes, each with its own real Docker daemon (separate `docker:27-dind` containers), running against a real control plane binary. Enrollment, cordon, drain with actual container relocation between the two daemons, and explicit node-id placement pinning all behaved as documented; this also surfaced a real gap, now noted in `docs/multi-node.md`, where a control plane started without `APP_AGENT_ADVERTISE_HOST` set lets enrollment succeed but leaves the node stuck at `pending` on a TLS hostname mismatch. This was not run across a real WAN or a second physical host, and the WireGuard mesh itself is unchanged: `internal/network/device_test.go:3-11` still runs against fakes because real encryption "needs two real hosts and root", and the mesh's remote arm (`internal/network.ConfigSink`) does not span nodes yet.
- Label: beta. Single node is the stable promise. Multi-node enrollment now has a documented real verification behind it, but the mesh is still unverified and cross-host remote transport has only the two-node replica spread run, so the area stays beta.

### Platform as code (iac)

- Unit: `internal/iac/` (4 files: `fake_test.go`, `filter_test.go`, `iac_test.go`, `schema_file_test.go`) against 17 source files; API `iac_test.go`, `platform_import_test.go`; CLI `apply_test.go`, `apply_vars_test.go`, `import_platform_test.go`; MCP `tools_iac_test.go`; web `IacPlanView.test.tsx`, `PlatformImportCard.test.tsx`.
- E2E: `test/e2e/iac_apply_test.go` (`TestIaCApply_Live_ExportPlanApplyRoundTrip`, plus a gate-off test that expects 404). Live Docker: none beyond that.
- Docs: `docs/platform-as-code.md`, `docs/app-spec-reference.md`, `docs/schemas/`.
- Real infra: none found.
- Label: experimental (the legend calls this hide-behind-flag). The apply path can change many resources in one run, so it stays opt-in until it has more real-world runs.

### Log archive

- Unit: `internal/objectstore/archive_test.go`, `internal/alerting/log_archive_stale_test.go`, `internal/mcptools/tools_log_archive_test.go`, `internal/api/storage_destinations_test.go`, CLI `storage_test.go`.
- E2E: `test/e2e/log_archive_test.go` (`TestLogArchive_Live_ContainerLogsToHTTPDownload`): a real container's real stdout through a real `telemetry.LogCollector`, a real `*api.Router` (real admin login, real storage destination created over HTTP), a real manual dump trigger (`POST /api/v1/log-archive/dump`), polled to completion, then listed and downloaded over real HTTP. The bucket itself is `objectstoretest`'s fake S3 server, the same substitution the unit test makes.
- Docs: dedicated page `docs/log-archive.md`, linked from `docs/object-storage.md` and `docs/observability.md`, plus route rows in `docs/api-reference.md`.
- Real infra: none found for the bucket leg. `internal/backup/uploader_live_test.go` (real S3 round trip) is env-gated by `LEVELRAIL_LIVE_S3_*` and its own comment says none of those are set in CI, so it skips there.
- Label: beta.

### PITR and database backups

- Unit: `internal/backup/` (34 files, including `pitr_runner_test.go`, `pitr_restore_test.go`, `verify_runner_test.go`, `scheduler_test.go`); `internal/cpbackup/` (9 files) for control-plane backups; CLI `backups_*_test.go`, `control_plane_backups_test.go`, `app_volume_backups_*_test.go`.
- Live Docker: `pitr_live_test.go`, `dump_live_test.go`, `restore_live_test.go`, `clone_restore_live_test.go`, `volume_live_test.go`, `volume_clone_restore_live_test.go`.
- CLI `databases export` and `databases clone`: unit tests with fakes (`cmd/levelrail-cli/databases_export_test.go`, `databases_clone_test.go`). Proven on a real host (arm64 Ubuntu VM, 2026-11-08) for a managed Postgres database: the export wrote the stored backup object, and the clone produced a new database with the same row count.
- CLI and API `databases import` (file or stdin, refused over existing data unless forced): unit tests (`cmd/levelrail-cli/databases_import_test.go`, `internal/api/database_import_test.go`). The API test covers only the viewer refusal. Proven on a real host (arm64 Ubuntu VM, 2026-11-08): a plain dump imported into Postgres (a second import without `--force` was refused), and a Redis import was refused when keys existed only in a non-default database. MySQL, MariaDB and MongoDB have no real-host import run.
- Dashboard Data transfer card (download latest dump, clone, import): component test with fakes (`web/src/components/databases/DatabaseDataActionsCard.test.tsx`). Not exercised in a browser against a live control plane, and the upload progress bar has no automated test.
- E2E: `test/e2e/pitr_test.go` (real API, real reconciler, S3 compatible bucket, marker-row restore), `test/e2e/pitr_mysql_test.go` (MySQL and MariaDB PITR and TLS), `test/e2e/engine_parity_test.go` (MySQL, MariaDB and MongoDB backup, verify, restore-as-new, MongoDB TLS), `test/e2e/reconcile/database_test.go` (Redis reconcile only, `TestDatabase_Live_RedisReconcile`). The e2e bucket is SeaweedFS because MinIO's free images were retired. `test/e2e/restore_proof_test.go` backs up Postgres 16, MySQL and MariaDB to local disk and to a MinIO container, runs verify and a restore drill, restores into a new database and in place, and compares row counts, checksums and schema objects (passed in one local Docker run; wired into the nightly `restore-proof` lane, not yet observed there).
- Docs: `docs/backups-and-storage.md`, `docs/managing-databases.md`, `docs/control-plane-backup.md`, `docs/disaster-recovery.md`. `docs/roadmap.md` notes PITR is "Live-Docker-verified end to end".
- Real infra: the Postgres compose backup, restore, export, clone and import runs above (Proven on a real host (arm64 Ubuntu VM, 2026-11-08)), against a local S3 compatible bucket. The real S3 and R2 test is skipped in CI (see [log archive](/log-archive)).
- Label: stable for PITR and dump/restore/verify on Postgres. MySQL, MariaDB and MongoDB are beta: each now has a live API e2e for dump, verify and restore, and MySQL and MariaDB for PITR, but only from a local run. The remaining engines (13 are defined as constants in `internal/store/database.go`) only have the Redis reconcile e2e, so treat them as beta until each has a live restore run.

### Cloudflare tunnel

- Unit: `internal/reconcile/cloudflaretunnel/controller_test.go` and `controller_half_success_test.go`; API `internal/api/cloudflare_tunnel_test.go`; CLI `cloudflare_tunnel_test.go`; MCP `tools_cloudflare.go` covered by `tools_platform_visibility_test.go`.
- E2E: none. Live Docker: none.
- Docs: [Cloudflare Tunnel](/cloudflare-tunnel), plus `docs/api-reference.md`, `docs/cli-reference.md` and `docs/feature-catalog.md`.
- Real infra: none found. Needs a real Cloudflare account and token to prove anything.
- Label: hide-behind-flag, pending a real account test. The experimental switch is gone; the tunnel stays off until a token is saved.
- Unproven: the `/ready` check through `docker exec`, the bad token log match, `host.docker.internal` reaching the ingress, and `APP_CLOUDFLARED_NETWORK=host`.

### Deploy approvals

- Unit: `internal/store/deploy_approval_test.go`, `internal/api/deploy_approvals_test.go`, `deploy_approval_safety_test.go`, `deploys_test.go`; CLI `apps_deploys_control_test.go`.
- E2E: `test/e2e/protected_environment_test.go` (`TestProtectedEnvironment_Live_DeployBlockedThenAllowed`): two cookie sessions, same-actor approval rejected, container untouched until a different user approves.
- Docs: `docs/deploy-safety.md`.
- Real infra: none found.
- Label: stable.

### Post-deploy watch and auto rollback

- Unit: `internal/deploywatch/watcher_test.go`, `watcher_soft_test.go`, `internal/deploysafety/rules_test.go`; CLI `apps_deploys_gate_test.go`.
- E2E: `test/e2e/reconcile/deploy_safety_live_test.go` (zero failed requests through a good deploy, a crash inside the stable window and a 5xx rollback) and `deploy_watch_rollback_live_test.go` (a healthy release passes its whole watch window with no rollback and no audit entry; a release that crashes after cutover trips `PostDeployCrashloop`, is rolled back to the previous image, and shows up as an `auto_rollback` deploy attempt, a rollback gate event, a `deploy.auto_rollback` audit entry and an alert). These tests had been silently running with automatic rollback off because the harness left the watch mode unset; they now set it, and they run again. The harness uses 3 second windows, not production defaults.
- Docs: `docs/deploy-safety.md`.
- Real infra: none found. The latency signal has no e2e, and nothing was observed under real production traffic.
- Label: stable for the hard signals (crashloop, OOM, 5xx). beta for the soft latency signal.

### Deploy freeze

- Unit: `internal/deploy/freeze_test.go`, `internal/store/deploy_safety_test.go`, `internal/api/deploy_safety_test.go`, `deploy_queue_test.go`, `internal/changes/changes_test.go`; CLI `apps_freeze_test.go`.
- E2E: `test/e2e/deploy_freeze_test.go` (`TestDeployFreeze_Live_BlocksThenAllows`).
- Docs: `docs/deploy-safety.md`.
- Real infra: none found.
- Label: stable.

### Previews

- Unit: `internal/preview/` (13 files, for example `manager_test.go`, `retention_test.go`, `sqlstore_test.go`); `internal/webhook/pull_request_test.go`; API `preview_test.go`, `preview_comment_test.go`; CLI `apps_previews_test.go`, `apps_previews_policy_test.go`, `preview_mode_test.go`; web `PreviewPolicyCard.test.tsx`, `PreviewSettingsCard.test.tsx`, `PreviewEnvironmentsCard.test.tsx`.
- E2E: `test/e2e/preview_environments_github_test.go` and `preview_environments_gitlab_bitbucket_test.go` (open, synchronize, close lifecycles through real webhook handlers).
- Docs: `docs/preview-environments.md`, `docs/previews.md`.
- Real infra: none found. Payloads are synthetic. Recent hardening (`13a50c33`, caps, fork approval, single comment) landed after these tests were written.
- Label: stable for GitHub, beta for GitLab and Bitbucket.

### Feature flags

- Unit: `internal/store/feature_flag_test.go`, `internal/api/feature_flags_test.go`, CLI `flags_test.go` and `flagutil_test.go`, MCP `tools_new_features_test.go`.
- E2E: `test/e2e/feature_flags_test.go` (`TestFeatureFlags_Live_APICLIAndMCP`): a real router and store, the real `levelrail-cli flags` binary and the real MCP read tools. It checks create, evaluate with a read-only token, duplicate key across apps, kill switch, 0 and 50 percent rollout (stable per identifier), a read-only token refused on write, per-app listing, delete through the CLI and the API, and the audit log entries. MCP exposes read tools only, by design; evaluate is API only. There is no per-environment targeting in the product, so none is tested.
- Docs: `docs/feature-flags.md`. This is an app-level runtime flag system. It is not the switch that hides unfinished features. That is a separate platform gate (`internal/experimental`, `APP_EXPERIMENTAL`, Settings, Beta features), see [Experimental features](/experimental-features).
- Real infra: none found.
- Label: stable.

### Templates

- Unit: `internal/catalog/catalog_test.go` (asserts a minimum template count and unique IDs) and `catalog_extra_test.go`; API `service_templates_test.go`; CLI `templates_test.go`; web `BrowseTemplatesFields.test.tsx`; `internal/registrycatalog/client_test.go`.
- E2E: none. No live test deploys catalog templates in CI.
- Docs: `docs/templates-and-registry.md`.
- Real infra: none found. Deploy evidence is the deploy smoke (100 of 359 tested on 2026-10-25, 93 healthy, one arm64 Mac, not a VPS), so "works" is unverified for the other 271. `docs/templates-and-registry.md` also notes GPU passthrough is not translated for GPU templates.
- Count: the entries in `internal/catalog.Templates`. The generated count for the current build is on the [Template catalog](/template-catalog) page. ADR 015 cites a 339-template goal, which is not yet the shipped catalog.
- Label: beta.

### IAM

- Unit: `internal/store/iam_policy_test.go`, `internal/api/iam_handlers_test.go`, `iam_test.go`, `authz_matrix_test.go`, `require_ability_for_resource_test.go`, `app_routes_iam_test.go`, `pipelines_iam_test.go`; CLI `iam_policies_test.go`.
- E2E: `test/e2e/auth_lifecycle_test.go` (`TestAuthLifecycle_Live`) covers sessions. `test/e2e/iam_policy_enforcement_test.go` covers a session deny policy blocking a real action and a token allow policy scoping one.
- Docs: `docs/identity-and-access.md`, `docs/security.md`, `docs/threat-model.md`.
- Real infra: none found.
- Label: stable.

### Supply chain

- Unit: `internal/supplychain/` (`gate_fix_test.go`, `parse_test.go`, `service_test.go`); API `supplychain_test.go`; CLI `apps_supply_chain_test.go`; web `SupplyChainSection.test.tsx`, `SupplyChainSettingsCard.test.tsx`.
- E2E: `test/e2e/supply_chain_test.go` (`TestSupplyChain_Live_GateBlocksAndOverrideThroughRealAPI`). Live Docker: none beyond that.
- Docs: `docs/supply-chain.md`. SBOM and scan are off by default.
- Real infra: none found.
- Label: stable, and off by default.

### Sleep when idle

- Unit: `internal/appsleep/appsleep_test.go` (idle, busy, fresh, hand-stopped, hand-started and pinned-port apps), `internal/api/app_sleep_test.go` and `app_sleep_fleet_test.go` (settings, wake hook token, sleep now, pinned-port refusal, fleet counts), `cmd/levelrail-cli/apps_sleep_test.go`, `web/src/components/AppSleepCard.test.tsx`.
- Live: `scripts/verify-sleep-live.sh` builds the control plane, runs it against a real Docker daemon with the embedded ingress, and asserts container state with `docker ps` at every step: request through the ingress, sleep now stops the container, the first request returns the waking page and starts it, hold mode answers with one redirect then 200, wake now restarts it, turning sleep off clears the fleet view. Run on macOS with Docker Desktop (2026-10-14).
- Docs: `docs/sleep-when-idle.md`, including the limits below.
- Real infra: run on a 2 vCPU Linux host after an upgrade from 1.6.0, with nginx class images. Wake took about 1.2 s for a single app and 1.7 s for a two service stack, measured memory matched `docker stats`, apps stayed asleep across a reboot, cached pages were served while asleep, and auth was checked before a wake.
- Known limits, all documented: activity is seen only through the built-in ingress (TCP streams, pinned host ports and app-to-app traffic do not count, and an app with a pinned host port is refused); background jobs do not count; the first visitor waits for the cold start.
- Label: stable.

### Status page

- Unit: `internal/statuspage/statuspage_test.go`; API `status_page_test.go`.
- E2E: `test/e2e/status_page_test.go` (`TestStatusPage_Live_EnableAuthorAndServePublicly`).
- Docs: `docs/status-page.md`. Off until enabled.
- Real infra: none found.
- Label: stable.

### Real-host runs, 2026-11-08

Evidence: Proven on a real host (arm64 Ubuntu VM, 2026-11-08), build 243a8ee00, a temporary control plane with Docker. Labels are unchanged.

- App commands and runtime options: `apps run` (output and exit code passed through), `apps scale` (replicas added and removed, unknown service refused) and `apps restart --service` (only that service recreated). Runtime options (read-only root, capability drop, pids, tmpfs, ulimits, stop timeout) appeared in `docker inspect`, and editing them recreated the container once.
- Per-domain request body cap: a 2 MiB request to an application that reads its body answered 413 against a 1 MiB cap, and a small request answered 200. The cap is enforced when the application reads the body.
- Valkey TLS toggle: enabling it recreated the container with TLS, a `rediss` connection read the data back, and disabling it restored plaintext.
- Managed databases on a private per-database network: after an upgrade onto the same data directory the databases were on their own network and off the default bridge, existing databases were moved live with the same container, a linked app kept answering with no failed pings, and data was kept.
- One-off run access: a deploy-only token was refused, a root token ran the command, and a read-only token could read the run with its output withheld.
- SSH deploy key: with trust-on-first-use host key pinning, a manual deploy cloned and built a private repository over ssh, and the git poller followed new commits.
- Not covered by a real-host run: the basic auth gate on static previews (the preview publish path needs a pull request webhook) and host key pinning from a pasted key.

### Graduation evidence audit (six gated features)

Read against the named tests on 2026-11-08. Labels are unchanged. "Proves" is what the test asserts; "does not prove" is what stays open for the graduation row in [Experimental features](/experimental-features#graduation-criteria-proposed).

- Resource advisor (beta). Proves: `internal/api/resource_advisor_test.go` (`TestResourceAdvisor_ScreenshotScenario`, `ApplyPreviewThenConfirm`, `ApplyRefusesStaleValue`, `DismissSnoozeRestore`, `ReadOnlyTokenCannotApply`, `TeamScope`, `OffByFlag`) cover suggest, preview, confirm, stale refusal, dismiss, snooze, scope and the flag over the real router on seeded samples. `internal/api/resource_advisor_live_test.go` (`TestResourceAdvisor_ApplyMemoryLimit_Live`) applies a memory limit to a real container and reads it back from the daemon; it skips under `-short` and when no Docker daemon is reachable, and it is not in `test/e2e`. Does not prove: the seeded history is synthetic, so no run on real long-term usage; no real host. Followup: a `test/e2e` case for suggest, apply and dismiss over HTTP, so the row can be met without a skipped test.
- AI control (experimental). Proves: `internal/api/ai_control_gate_test.go` (`TestEvaluateAgentAccess_Matrix`, `TestAIControlGate_Integration`, `RejectionsAreAudited`, `CacheInvalidatedOnPut`, `TestAIControlSettingsRoutes` for the admin-mode flag) and `ai_control_authz_deny_test.go` (`TestAuthzDeny_AIControlAgentTokens`, `ReadOnlyToken`) show agent tokens blocked and allowed per mode, rejections audited and the gate cache refreshed. Does not prove: there is no `test/e2e` file for it, so "admin mode blocks and allows a real agent action" is covered only by in-package router tests; no MCP client run. Followup: add the e2e and an authz review note.
- Access roles (experimental). Proves: `test/e2e/access_roles_test.go` (`TestAccessRoles_Live_CustomRoleDeniedRealActionWithAudit`) creates a read-only custom role over HTTP, assigns it to a user, sees list apps succeed, stop answer 403 with the desired state unchanged, and the denial in the audit log. `internal/api/access_roles_authz_deny_test.go` covers the root routes for a role without the ability and the flag-off 404 versus 403 split. Does not prove: it uses the fake engine path (stop flips desired state), so no container was stopped or kept running; no migration check on an existing install. Followup: abilities beyond `read` and role edit or delete while assigned.
- Global environments (experimental). Proves: `test/e2e/global_environments_test.go` (`TestGlobalEnvironments_Live_GrantedUserCannotSeeOtherEnvironment`) shows a user with an environment grant gets the granted app by name and sees only it in the list, not the app in the other environment. `internal/api/environments_global_test.go` covers create, patch, delete rules, moves with protected-environment confirm and approval, freeze, list filtering and the flag-off answer. Does not prove: no container engine, no switcher (dashboard) test in the e2e, no migration check on an existing install, and isolation of env vars across environments is a unit check only. Followup: the migration check named in the graduation row.
- CLI console (beta). Proves: `internal/cliconsole/cliconsole_test.go` (`TestParseLine`, `TestCheck`, `TestCheckDeniesByDefault`, `TestHostNeverReachesCLI`, `TestRedact`, `TestEnvIsScrubbed`, `TestRunnerScrubsEnvAndCapsOutput`, `TestSanitizeLine`) for parsing, deny-by-default policy, redaction, scrubbed environment and capped output. `internal/api/cli_console_test.go` (`TestCLIConsole_GateOrder`, `CommandsNeedStepUp`, `OpenRateLimit`, `TestConsoleTokenAbilities`) and `cli_console_authz_deny_test.go` (`TestAuthzDeny_CLIConsole`, `GateOff`, `RefusesAPITokens`) prove the gate order, step-up, rate limit, token scope and that no response or audit row leaks a token. Does not prove: `TestCLIConsole_GateOrder` stops at the missing binary pre-upgrade, so a full session running a real command is not exercised; no e2e; no real host. Followup: a session test with a built CLI binary.
- Mobile API (beta). Proves: `internal/api/mobile_test.go` (`TestMobilePairing_StepUpRequired`, `CodeLifecycle`, `WrongGuessesBurnCode`, `RateLimitPerIP`, `TestMobileToken_AbilitiesAndListing`, `TestMobileDevices_ListAndRevoke`, `TestMobileOverview_ShapeAndETag`, `TestMobileAPI_FlagOff`) and `mobile_authz_deny_test.go` (`TestAuthzDeny_MobileDeviceToken`, `GateOff`) cover pairing, burned codes, per-IP limits, device token scope (read and deploy only), revocation ending every route, ETag and the flag-off 404. Does not prove: no e2e and no real phone or real host, which the graduation row requires. Followup: a `test/e2e` pairing and revoke case.

## Numbers quoted across the docs

These counts appear in the README, the landing page, and several guides. Re-check them against the code before changing any of those pages.

| Number | Value | Source |
| --- | --- | --- |
| MCP tools | 378, grouped into on-demand toolsets | The generated [MCP tool surface](/mcp-tool-surface) |
| Notification channel kinds | 20 | `NotifyKind` constants in `internal/alerting/rules.go` |
| Alert rule kinds | 25 | `Kind` constants in `internal/alerting` |
| Managed database engines | 9 supported; 4 more built but not yet live-verified | `internal/store/database.go`, [Managing databases](/managing-databases) |
| Service templates | generated count | `len(catalog.Templates)`, listed in [Template catalog](/template-catalog) |
| Latest release | See the [releases page](https://github.com/glincker/levelrail/releases) | `.github/release-please/.release-please-manifest.json` |

Two caveats still hold. The headline idle footprint is about 288 MiB idle RSS (v2.1.5, 2 vCPU 8 GB, 10 minutes after a restart, mesh on, [Performance](/performance)). A v2.1.4 pre-release build read 348 MiB on a 2 vCPU x86 VPS on 2026-12-28. An earlier run on one 2 vCPU, 8 GB Linux test box read about 200 MB RSS and 1.5 percent CPU ([Benchmarks](/benchmarks#control-plane-idle-footprint-2026-10-19)). A second sample on an arm64 Ubuntu VM (build 243a8ee00, 12 containers running, 2026-11-08) read 184 MiB resident and about 1.3 percent of one core over five idle minutes. The 58 to 96 MB figures in [Performance](/performance) come from an Apple M4 Max dev build and are not comparable. The 100 and 500 app numbers are from that dev build only. Real public ACME issuance has one recorded live run ([the verification runbook](/acme-verification-runbook), 2026-10-05); renewal and DNS-01 wildcards are still unproven.
