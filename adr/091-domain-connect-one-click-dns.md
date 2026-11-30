# ADR 091: Domain Connect one-click DNS setup

Status: Proposed (core library landed, flow not wired). Builds on ADR 090 (wildcard preview domains). Replaces the unverified "Cloudflare one-click path" section of ADR 090 with a real mechanism. Needs owner actions outside the repo (see Outward actions) before it can work end to end.

## Context

### Problem

1. Today a user who wants Levelrail to write DNS records pastes a Cloudflare or Route53 API token (`docs/domains-and-ingress.md`, token scopes section). That is the biggest friction point in the add domain flow. Many users will not create a scoped token.
2. Google Search Console shows the better pattern: press a button, land on the DNS provider, approve, return. No token is pasted. That pattern is the open Domain Connect protocol, version 2.
3. ADR 090 marked a prefilled Cloudflare token link and Cloudflare OAuth as unverified. Research below shows neither is the right mechanism. Domain Connect is.

### What the protocol is (researched, with sources)

All facts below were read on 2026-11-29. Anything not confirmed is marked unverified.

**Discovery.** Source: Domain Connect spec, https://raw.githubusercontent.com/Domain-Connect/spec/master/Domain%20Connect%20Spec%20Draft.adoc
- Read the TXT record `_domainconnect` on the zone. Its value is a host prefix.
- Call `GET https://<that host>/v2/<domain>/settings`. It returns JSON with `providerId`, `providerName`, `urlAPI`, and, if the sync flow is offered, `urlSyncUX`. Also `urlAsyncUX`, `width`, `height`, `nameServers`. No `urlSyncUX` means no sync flow for that domain. A 404 means the provider does not host the zone.
- Discovery works on the zone root only. The spec does not say how to find the root from a subdomain. The IETF draft says the same ("Discovery MUST work on the Zone Apex only", section 7): https://www.ietf.org/archive/id/draft-ietf-dconn-domainconnect-00.html. So Levelrail walks up the labels, using the public suffix list, until a `_domainconnect` TXT answers. The `host` query parameter then carries the part below the root.

**Sync apply URL.** Source: same spec.
- `{urlSyncUX}/v2/domainTemplates/providers/{providerId}/services/{serviceId}/apply?domain=<root>&host=<sub>&redirect_uri=<url>&state=<opaque>&groupId=<ids>&<variable>=<value>&sig=<sig>&key=<key>`
- The user lands on the provider, signs in, sees what will change and approves. The provider then redirects to `redirect_uri` with `state` (and `error` on failure) added. The spec says to verify the DNS change itself and not trust the redirect alone.

**Signing.** Source: same spec, "Digitally Sign Requests".
- The service provider signs the URL-encoded query string (without `sig` and `key`) with its private key. Algorithm RS256 is the only one supported.
- The public key is a TXT record. `key` names the host (for example `_dcpubkeyv1`) under the domain set in the template's `syncPubKeyDomain`. A long key is split over several TXT records with `p` (index), `a` (algorithm) and `d` (data).
- Signing is optional unless the template sets `syncPubKeyDomain`, which makes it required.

**Template format.** Source: same spec, "Template Definition", "Template Record".
- Fields: `providerId`, `providerName`, `serviceId`, `serviceName`, `version`, `logoUrl`, `description`, `variableDescription`, `syncBlock`, `syncPubKeyDomain`, `syncRedirectDomain`, `multiInstance`, `warnPhishing`, `hostRequired`, `records`.
- Record types include A, AAAA, CNAME, TXT, MX, NS, SRV, SPFM and others. Each record has `host`, `pointsTo` or `data`, `ttl`, optional `groupId`, `essential`, `txtConflictMatchingMode`.
- Built-in variables: `%host%`, `%domain%`, `%fqdn%`. Custom variables are named in the URL. A TTL variable must be a string and the only content of the value, and providers may not support it.
- Wildcard (`*`) hosts: the spec does not mention them. Unverified for the protocol and for Cloudflare.

