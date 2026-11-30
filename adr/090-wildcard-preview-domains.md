# ADR 090: Wildcard preview domains with automatic names

Status: Accepted. Backend, CLI and dashboard card shipped on release/v1.6.0 and stay experimental until a real wildcard certificate and DNS provider run. Option A (a Levelrail-run zone) is still an open owner decision and is not built.

## Context

### Problem

1. Shared wildcard-IP domains (sslip.io, nip.io, traefik.me) depend on the user's resolver. `docs/domains-and-ingress.md` already says some routers and DNS filters block sslip.io or drop private-looking answers (DNS rebind protection), so a name for a private IP often does not resolve on the LAN that needs it.
2. HTTP-01 cannot work for a private address (`docs/domains-and-ingress.md`, `domains connectivity`), and these services give no DNS-01 path to the user, so a private install gets no public certificate.
3. HTTP-01 cannot validate a wildcard, so every preview needs its own certificate. Each preview then counts against the CA's per-domain limits. Unverified: whether all sslip.io users share one limit bucket depends on the CA's rules and the Public Suffix List entry for that domain, which this ADR did not check.
4. The user does not control the name, its availability or its resolver behavior.
5. The owner wants automatic names, automatic HTTPS and no DNS work per preview, and it must be testable without public DNS.

### What exists today (read on `release/v1.6.0`)

- **Preview host.** `internal/api/preview_lifecycle.go` `previewHostFor`: a saved host template wins (`templatedPreviewHost` in `preview_host_template.go`, per-app `HostTemplate` plus `WildcardDomain`), then `appBaseHost(previewAppName(app, n), base)` under the apps base domain, then `pr-<n>.<app>.<primary domain>`, else empty (host and port only).
- **Names.** `previewAppName` in `preview_environments.go` returns `<app>-pr-<n>`. `appBaseHost` in `apps_base_domain.go` runs `ingress.SanitizeDNSLabel`. Branch deploys use `branchSlug` and `branchDeployHost` in `branch_deploys.go`, built on `branchdeploy.Slug` and `branchdeploy.MaxSlugLen`, which already bound the label length.
- **Base domain.** `apps_base_domain.go` `appsBaseDomain` reads `IngressSettings.AppsBaseDomain`; validation calls `zoneLookup` so the base must sit in a zone the DNS provider manages. CLI: `levelrail-cli settings ingress set --apps-base-domain` (`cmd/levelrail-cli/settings_ingress.go`) and `domains backfill-base-domain` (`cmd/levelrail-cli/domains.go`).
- **Wildcard record.** `apps_base_wildcard.go` `handleBaseDomainWildcard` (root only) previews or, with `confirm`, writes `*.<base>` through `applyDomainDNS` (`dns_automation.go`); a foreign record is replaced only with `replace`.
- **Preview DNS.** `previewDNS` skips the write when the host is one label under the base and `wildcard_for_base_domain` is on (`domain_automation_policy.go`). `removePreviewDNS` deletes managed records on teardown and reports leftovers.
- **Search engines.** `secureReachablePreview` hides preview domains through `SetDomainHidden` unless the app allows indexing.
- **Certificates.** `internal/ingress/config.go` `acmeWithFallbackTLSApp` uses DNS-01 for wildcard hosts when a provider is set. `splitPerHostDNS01` ignores per-host DNS-01 requests without a provider and falls back to HTTP-01. `acmeGlobalTLSApp` refuses `ingress.dns01_all_hosts` without a provider. Every policy ends in the internal issuer, so a failed challenge leaves a locally signed certificate; the ingress pass records a per-domain issue for it.
- **Runtime setting.** `ingress.dns01_all_hosts` is `KeyIngressDNS01AllHosts` in `internal/runtimesettings/registry.go`, read live in `cmd/levelrail/boot_stages_services.go` and passed to ingress in `cmd/levelrail/boot_source.go`.
- **Fallback domain.** `internal/ingress/fallback_domain.go` builds sslip.io names and exposes `IsPubliclyRoutable`.

### Test truth today

