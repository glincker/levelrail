---
title: "Supply chain visibility"
description: "A software bill of materials per Dockerfile build, an optional vulnerability scan in a short-lived container and a gate that can block a release. Costs, limits."
"og:url": "https://docs.levelrail.com/supply-chain"
---

A Dockerfile build can record what is inside the image, and the control plane can check that list for known vulnerabilities before the release goes live. Both are off by default.

| Part | What it does | Default |
| --- | --- | --- |
| SBOM and provenance | BuildKit attaches a software bill of materials (SPDX or CycloneDX) and a minimal SLSA provenance record to the build. The control plane keeps a compact package list per deploy and the SBOM document on disk. | Off. Turn on with `APP_BUILD_ATTEST=true`. |
| Vulnerability scan | A one-shot Trivy or Grype container scans the SBOM. You get counts by severity and the most severe fixable findings per deploy. | Off per app. |
| Scan gate | What a scan may do to a release: `off` (report only), `warn`, `block_on_critical` or `block_on_high`. | `off`. |

Nothing runs while idle. There is no resident scanner: a scan starts a container, reads one file, prints JSON and the container is removed again.

## Turn it on

<Steps>
<Step title="Record SBOMs">

Set `APP_BUILD_ATTEST=true` on the control plane and restart it. From then on each Dockerfile build records an SBOM.

</Step>
<Step title="Turn on scanning for an app">

<Tabs>
<Tab title="Dashboard">

Open the app, then **Deploy settings**, then **Supply chain**, and turn on scanning.

</Tab>
<Tab title="CLI">

```bash
levelrail-cli apps scan enable web
levelrail-cli apps scan gate web block_on_critical
levelrail-cli apps scan status web
levelrail-cli apps sbom web            # newest deploy that has an SBOM
levelrail-cli apps sbom web da_abc123 --download --file web.sbom.json
levelrail-cli apps scan run web da_abc123
levelrail-cli apps scan disable web
```

</Tab>
</Tabs>

</Step>
</Steps>

Each deploy's **Supply chain** section (in the deployments drawer and on the per-app deploy page) shows the package count, the first packages, a license summary and vulnerability counts by severity, with a **Scan now** button and a download link for the SBOM.

## What a scan costs

- The first scan pulls the scanner image (default `docker.io/aquasec/trivy:0.65.0`, or `docker.io/anchore/grype:v0.99.1` with `APP_SCANNER=grype`, both pinned by `@sha256:` digest so a moved tag cannot swap the scanner). Expect each image to be on the order of hundreds of MB. The image stays on the host after the scan.
- The scanner downloads its vulnerability database on the first scan and refreshes it later. It is cached in a Docker volume named after the brand short name with a `-scanner-cache` suffix.
- Each scan runs in one container with `APP_SCAN_MEMORY_MB` (default 1024) of memory, `APP_SCAN_CPUS` (default 1) CPUs and a 256 process limit, all capabilities dropped, `no-new-privileges`, removed afterwards. It has network access, because the database download needs it. Only the SBOM is copied into it: no app data, secrets or Docker socket.
- A deploy waits for the scan before it goes live, up to `APP_SCAN_TIMEOUT` (default 5 minutes). A scanner that fails or times out never blocks a release.
- Attestations add work to every build (BuildKit runs a scanner image over the build result). That cost is why `APP_BUILD_ATTEST` is off by default.

## The gate

| Mode | Critical vulnerabilities found | Release |
| --- | --- | --- |
| `off` | recorded | goes live |
| `warn` | recorded, deploy flagged with the reason | goes live |
| `block_on_critical` | recorded | **does not go live** |
| `block_on_high` | critical or high, recorded | **does not go live** |

A blocked deploy fails with the reason, `desired state` is not changed and the previous release keeps serving. If the scanner is unavailable, times out or fails, the gate fails open by default and the deploy records that the scan did not complete. Set the runtime setting `supply_chain.gate_on_scan_failure` to `closed` (API, `levelrail-cli settings runtime set`, or the dashboard) and a `block_on_critical` or `block_on_high` app is blocked instead, with the code `scan_unavailable` and the cause (scanner failed, timed out or returned an unreadable report) in the reason. The one-shot override still lets that release through. A registry or scanner outage blocks deploys of those apps while it is set to `closed`. A scanner report that is not in the expected format counts as a failed scan, never as a clean one.