**Conflicts.** Source: same spec, "Record Types and Conflicts".
- The provider decides how to show and resolve conflicts. After apply, the template records must be present in full.
- A and AAAA replace each other. A CNAME conflicts with A, AAAA, TXT, MX and other CNAMEs. TXT conflicts follow `txtConflictMatchingMode` (None, All, Prefix).
- Re-applying a template on the same host removes the previous instance unless `multiInstance` is set.
- In the async flow a conflict returns HTTP 409 with the conflicting records unless `force=1`.

**Async (OAuth) flow.** Source: same spec, "Asynchronous Flow: OAuth". IETF draft section 6.3 and 8.4: https://www.ietf.org/archive/id/draft-ietf-dconn-domainconnect-00.html
- The service provider registers by hand as an OAuth client with each DNS provider. The user consents once to named templates on the apex or listed hosts. The service provider then gets an access token and a refresh token and can apply those templates later through `urlAPI` (`POST .../apply`), until the user revokes. Revert is optional (501 if unsupported).
- So the async flow could in principle write records over time. It needs a client secret per DNS provider, which cannot ship inside self-hosted installs (see Decision). Which DNS providers allow it is unverified, except Cloudflare, which does not (below).

**Cloudflare.** Source: https://developers.cloudflare.com/dns/reference/domain-connect/index.md
- Sync flow only. Templates must set `syncBlock` to false if present.
- Signing is required. Cloudflare always checks it. The signature must be the last query parameter. Unsigned requests are not accepted.
- The template must be merged in Domain-Connect/Templates first, then the service provider emails Cloudflare (`domain-connect@cloudflare.com`) with the template links, the TXT FQDNs for `syncPubKeyDomain`, a logo and the default proxy status for A, AAAA and CNAME records. Cloudflare can first limit a template to one test account, then publish it. Template updates are picked up within about 8 hours, not guaranteed.
- Cloudflare ignores `state`, `multiInstance`, `warnPhishing`, `hostRequired`, `essential`, the TXT conflict fields, and does not check `redirect_uri` against `syncRedirectDomain` (it trusts the signed `redirect_uri`). Design consequence: Levelrail cannot rely on `state` coming back. It puts its own one-time token inside `redirect_uri`.
- A TXT record is a conflict only if the content is identical; otherwise it is added beside the existing one. Proxy status is set per template for A, AAAA and CNAME, and the owner of the zone can change it later.
- Not covered on that page: wildcard records, TTL, template variables, `groupId`. Unverified.

**Other providers.** The Domain Connect site lists these DNS providers as live: IONOS, Cloudflare, Domain Chief, FENO AS, Glauca Digital, GoDaddy, NameSilo, Plesk, Simply.com, Vercel, WordPress.com. Source: https://www.domainconnect.org/dns-providers. That page does not say which flow each one supports, so sync support for any provider other than Cloudflare is unverified. Squarespace and Namecheap did not appear in any source read, so they are not claimed.

**Template approval.** Source: https://github.com/Domain-Connect/Templates
- Pull request to the public repo. File name `<providerId>.<serviceId>.json` at the repo root. Test in the Online Editor (required, link in the PR), lint with `dc-template-linter`, bump `version` on changes.
- A PR that passes the automerge check is merged faster. Others wait for a maintainer, "considerably longer". No turnaround time is documented.
- Rules that apply to us: set `syncPubKeyDomain`; do not combine it with `warnPhishing`; set `syncRedirectDomain` when using `redirect_uri`; do not put variables in `host` to reach subdomains (use the `host` URL parameter); set `txtConflictMatchingMode` on TXT records that must be unique.

### What exists today (ADR 090 and the repo)

- Pasted-token DNS providers: `internal/api/cloudflare_dns.go`, Route53 equivalents, `applyDomainDNS` in `dns_automation.go`, `zoneLookup`. Readiness is checked by the existing DNS check for a domain.
- ADR 090 slice 3 (`preview_lifecycle.go`, `branch_deploys.go`) is in flight and is not touched by this ADR.
- The site repo (`levelrail-site`, `origin/main`) is an Astro static site served as Cloudflare Workers assets (`wrangler.jsonc`: custom domains `levelrail.com`, `www.levelrail.com`, `levelrail.glinr.com`, no server code). It already has a second Worker, `workers/www-redirect/`, with its own `wrangler.jsonc`. A small signer Worker next to it fits the existing pattern.
- No migration is needed by this ADR (see Slices). The highest claimed migration on `release/v1.6.0` is 3366.