- Cloudflare DNS settings API: `internal/api/cloudflare_dns_test.go` covers get, update, token never returned, disconnect and auth. CLI: `domains_cloudflare_dns_test.go`, `dns_test.go`, `domains_dns_records_test.go`, `domains_route53_dns_test.go`. Fakes exist: `fakeDNSManager` (`dns_records_test.go`), `fakeZoneProvider` (`dns_zones_test.go`), `fakeDNSPlugin`.
- The base-domain wildcard handler is exercised only through `internal/api/go_live_test.go`. No test was found that sets `WildcardForBaseDomain` and asserts the `previewDNS` skip.
- No code calls a Cloudflare token verify endpoint today; a bad scope shows up only on the first write.
- `docs/feature-status.md`: public ACME has one recorded public CA run; "Real renewal and DNS-01 wildcards are not verified." The Cloudflare Tunnel row says no real Cloudflare account run. No row claims a real-account run of the Cloudflare DNS provider, so it is treated as unproven against a real zone.
- `internal/ingress/acme_live_test.go` runs Caddy's embedded ACME server through `internal/dockertest`. It needs Docker. Whether it can do DNS-01 with a fake provider was not checked.

## Decision

Build option B first: a first-class **Preview domain**. The user gives one domain (for example `preview.example.com`) in a zone of a connected Cloudflare or Route53 provider. Levelrail writes one `*.<preview domain>` record, gets one wildcard certificate through DNS-01, and gives every preview an automatic one-label name under it. DNS-01 needs no inbound reachability, so this works for private IPs: the user's own DNS decides the answer. The feature is off by default and existing behavior is unchanged while it is off.

### Host order

`previewHostFor` becomes: host template, then preview domain, then apps base domain, then primary domain, then host and port. Branch deploys follow the same order in `branchDeployHost`. With the preview domain empty, every current host stays byte for byte the same.

### Naming policy

- **Format.** Default style `pr`: `<app>-pr-<n>.<preview domain>`, the same label as today, so moving from the apps base domain only changes the suffix. Style `branch`: `<app>-<branch slug>`, reusing `branchdeploy.Slug`. Style `readable`: `<app>-<word>-<word>`, two words picked from a fixed list by a hash of (app, pull request number), so it is stable and needs no state.
- **Label limit.** One label, at most 63 characters. When the label is too long, the app part is cut and a 4 character base32 hash of the full name is appended, so two long app names do not truncate to the same label. The PR number or branch part is never cut.
- **Slugging.** `ingress.SanitizeDNSLabel` for every part: lowercase, runs of other characters become one hyphen, no leading or trailing hyphen.
- **Stable across pushes.** The assigned host is stored on the preview row (`PreviewEnvironment.Domain`, already present) on first deploy and reused on every later push, even if the style setting changes. A new style applies to new previews only.
- **Reserved labels.** A label equal to a reserved name is refused: the setting `previews.domain_reserved_labels` (default `www,api,mail,admin,dashboard,app,status`) plus the first label of the dashboard host. A reserved hit gets a `-preview` suffix.
- **Collisions.** Before assigning, check every app domain (`primaryDomainOwner`), every preview row and every existing record the provider lists for that name. On a hit, append `-2`, `-3` and so on up to `previews.domain_collision_attempts` (default 9), then fail the preview with a clear message. Never take a name another app owns.
- **Domain choice.** The preview domain must be a subdomain dedicated to previews. It may not equal the primary domain, a parent of the dashboard host, or any domain an app owns. It may equal the apps base domain, in which case the existing `*.<base>` record and setting are reused and no second wildcard is written.

### Certificates