Every service of a multi-service deploy is gated on its own settings, and one blocked service does not let the others skip their gate. Changing scanning settings never arms, restores or extends an override: turning the gate away from `block_on_critical` disarms it.

To let one blocked release through, an operator arms an override with a reason (**Deploy settings**, **Supply chain**, or `levelrail-cli apps scan override web --reason "..."`). It applies to the next release only, expires after `APP_SCAN_OVERRIDE_TTL` (default 1 hour), and the reason is recorded in the app timeline and the audit log. A deploy freeze still applies as usual: the gate runs after a build, so it never releases a frozen deploy.

## Scheduled rescan

A new vulnerability can land in an image that is already running. Set `supply_chain.rescan_hours` (env seed `APP_SCAN_RESCAN_HOURS`, `0` is off, the default) and the hourly sweep rescans the serving release of each app that has scanning on, from its stored SBOM, so nothing is rebuilt. It runs one scan at a time, at most `supply_chain.rescan_max_per_pass` apps per pass (default 3), and skips the pass while the host is under memory pressure. Rescans update the stored counts of that release and never change a release that is live.

The deploy-time scan is the baseline. Critical findings that appear later, and that no live exception covers, fire the `vuln_new_critical` alert rule (create the rule to be notified; none is seeded). A redeploy starts a new baseline from that release's own scan, so the alert resolves after you ship a fixed image. A release deployed without a scan is baselined by its first rescan, so it alerts only on later findings.

## CVE exceptions

When one finding has no fix yet, add an exception instead of arming an override every deploy. An exception names one vulnerability id for one app and needs an owner, a reason and an expiry that is no later than `supply_chain.exception_max_days` (default 90) from now. While it is live, that finding does not count toward `block_on_critical` or `block_on_high`, and the gate reason on the deploy lists the exception with its owner. After the expiry the exception is ignored and the release blocks again, with the lapsed id named in the reason. Stored scan counts are never reduced. Creating and deleting an exception writes an app timeline event. Scans stored before this feature carry no finding list, so rescan a deploy before relying on an exception for it. Manage them with `GET` and `POST /api/v1/apps/{name}/supply-chain/exceptions` and `DELETE /api/v1/apps/{name}/supply-chain/exceptions/{id}`, or from the CLI:

```bash
levelrail-cli apps scan exceptions list web
levelrail-cli apps scan exceptions add web --cve CVE-2026-1234 --owner dana --reason "no fix upstream" --expires 30d
levelrail-cli apps scan exceptions remove web <id> --yes
levelrail-cli supply-chain gate show
levelrail-cli supply-chain gate set closed --yes
```

`--expires` takes a date (`2026-12-31`), a timestamp or a duration (`30d`, `720h`) and is required. A past date is refused before anything is sent, and an expiry beyond the server cap is refused by the server with its own message. `supply-chain gate set open|closed` writes `supply_chain.gate_on_scan_failure` as a live runtime setting, and `closed` blocks `block_on_critical` and `block_on_high` apps when a scan fails.

`apps scan exceptions export <app>` writes the live exceptions as an OpenVEX document so another scanner can read what was accepted. Expired ones are left out. The status is `affected` (risk accepted) unless you pass `--status not_affected`, which other scanners treat as a reason to hide the finding, so use it only when the reasons show the code cannot be exploited. Set `--product` to the package URL your scanner uses for the image.

## Project policy

A project can hand one scan policy to every app in it. Open the project, then **Scan policy**, or call the API:

```bash
curl -H "Authorization: Bearer $TOKEN" https://levelrail.example.com/api/v1/projects/<id>/supply-chain-policy
curl -X PUT -d '{"policy":"warn"}' -H "Authorization: Bearer $TOKEN" https://levelrail.example.com/api/v1/projects/<id>/supply-chain-policy
```

| Policy | Gate |
| --- | --- |
| `inherit` (or empty) | Follow the instance default. |
| `off` | `off` |
| `warn` | `warn` |
| `enforce` | `block_on_high` |