## Decision

Add an opt-in **Connect with your DNS provider** path based on the Domain Connect sync flow. It writes the A record for an app domain and the wildcard A record for a preview domain with no token. The pasted token path, and manual records, stay as they are.

### Who signs: one identity, a small signer on levelrail.com

Every install is a different host, but a Domain Connect service provider is one identity (`providerId`, one signing key, one `syncPubKeyDomain`). A private key cannot ship in installs, and Cloudflare requires signed requests. So:

1. The install builds a **flow request**: domain, record kind (app or preview), target IP, host label, and a return URL (the install's own dashboard URL). It MACs this into a `state` blob using a per-install secret.
2. The install sends the browser to `https://levelrail.com/dc/start?...` carrying the request fields and the blob.
3. The Worker validates the fields, builds the Domain Connect apply URL against the provider named by discovery, signs it with the private key held as a Worker secret, and redirects the browser to the DNS provider.
4. The provider asks the user to approve, applies the template and redirects to `https://levelrail.com/dc/return?t=<token>`. Because Cloudflare ignores `state`, the one-time token `t` is part of the signed `redirect_uri` itself.
5. The Worker bounces the browser to the install's return URL with the result. The install then does its own DNS check. The redirect is a hint, never proof.

The Worker is stateless. The token `t` is an HMAC (Worker secret) over the install origin, the domain, an expiry of 15 minutes and a random nonce. The Worker reads it back from the query, so it needs no storage.

**Worker choice.** A new Worker `workers/domain-connect/` in `levelrail-site` with its own `wrangler.jsonc`, route `levelrail.com/dc/*`. Unverified: that a Worker route can sit beside the static assets custom domain on the same host. Fallback is a separate host `dc.levelrail.com` with a custom domain.

**Open redirect and abuse controls (Worker side).**
- The return URL must be `https`, or `http://localhost` and `http://127.0.0.1` with any port (laptop installs). It may not contain credentials. No other schemes.
- The Worker only bounces to the origin that started the flow: that origin is inside the MAC'd token, and the return step compares it with the stored value, never with a query field.
- The domain must look like a public registrable name. The Worker never signs for an IP literal, a bare TLD or a name under a reserved suffix.
- The Worker signs only the two Levelrail templates and only with variables that pass format checks (IPv4 or IPv6 literal, label regex, TTL range). It cannot be used to sign arbitrary records.
- Per-IP rate limit on `/dc/start` through Workers rate limiting (unverified binding name, check at build time) plus a global cap.
- It logs no domains. It keeps no state. The privacy statement says so.

**What leaves the install.** Only the domain, the target IP, the host label and the dashboard return URL, and only when the user presses the button. The Worker never sees any credential. The DNS provider sees the same plus the user's own session there.

**Opt in, no phone home.** The feature flag is off by default. Nothing contacts levelrail.com until a user presses the button. The setting `domainconnect.signer_url` can be pointed at the user's own signer, but a third party signer needs its own `providerId`, key and template, so this is a documented escape hatch, not a goal. For air-gapped or privacy minded installs, manual records (shown today) and the pasted token path (ADR 090) stay. No part of Levelrail depends on the signer to run.

### What stays from ADR 090

- Option B as the primary design: one **Preview domain**, one `*.<preview domain>` record, one wildcard certificate through DNS-01, naming policy, host order, settings under `previews.*`, status checks and the private-IP states.
- The pasted token path (Cloudflare `Zone:DNS:Edit` plus `Zone:Zone:Read`, Route53 keys). It is still the only way to get a wildcard certificate by DNS-01.
- Option A stays a separate owner decision.

### What this ADR supersedes in ADR 090

- The "Cloudflare one-click path" steps 1 and 2 (prefilled token link, OAuth). The connect step becomes the Domain Connect button. Step 3 onward (verify, zone picker, probe, wildcard, progress) applies to the token path only. After a Domain Connect return the install runs the DNS check instead of a token verify and probe.
- Open question 2 of ADR 090 (Cloudflare prefilled link and OAuth) is closed: neither is used.

### What it cannot do, stated plainly

- The sync flow is a one-time approval by a logged in user. Levelrail gets no credential and cannot write DNS later. It cannot create the short-lived `_acme-challenge` TXT records that wildcard DNS-01 needs on every renewal.
- So Domain Connect alone does not give a wildcard certificate. Recommended certificate plan, in order:
  1. **Per-host HTTP-01** when the install is reachable on port 80. Works for app domains and for preview hosts that are public.
  2. **DNS-01 wildcard on the token path** (ADR 090), for private IPs and for one wildcard certificate.
  3. **CNAME delegation of `_acme-challenge`** to a zone Levelrail can write (ADR 090 option A territory). A CNAME can be created by a Domain Connect template, once, and then challenges are written elsewhere. Not built here. Whether Cloudflare accepts a CNAME at `_acme-challenge.<name>` through a template is unverified.
- Domain Connect writes records. It does not make a private IP reachable or a certificate trusted. The status card says which of the three certificate routes applies.
- The async OAuth flow could allow ongoing writes in principle (spec section above). Cloudflare supports sync only, and each async provider needs a manual client registration with a secret that cannot be shipped in installs. It is out of scope. Unverified: which DNS providers offer async to third parties.
- Providers other than Cloudflare are not promised. The code is provider neutral (discovery decides), but only Cloudflare is the first proven target and only after Outward actions 1 to 5.

### Templates

Draft JSON is in the appendix. Provider id candidate `levelrail.com` (owner decides). Three services:
- `levelrail.com.app-domain`: A record (and AAAA when an IPv6 target is given) for `host` to `ip`. Apply with `host=<label>` or blank for the root. Variables: `ip`, `ttl` (if supported).
- `levelrail.com.preview-domain`: wildcard A record under the preview domain. The wildcard host `*` in a template record is unverified for the protocol and for Cloudflare. Fallback if unsupported: apply the app-domain template once per preview host (many applies, not one), or fall back to the token path, or show the record to add by hand. The first build ships the wildcard template and the fallback copy together.
- `levelrail.com.verify-txt` (optional): one TXT record `_levelrail-verify` with a `token` variable, `txtConflictMatchingMode` `All`. Used only if a later feature needs ownership proof. Not in the first build.

## Integration plan

### Backend

- New package `internal/domainconnect/`: `discovery.go` (TXT lookup, settings fetch, zone root walk, cache), `url.go` (apply URL builder and the signer request builder), `state.go` (MAC of the flow request and return token), `ssrf.go` (guarded HTTP client), `types.go`. No signing key in this package.
- API routes in new `internal/api/domain_connect.go`: `POST /api/v1/domains/{domain}/dns/connect/start` (returns `{url, provider_name}` after discovery and plan), `GET /api/v1/domains/dns/connect/return` (validates state, records audit, redirects to the dashboard, never marks DNS as done), `GET /api/v1/domains/{domain}/dns/connect/status` (discovery result plus last result, then the existing DNS check). Route registration lives in the router file (hotspot).
- CLI: `levelrail-cli domains connect <domain> [--preview] [--json] [--no-open]` in new `cmd/levelrail-cli/domains_connect.go`. Prints the URL when no browser can open. Polls the status route until the DNS check passes or times out.
- Web: new `web/src/queries/domainConnect.ts`; new `web/src/components/platform/DomainConnectButton.tsx` ("Connect with <provider name>", states: hidden, checking, available, redirecting, waiting for DNS, done, error); mounted in the add domain wizard through the existing wizard file outside `web/src/components/domains` (the file is named at slice time after checking it is free; if it lives under `domains/`, mount it from `PlatformIngressPage.tsx` instead), and in the ADR 090 Preview domain card `web/src/components/platform/PreviewDomainCard.tsx`. The readiness stepper polls the existing DNS check after return.

### Settings (runtime, apply live, env only seeds the default)

| Key | Default | Seed |
| --- | --- | --- |
| `domainconnect.enabled` | off | `APP_DOMAINCONNECT_ENABLED` |
| `domainconnect.signer_url` | `https://levelrail.com/dc` | `APP_DOMAINCONNECT_SIGNER_URL` |
| `domainconnect.discovery_timeout` | 4s | `APP_DOMAINCONNECT_DISCOVERY_TIMEOUT` |
| `domainconnect.settings_cache_ttl` | 1h | `APP_DOMAINCONNECT_SETTINGS_CACHE_TTL` |
| `domainconnect.flow_ttl` | 15m | `APP_DOMAINCONNECT_FLOW_TTL` |
| `domainconnect.max_response_bytes` | 65536 | `APP_DOMAINCONNECT_MAX_RESPONSE_BYTES` |
| `domainconnect.start_rate_per_hour` | 20 | `APP_DOMAINCONNECT_START_RATE_PER_HOUR` |

### Safety

- **Offer only when discovery works.** The button is hidden unless the `_domainconnect` TXT and the settings JSON resolve, `urlSyncUX` is present, and the provider returns a usable `providerName`. A provider the template is not published for fails at the provider; the UI shows the manual path and the token path then.
- **Never overwrite silently.** Before building the URL the install reads the current records for the host through public DNS and shows "this will replace A record X" when a conflicting record exists (A and AAAA replace each other, CNAME conflicts with both; spec rules above). The user must confirm in the Levelrail UI, and the provider shows its own approval page. Cloudflare's conflict display is not documented, so Levelrail does not rely on it.
- **Audit.** Entries: `domainconnect.start` (actor, domain, kind, provider), `domainconnect.return` (result, error text), `domainconnect.verified` (DNS check passed).
- **Authz.** Root or an admin only, the same role that may connect a DNS provider today. Members get no button. The start route needs a CSRF safe POST.
- **SSRF guard.** The discovery fetch uses only public DNS answers. It refuses private, loopback, link-local and metadata addresses after resolution and again on connect (pinned dial), https only, no redirects to other hosts, timeout from `domainconnect.discovery_timeout`, body capped at `domainconnect.max_response_bytes`, and the host must equal or be a subdomain of the registrable domain the TXT sits on. The `urlSyncUX` value must be https and not an IP literal.
- **Rate limits.** `domainconnect.start_rate_per_hour` per actor, plus a short per-domain cooldown.
- **Result is a hint.** The return route records the provider's `error` and never claims success. Success is the DNS check passing.

## Testing plan

Tier 1, laptop, no internet:
- A fake Domain Connect provider with `httptest`: a settings endpoint and an apply endpoint that checks the signature position, parameters and `redirect_uri`, then redirects back. A fake resolver for the `_domainconnect` TXT and for the DNS check.
- Unit tests: apply URL building (encoding, parameter order, signature last), state MAC (tamper, expiry, wrong origin), zone root detection (public suffix cases), SSRF guard (private IP, redirect, oversize, http), return URL allow list.
- API tests: start (flag off, no discovery, conflict, authz, rate limit, audit), return (bad state, expired, foreign origin, provider error).
- CLI test: `domains connect` prints the URL, polls, exits non-zero on timeout.
- Web test: button states hidden, available, waiting, done, error.
- Worker tests (in `levelrail-site`, outside this ADR's builder slices): sign and verify roundtrip with a test key, open redirect cases, rate limit.

Tier 3, written proof script for the owner, `scripts/proof/domain-connect-cloudflare.sh`, run only after outward actions 1 to 5. It uses a throwaway subdomain of the owner's Cloudflare zone and a test host. Steps: enable the flag, `domains connect`, open the printed URL, approve in Cloudflare, wait for the DNS check, curl the host, then remove the record in the Cloudflare dashboard. Exit criteria: discovery returns Cloudflare, the apply page shows the Levelrail name and logo, the A record exists with the right IP and TTL, the DNS check passes within 5 minutes, the audit log shows three entries, a conflicting A record shows the confirmation first and is replaced only after approval. Second run with the wildcard template: record `*` is created, or the proof records the result as "wildcard unsupported" and the fallback copy is checked.

## Slices

One Go builder at a time, 10 to 15 minutes each. Do not touch: `cmd/levelrail/boot_spread.go`, `cmd/levelrail/boot_source.go`, `internal/reconcile/application/spread_controller.go`, `internal/store/spread_cleanup.go`, `internal/api/replica_spread.go`, `internal/api/nodes.go`, `internal/ingress/config.go`, `internal/api/preview_lifecycle.go`, `internal/api/branch_deploys.go`, `web/src/components/domains`, `internal/api/env*`, `internal/templates`, `docs/cli`. No migration is needed: the flow state is a MAC'd blob and the last result is kept in memory plus the audit log. If a later change must keep the result across restarts, use 3368 or higher after checking remote refs.

1. **Settings keys.** `internal/runtimesettings/registry.go` (hotspot) and its test. All keys above, `domainconnect.enabled` off. Tests: `TestDomainConnectSettingsDefaultsOff`, `TestDomainConnectSettingsEnvSeed`.
2. **SSRF client and state.** New `internal/domainconnect/ssrf.go`, `state.go`, tests. Tests: `TestGuardedClientRefusesPrivate`, `TestGuardedClientCapsBody`, `TestStateMACRejectsTamper`, `TestStateExpires`, `TestReturnURLAllowList`.
3. **Discovery and zone root.** New `internal/domainconnect/discovery.go`, `types.go`, test with the fake provider. Tests: `TestDiscoverySyncAvailable`, `TestDiscoveryNoSyncUX`, `TestDiscovery404`, `TestZoneRootWalk`.
4. **Apply URL.** New `internal/domainconnect/url.go`, test. Tests: `TestApplyURLEncoding`, `TestApplyURLSignatureLast`, `TestApplyURLHostVsRoot`.
5. **API.** New `internal/api/domain_connect.go` and test, route line in the router (hotspot). Tests: `TestDomainConnectStartFlagOff`, `TestDomainConnectStartConflictNeedsConfirm`, `TestDomainConnectReturnBadState`, `TestDomainConnectAudit`, `TestDomainConnectRootOnly`.
6. **CLI.** New `cmd/levelrail-cli/domains_connect.go` and test, one dispatch line in `cmd/levelrail-cli/domains.go`. Test: `TestDomainsConnectPrintsURLWhenNoBrowser`.
7. **Web query and button.** New `web/src/queries/domainConnect.ts`, `web/src/components/platform/DomainConnectButton.tsx` and test. Test: `DomainConnectButton states`.
8. **Mount in wizard and Preview domain card.** The wizard host file (checked at slice time) and `web/src/components/platform/PreviewDomainCard.tsx` (exists after ADR 090 slice 11). Test: stepper polls the DNS check after return.
9. **Signer Worker (site repo).** New `workers/domain-connect/index.js`, `wrangler.jsonc`, tests in `levelrail-site`. Needs the owner to create the secrets. Not deployed by the builder.
10. **Proof script and docs.** `scripts/proof/domain-connect-cloudflare.sh`, `docs/domains-and-ingress.md` section. Docs say "optional, opt-in, sends domain and IP to levelrail.com when pressed".

## Outward actions (owner, not done by this ADR)

1. Decide the `providerId` (candidate `levelrail.com`) and the template ids.
2. Owner: open the template pull request in the public Domain-Connect/Templates repo (files from the appendix, Online Editor test link, `dc-template-linter` clean). Wait for merge.
3. Owner: create a signing key pair. Publish the public key as TXT records under the `syncPubKeyDomain` (a name in the levelrail.com zone, key host such as `_dcpubkeyv1`, `p`/`a`/`d` format). Keep the private key as a Worker secret only.
4. Owner: create and deploy the signer Worker on levelrail.com (slice 9 code), set its secrets (private key, token HMAC).
5. Owner: email `domain-connect@cloudflare.com` with the template links, the TXT FQDNs, an SVG logo, default proxy status (off for app A records is recommended) and a Cloudflare account ID for the test, as their docs ask.
6. Owner: run the Tier 3 proof on the owner's Cloudflare zone and report the result, including whether wildcard `*` was accepted.

## Consequences

- Most users with Cloudflare, GoDaddy, IONOS and similar providers can set DNS with one approval and no token, if their provider has the template published. Provider by provider support is unverified until proven.
- A small public service (a stateless Worker) becomes part of the setup path, with a key to guard and rotate. It is optional and off by default.
- Certificates are not solved by this ADR. HTTP-01 per host and the token path carry that.
- The approval process for templates and the Cloudflare onboarding take calendar time that we do not control.

## Open owner decisions

1. `providerId` and display name: `levelrail.com`, or a name under glinr.com.
2. Approve a Levelrail-run signer on levelrail.com (stateless, as designed above), or only support self-run signers.
3. Wildcard template: ship it even if `*` support is unproven, with the fallback copy, or wait for the proof.
4. Default proxy status for the A records on Cloudflare (recommended off).
5. Provide the Cloudflare zone and a throwaway subdomain for the proof.
6. Whether to pursue async OAuth with any provider later (needs a per-provider client registration; not recommended now).

## Appendix: draft templates

Drafts only. Not valid until tested in the Online Editor and linted. Values are placeholders.

```json
{
  "providerId": "levelrail.com",
  "providerName": "Levelrail",
  "serviceId": "app-domain",
  "serviceName": "Point a domain at your Levelrail server",
  "version": 1,
  "logoUrl": "https://levelrail.com/logo.svg",
  "description": "Adds an A record so the chosen host points at your Levelrail server.",
  "variableDescription": "ip is the IPv4 address of your server",
  "syncPubKeyDomain": "dc.levelrail.com",
  "syncRedirectDomain": "levelrail.com",
  "hostRequired": false,
  "multiInstance": false,
  "records": [
    { "type": "A", "host": "@", "pointsTo": "%ip%", "ttl": 300 }
  ]
}
```

```json
{
  "providerId": "levelrail.com",
  "providerName": "Levelrail",
  "serviceId": "preview-domain",
  "serviceName": "Wildcard preview domain for Levelrail",
  "version": 1,
  "logoUrl": "https://levelrail.com/logo.svg",
  "description": "Adds a wildcard A record so every preview name under this host points at your Levelrail server. Wildcard host support is unverified.",
  "variableDescription": "ip is the IPv4 address of your server",
  "syncPubKeyDomain": "dc.levelrail.com",
  "syncRedirectDomain": "levelrail.com",
  "hostRequired": true,
  "multiInstance": false,
  "records": [
    { "type": "A", "host": "*", "pointsTo": "%ip%", "ttl": 300 }
  ]
}
```

```json
{
  "providerId": "levelrail.com",
  "providerName": "Levelrail",
  "serviceId": "verify-txt",
  "serviceName": "Verify domain ownership for Levelrail",
  "version": 1,
  "logoUrl": "https://levelrail.com/logo.svg",
  "description": "Adds one TXT record that proves you control this domain.",
  "variableDescription": "token is the verification value shown in Levelrail",
  "syncPubKeyDomain": "dc.levelrail.com",
  "syncRedirectDomain": "levelrail.com",
  "hostRequired": false,
  "multiInstance": false,
  "records": [
    {
      "type": "TXT",
      "host": "_levelrail-verify",
      "data": "%token%",
      "ttl": 300,
      "txtConflictMatchingMode": "All"
    }
  ]
}
```

A second record `{ "type": "AAAA", "host": "@", "pointsTo": "%ip6%", "ttl": 300 }` can be added to the app template only if the linter accepts an optional variable; unverified, so the first build is IPv4 only.