- One certificate for `*.<preview domain>` through the DNS-01 issuer (`NewDNSACMEIssuer`). Preview hosts under it are not issued their own certificates, so the CA's per-domain limits see one order per renewal, not one per preview.
- Renewal is Caddy's normal renewal plus the existing renewal watchdog. A new alert fires when the wildcard is within `previews.domain_cert_warn_days` (default 14) of expiry.
- **Missing or wrong credential.** Enabling the preview domain is refused unless the provider credential is present and verified. If it breaks later, the preview domain state becomes `certificate_failed` with the CA or provider error. Previews still deploy, but the pull request comment and the dashboard show "certificate not trusted" instead of a clean URL. The internal issuer fallback stays (it is how ingress works today), but it is never silent: the state, the per-domain issue and an audit entry all say it.
- **`ingress.dns01_all_hosts`.** Independent. The wildcard uses DNS-01 whether or not it is on. When it is on, preview hosts still ride the wildcard and are not added as per-host subjects.
- **Rate limits.** CA rate-limit errors surface through the existing failure reason ("wait out a rate limit"). Setup does not retry in a loop; the watchdog backoff applies.

### Private IPs

- On setup and on demand, Levelrail resolves a sample name `levelrail-check.<preview domain>` two ways: at the provider (the record it wrote) and through the control plane's own resolver.
- If the target is not publicly routable (`ingress.IsPubliclyRoutable`), the state says "private address: reachable only from networks that can route to it", and says certificates still work because DNS-01 does not need inbound access.
- If the provider has the record but the local resolver returns nothing for a private target, the state says "your resolver drops this answer, likely DNS rebind protection" and tells the user to allow the preview domain in the router or filter's rebind exceptions, or to use split DNS (option C).
- The check from the control plane cannot see the resolver on the user's laptop. The dashboard says so and shows the `dig` command to run.
- Cloudflare proxied records cannot reach private addresses, so proxy is forced off when the target is private.

### Settings

All are runtime settings: API, CLI and dashboard, applied live, env only seeds the default. Thresholds are settings, not constants.

- `previews.domain` (string, default empty = feature off). Seed `APP_PREVIEWS_DOMAIN`.
- `previews.domain_name_style` (`pr` | `branch` | `readable`, default `pr`). Seed `APP_PREVIEWS_DOMAIN_NAME_STYLE`.
- `previews.domain_reserved_labels` (list, default above). Seed `APP_PREVIEWS_DOMAIN_RESERVED_LABELS`.
- `previews.domain_collision_attempts` (int, default 9). Seed `APP_PREVIEWS_DOMAIN_COLLISION_ATTEMPTS`.
- `previews.domain_private_ip` (`warn` | `block`, default `warn`). Seed `APP_PREVIEWS_DOMAIN_PRIVATE_IP`.
- `previews.domain_resolver_timeout` (duration, default 3s). Seed `APP_PREVIEWS_DOMAIN_RESOLVER_TIMEOUT`.
- `previews.domain_cert_warn_days` (int, default 14). Seed `APP_PREVIEWS_DOMAIN_CERT_WARN_DAYS`.
- `previews.domain_proxied` (bool, default off). Seed `APP_PREVIEWS_DOMAIN_PROXIED`.

Dashboard place: a **Preview domain** card under Settings, Domains, on the page that hosts the ingress settings today (`web/src/routes/settings/platform/ingress.tsx`, `web/src/components/platform/PlatformIngressPage.tsx`), in a new component file. Per-app view: the assigned preview names in the existing previews card.

### Surface

- **HTTP API.** `GET` and `PUT /api/v1/settings/previews/domain`; `POST /api/v1/settings/previews/domain/setup` (dry run by default, `confirm`, `replace`); `GET .../status` (step list for live progress); `POST .../check` (resolver check). Writes are root only, like `handleBaseDomainWildcard`. Preview reads gain `assigned_host` and `name_style`.
- **CLI.** `levelrail-cli settings ingress set --preview-domain <d>` beside `--apps-base-domain`, and a verb group `levelrail-cli domains preview-domain show|setup|check|names|disable` with `--json`, `--confirm`, `--replace`. `names <app>` lists assigned preview hosts.
- **MCP.** Read tools only in the first build: the preview domain status in `internal/mcptools/tools_settings.go` and the assigned host in `tools_previews.go`. Write tools are an open question.
- **Dashboard.** As typed, the card shows the zone-found hint, the same way the apps base domain field does through `zoneLookup`.

### Cloudflare one-click path