The effective policy of an app is resolved in this order: the app's own setting, then its project, then the instance default. `GET /api/v1/apps/{name}/supply-chain` reports the winner in `policy_source` (`app`, `project` or `instance`), and the app's **Supply chain** card shows it. Changing a project policy needs project admin rights and writes an audit entry.

## Build attestations

Every successful build that records an image digest gets a signed attestation: an in-toto statement with SLSA provenance in a DSSE envelope, signed with the instance key. It is issued when the build finishes and stored once, so every later read returns the same bytes. If signing fails, the deploy still succeeds and the failure is logged. The first read of an older build issues it on demand.

```bash
levelrail-cli apps attestation web                 # newest build with a digest
levelrail-cli apps attestation web --build da_abc123 --verify
```

`--verify` checks the signature against the instance public key and the attested digest against the build and the running image, and exits non-zero when either fails. The same check is `GET /api/v1/apps/{name}/builds/{id}/attestation?verify=1` (`{id}` may be `latest`). The app's **Supply chain** card shows the SBOM component count, the attestation state (signed and verified, signed but not matching, or missing) and a copy button for the verify command.

## Who ships this package

Search every running app for a package or an advisory: **Security**, **Image scanning**, **Who ships this package** in the dashboard, or:

```bash
levelrail-cli supply-chain search openssl
levelrail-cli supply-chain search log4j-core --version 2.14.1
levelrail-cli supply-chain search CVE-2026-1234
```

When a match has a fix version, **Rebuild affected apps** builds the same commit of each affected app on its newest base image, one at a time. Apps that cannot be rebuilt are listed with the reason. From the CLI, `supply-chain search openssl --rebuild` lists them and `--rebuild --yes` queues the builds. A newer base image may not contain the fix, so search again afterwards.

A package name matches exactly, ignoring case. A term shaped like an advisory id (`CVE-`, `GHSA-`, `GO-`, `RUSTSEC-` and similar) is searched as an advisory, and `--kind` overrides the guess. Advisories match only the id the scanner reported, so a CVE and its GHSA alias are separate searches. Each match shows the installed version and, when a scan reported one, the fix version.

Only the serving release (the newest successful deploy) of an app that is not suspended is searched, and only apps you can read. A rollback is answered from the record of the same image: its digest, rollback pin or commit. Every answer says how many running apps were fully searched and lists the rest with a reason:

| Reason | Meaning |
| --- | --- |
| `no_sbom` | The serving release has no SBOM, or its document was removed before it was indexed. |
| `pending_index` | Not indexed yet. Search again. |
| `not_scanned` | Advisory search only: the release was never scanned. |
| `partial_scan` | Advisory search only: a scan older than this feature kept only part of its findings. Rescan it. |
| `truncated_index` | The release has more packages (or findings, for an advisory search) than the index cap. |
| `unindexable_sbom` | The stored SBOM could not be indexed. Rebuild the app. |

An empty result is only conclusive when every running app was fully searched. New builds and scans are indexed as they happen. Older releases are indexed from their stored SBOM during searches, by one search at a time. The bounds are runtime settings: `supply_chain.search_max_results` (200), `supply_chain.search_backfill_per_query` (25), `supply_chain.search_index_max_entries` (20000) and `supply_chain.search_index_keep_per_app` (3).

## What is not covered

- Dockerfile builds get an SBOM from BuildKit. Prebuilt registry image deploys get one only when the setting `supply_chain.image_sbom_enabled` is on (off by default): a scanner container pulls the digest pinned image anonymously and prints a CycloneDX document, capped by `supply_chain.image_sbom_max_mb` and `supply_chain.image_sbom_timeout_seconds`, skipped while the host is under pressure. Images behind a registry credential are skipped. A failed generation fails open unless the scan gate is set to closed.
- Railpack builds, static sites and builds dispatched to a remote node still record none: their images are local and the scanner cannot read them without the Docker socket.
- Provenance for your own Dockerfile builds is `mode=min` and is recorded, not signed or verified. This is separate from Levelrail's own release artifacts, which are signed and carry a build provenance attestation. See [Verify a release](/verify-a-release).
- Scans run against the SBOM, so they find what the SBOM lists. They do not read the image.

## Retention