The credential stays a pasted API token with `Zone:DNS:Edit` and `Zone:Zone:Read`, as `docs/domains-and-ingress.md` documents.

1. **Connect Cloudflare** opens Cloudflare's API token page. Unverified: whether Cloudflare supports a link that prefills the permission set and token name. If the owner confirms it against Cloudflare's own docs, the link is prefilled; otherwise it opens the plain token page and the card lists the two scopes to pick.
2. Unverified: whether Cloudflare offers OAuth for third-party apps. This ADR does not design around it.
3. Paste box, then an immediate verify: token active (Cloudflare's token verify endpoint, unverified, not called by Levelrail today), zones listed (proves `Zone:Zone:Read`).
4. Zone picker, or auto-detect from the typed domain through `zoneLookup`.
5. One button, **Use <zone> for previews**: sets `previews.domain`, writes and then deletes a TXT probe at `_levelrail-probe.<preview domain>` (proves `Zone:DNS:Edit`), writes the wildcard record, requests the wildcard certificate and shows live progress from `.../status` until the sample host answers with a trusted certificate.

Error states, each with one fix:

- Token missing a scope: name the scope; the probe or the zone list shows which.
- Zone not on the account: list the zones the token sees.
- Record conflict: a different `*.<preview domain>` record is shown and never overwritten without an explicit **Replace**.
- Proxy: off by default; when the user turns it on, show the Full (strict) note from `docs/domains-and-ingress.md`; refused for private targets.
- Rate limit: provider 429 or CA limit, shown with the retry time; no loop.

Route53 gets the same flow minus the token page step.

## Alternatives rejected

- **A as the first build.** Needs a domain, public authoritative DNS and abuse handling that only the owner can approve. Written below as a separate decision.
- **C alone.** Split DNS and an embedded resolver help a LAN but give no public certificate, and every client must use the resolver. Kept as documentation and a later optional slice.
- **Per-preview A records plus per-host certificates.** Works today, but every preview is a CA order and a DNS write, and HTTP-01 fails for private targets.
- **Keep sslip.io as the preview default.** The resolver and certificate problems above stay.

## Option A: Levelrail-run managed zone (needs owner decision)

A small authoritative DNS service for a zone Levelrail owns answers `<name>.<dashed-ip>.<zone>`, including private IPs. Each install registers once and gets a delegated `_acme-challenge` name so it can do DNS-01 for its own wildcard without holding a key for the whole zone. It would give zero-setup names with real certificates to users with no DNS provider. It needs: a domain, two or more public name servers, a registration API with abuse limits, monitoring, and a takedown process. `internal/dnszones/delegation.go` exists but was not reviewed for this ADR. Not built unless the owner approves.

## Security

- Writes to the preview domain, setup, replace and disable are root only. Members can read the status and their own app's assigned names.
- Every change writes an audit entry: setting change with actor, record written or replaced (old and new value), certificate state change, disable and record removal.
- The token is stored with the existing encrypted secrets and never returned by any read (already tested for Cloudflare). The real-host proof reads it from a file path, never from a command line, log or doc.
- Previews stay hidden from search engines through the existing `secureReachablePreview`.
- **Takeover.** Per-preview records are not written under the wildcard, so teardown has none to leave. On disable, the wildcard record and probe records Levelrail wrote are removed and the removal is checked like `removePreviewDNS`. A record Levelrail did not write is never deleted.
- **Shadowing.** DNS wildcards do not match names that already exist in the zone, and the dedicated-subdomain rule keeps `www`, `api` and the dashboard host outside the wildcard. Ingress routes only hosts Levelrail assigned, so an unassigned name under the wildcard gets the default 404, not an app.

## Failure modes

- Credential revoked: state `credential_failed`, previews deploy with a "not trusted" note, alert fires.
- Certificate fails: state `certificate_failed` with the CA error, internal certificate in use, visible on the card and in the pull request comment.
- Record changed outside Levelrail: the periodic check shows `record_drift` with both values; no automatic rewrite.
- Name collision past the attempt limit: that preview fails with the colliding owner named.
- Resolver drops private answers: state `resolver_blocked`, with the rebind and split DNS advice.
- Preview domain changed while previews run: running previews keep their stored host until closed.

## What cannot be verified locally

- A real CA issuing and renewing a DNS-01 wildcard.
- Real Cloudflare and Route53 API behavior, scopes, propagation time and rate limits.
- Router and filter rebind behavior on real networks.
- The prefilled token link and token verify endpoint (unverified above).

## Testing plan

### Tier 1: unit, fake DNS provider and fake ACME

Write these first, failing:

- `TestPreviewDomainHostOrder` (template, preview domain, base, primary, empty).
- `TestPreviewDomainOffKeepsHosts` (setting empty: every current host unchanged).
- `TestPreviewNameLabelLimit` (63 characters, hash suffix, PR part kept).
- `TestPreviewNameCollisionSuffix` and `TestPreviewNameCollisionLimit`.
- `TestPreviewNameReservedLabels` (defaults and dashboard host label).
- `TestPreviewNameStableAcrossPushes` (stored host reused after a style change).
- `TestPreviewNameReadableDeterministic`.
- `TestPreviewDomainRejectsPrimaryAndOwned`.
- `TestPreviewDomainWildcardSubjectOnly` in `internal/ingress` (one wildcard subject, preview hosts not per-host subjects, with and without `dns01_all_hosts`).
- `TestPreviewDomainMissingProviderRefused`.
- `TestPreviewDomainSetupDryRunAndConfirm` and `TestPreviewDomainConflictNeedsReplace` with `fakeDNSManager`.
- `TestPreviewDomainDisableRemovesOwnRecordsOnly`.
- `TestPreviewDomainPrivateTargetWarns` and `TestPreviewDomainResolverBlocked` with a fake resolver.
- `TestPreviewDNSSkippedUnderBaseWildcard` (closes the existing gap for `previewDNS`).

### Tier 2: API and CLI

- API: setup, status steps, check, root-only writes, audit entries, token never returned.
- CLI: `domains preview-domain show|setup|check|names --json` against an httptest server, plus `settings ingress set --preview-domain`.
- If `acme_live_test.go` can run DNS-01 against a fake provider, add one wildcard issuance case there (needs Docker, CI only). If not, Tier 1 config tests are the local proof.

### Tier 3: real host proof (owner-provided token and zone)

A script `scripts/proof/preview-domain-cloudflare.sh` for the Oracle or vps2 test host, run later by the owner. It reads the token from a file path given as an argument, never prints it, and uses a throwaway subdomain of an owner-provided zone. Steps: connect, setup with confirm, wait for the certificate, deploy one sample preview, curl it with verification on, close the preview, disable, check the zone has no Levelrail records left. Exit criteria: trusted certificate for `*.<preview domain>`, preview URL returns 200, one CA order logged, zero records left after disable. A second run with the wildcard pointing at a private IP checks the private-address state and a trusted certificate.

## Slices

One Go builder at a time, one web slice at a time, 10 to 15 minutes each. Hotspot files are marked (H). Never touch `cmd/levelrail/boot_spread.go`, `cmd/levelrail/boot_source.go`, `internal/reconcile/application/spread_controller.go`, `internal/store/spread_cleanup.go`, `internal/api/replica_spread.go` or the node delete path in `internal/api/nodes.go` while the spread builder owns them. Migration numbers: 3366 is taken; use 3367 or higher and check remote refs for a claimed number first. Rebase on `origin/release/v1.6.0` right before every push.

1. **Settings keys.** `internal/runtimesettings/registry.go` (H), its test. All keys above, defaults off. Tests: registry defaults and env seeds.
2. **Naming package.** New `internal/previewnames/names.go` and `names_test.go`. Label limit, hash, reserved, readable words, collision suffix. Tests: the naming tests above.
3. **Host order.** `internal/api/preview_lifecycle.go` (H) `previewHostFor`, `internal/api/branch_deploys.go` `branchDeployHost`, new `internal/api/preview_domain.go`. Keys: `previews.domain`, `previews.domain_name_style`. Tests: `TestPreviewDomainHostOrder`, `TestPreviewDomainOffKeepsHosts`, `TestPreviewNameStableAcrossPushes`, `TestPreviewDNSSkippedUnderBaseWildcard`.
4. **Setup API.** New `internal/api/preview_domain_setup.go` and test, route registration in the router file (H). Reuses `applyDomainDNS`, `zoneLookup`. Tests: dry run, conflict, disable, root only, audit.
5. **Status and check.** New `internal/api/preview_domain_status.go` and test; migration 3367 or next free `preview_domain_status` if state must survive restarts (decide at slice time). Keys: `previews.domain_private_ip`, `previews.domain_resolver_timeout`. Tests: private and resolver cases.
6. **Ingress wildcard subject.** `internal/ingress/config.go` (H) and test. Tests: `TestPreviewDomainWildcardSubjectOnly`. Wiring the setting into ingress options lives in `cmd/levelrail/boot_source.go` and `boot_stages_services.go`: blocked until the spread builder releases `boot_source.go`.
7. **CLI.** `cmd/levelrail-cli/settings_ingress.go` (H) for `--preview-domain`; new `cmd/levelrail-cli/domains_preview_domain.go` and test for the verb group; `cmd/levelrail-cli/domains.go` dispatch line. Tests: Tier 2 CLI.
8. **Cloudflare verify.** `internal/api/settings_ingress_cloudflare.go` or `cloudflare_dns.go` verify call and scope report, `cmd/levelrail-cli/settings_ingress_cloudflare.go`, tests with a fake Cloudflare server. Needs the owner to confirm the verify endpoint.
9. **MCP reads.** `internal/mcptools/tools_settings.go`, `tools_previews.go`, `tools_settings_test.go`.
10. **Web queries.** New `web/src/queries/previewDomain.ts`; extend `ingressCloudflare.ts` for verify; reuse `cloudflareDns.ts`, `route53Dns.ts`, `dnsRecords.ts`.
11. **Web Preview domain card.** New `web/src/components/platform/PreviewDomainCard.tsx` and test, mounted in `PlatformIngressPage.tsx` (H). Not in `web/src/components/domains` (held by the domain detail redesign). Zone hint as typed, one-click Cloudflare flow, live progress.
12. **Per-app names.** `web/src/components/PreviewEnvironmentsCard.tsx` shows the assigned host with copy.
13. **Proof script.** New `scripts/proof/preview-domain-cloudflare.sh`. Needs an owner token file and zone to run.
14. **Docs.** `docs/previews.md`, `docs/domains-and-ingress.md`, CLI reference once `docs/cli` is free.

Later slices, one line each:

- Readable names on by default once proven.
- Preview list page with URL copy and expiry.
- Wildcard certificate health and renewal alerts on the alerts page.
- Private-IP warning with a browser-side resolver check.
- Periodic cleanup of dangling Levelrail records under the preview domain.
- Pull request comment showing the assigned URL and certificate state.
- Option C: optional embedded resolver for split DNS.

## Consequences

- One wildcard record and one certificate replace per-preview DNS writes and orders.
- Private installs get trusted previews once they connect a DNS provider.
- Existing hosts do not change while the setting is empty.
- Two more ingress subjects paths to keep tested: per-host and wildcard-covered.
- Users without Cloudflare or Route53 still depend on sslip.io or the apps base domain until option A or C exists.

## Open questions

1. Approve option A (domain, public DNS hosting, abuse process), or leave it out.
2. Confirm the Cloudflare prefilled token link and token verify endpoint against Cloudflare's docs, and whether OAuth exists for third-party apps.
3. MCP write tools for setup and disable, or read only.
4. Default name style `pr`, or `readable` once proven.
5. May the preview domain equal the apps base domain, or must it always be separate.
6. Provide a throwaway Cloudflare zone and token file for the Tier 3 run, and pick the host (Oracle or vps2).
7. Should status survive restarts (needs the migration in slice 5) or be recomputed on boot.