SBOM documents live in `DataDir/supplychain/<app>/<deploy>.sbom.json`, never in the database. The control plane keeps the newest `APP_SBOM_KEEP_PER_APP` (default 20) documents per app. An older document is deleted but its record, with the package count, licenses and vulnerability counts, stays. Records and files are removed when the app is deleted or when the deploy they belong to no longer exists. An hourly sweep also removes orphan files and any scanner container older than twice the scan timeout.

## API

| Route | Purpose |
| --- | --- |
| `GET /api/v1/supply-chain/search` | Running apps that contain a package or advisory (`q`, `kind`, `version`, `limit`). |
| `GET /api/v1/apps/{name}/supply-chain` | Scan settings and server state. |
| `PUT /api/v1/apps/{name}/supply-chain` | Change `scan_enabled` and `scan_gate`. |
| `POST /api/v1/apps/{name}/supply-chain/override` | Arm the one-shot override with a `reason`. |
| `GET /api/v1/apps/{name}/builds/{id}/attestation` | Signed build attestation. Add `?verify=1` for the verification result. |
| `GET`, `PUT /api/v1/projects/{id}/supply-chain-policy` | Read or set the scan policy a project hands to its apps. |
| `GET /api/v1/apps/{name}/deployments/{id}/sbom` | SBOM summary. Add `?download=true` for the raw document. |
| `GET /api/v1/apps/{name}/deployments/{id}/vulnerabilities` | Scan result and gate decision. |
| `POST /api/v1/apps/{name}/deployments/{id}/scan` | Scan now. |
| `GET`, `POST /api/v1/apps/{name}/supply-chain/exceptions` | List or add a CVE exception (`vuln_id`, `owner`, `reason`, `expires_at`). |
| `DELETE /api/v1/apps/{name}/supply-chain/exceptions/{id}` | Remove an exception. |
| `GET /api/v1/apps/{name}/supply-chain/vex` | Live exceptions as an OpenVEX document (`status`, `product`). |

`GET /api/v1/apps/{name}/deploy-attempts` and `GET /api/v1/deployments` gain two nullable fields: `sbom_packages` and `vuln_counts`. The MCP server exposes `get_deploy_sbom` and `get_deploy_vulnerabilities`, both read only. `get_scan_exceptions_vex` returns the OpenVEX document and is read only too.

The Dockerfile check can also warn when `npm install`, `pnpm add` or `uv` may install a just published package. It is off until the runtime setting `builds.lint_min_release_age_days` is set to a number of days, under Settings or with the CLI. `LEVELRAIL_LINT_MIN_RELEASE_AGE_DAYS` seeds it.

## Settings

| Variable | Default | Meaning |
| --- | --- | --- |
| `APP_BUILD_ATTEST` | `false` | Ask BuildKit for an SBOM and minimal provenance on Dockerfile builds. |
| `APP_SCAN_ENABLED` | `true` | Server kill switch. `false` refuses every scan and never starts a scanner container. |
| `APP_SCANNER` | `trivy` | `trivy` or `grype`. |
| `APP_SCANNER_IMAGE` | scanner default | Scanner image reference. Add an `@sha256:` digest to pin it, the doctor `scanner_image` check warns when it is a bare tag. Bump the built-in digests with the dependency sweep. |
| `APP_SCAN_TIMEOUT` | `5m` | Longest one scan may run. |
| `APP_SCAN_PULL_TIMEOUT` | `10m` | Longest the scanner image pull may take. |
| `APP_SCAN_MEMORY_MB` | `1024` | Memory cap of a scan container. |
| `APP_SCAN_CPUS` | `1` | CPU cap of a scan container. |
| `APP_SCAN_OVERRIDE_TTL` | `1h` | How long an armed override stays valid. |
| `APP_SBOM_KEEP_PER_APP` | `20` | SBOM documents kept per app. |
| `APP_SCAN_SWEEP_INTERVAL` | `1h` | How often the cleanup sweep runs. |

The promote preview (`GET /api/v1/apps/{name}/promote/preview` and the environment promote preview) carries `sbom_url` when a stored SBOM exists for the image being promoted. It points at the SBOM download of the newest succeeded deploy that ran that image.
