---
title: "TLS certificates and wildcard domains"
sidebarTitle: "Certificates and wildcards"
description: "Get trusted HTTPS certificates with Let's Encrypt or your own CA, upload a certificate, set HSTS, and issue wildcard certificates with DNS-01."
"og:url": "https://docs.levelrail.com/domain-certificates"
---

Levelrail serves every domain over HTTPS. Start with [a real certificate in one step](#get-a-real-certificate-in-one-step). The rest of this page covers your own certificates, HSTS and wildcards.

<img src="/assets/screenshots/certificate-hub-light.png" alt="The certificate hub listing every served certificate with days left and a served check result" className="block dark:hidden" /><img src="/assets/screenshots/certificate-hub.png" alt="The certificate hub listing every served certificate with days left and a served check result" className="hidden dark:block" /><img src="/assets/screenshots/certificate-hub-library-light.png" alt="Own certificates in the library with a company CA request waiting for a signed certificate" className="block dark:hidden" /><img src="/assets/screenshots/certificate-hub-library.png" alt="Own certificates in the library with a company CA request waiting for a signed certificate" className="hidden dark:block" />

## TLS: what's actually shipped today

### Default: self-signed certificates

By default, every routed domain gets a certificate from Caddy's internal, self-signed issuer. It works immediately with no DNS propagation, no outbound connectivity to a certificate authority and no configuration.

The tradeoff: browsers and HTTP clients show a trust warning until you accept the certificate or switch to a real issuer. Use self-signed for internal tools, staging environments, or first local trials, not for public-facing apps.

### Real public ACME (Let's Encrypt or RFC 8555 CA)

Real ACME issuance is built in. Enable it with the **Issue real ACME certificates** toggle on the Domains page, or:

```bash
levelrail-cli settings ingress set --acme-enabled --acme-email you@yourdomain.com
```

The API is `GET/PUT /api/v1/settings/ingress`. An account email is required, and a directory URL is optional.

<Tip>
Real Let's Encrypt issuance, HTTP to HTTPS redirect and trusted-chain handshakes were run on a public VPS (`<dashed-ip>.sslip.io`, ports 80 and 443 open). The recorded run, including what failed before it worked, is in the [ACME verification runbook](/acme-verification-runbook#recorded-run-2026-10-05).
</Tip>

### Get a real certificate in one step

A domain that still serves the internal certificate shows a browser warning. **Get a real certificate** (on the domain row, the domain's Overview, and the result step after adding a domain) is the one guided action that ends it:

1. **Preflight.** The control plane checks, without calling Let's Encrypt: the name is one a public CA signs, TLS is not terminated by a proxy in front, DNS points at this server, port 80 answers on this server's address, no CAA record blocks Let's Encrypt, a contact email is set, and no Let's Encrypt limit is close. The email defaults to the one already saved, else your admin account's; you can change it. Rate limits (failed validations per hour, duplicate certificates per week) come with a **next safe time**.
2. **Staging first, optionally.** Tick the staging option to rehearse against Let's Encrypt's test CA, which has no meaningful limits. Its certificates are untrusted by browsers, and the badge says **Staging** so it is never mistaken for the real thing. Run the action again without staging for the trusted one.
3. **Request and progress.** The action turns public certificates on, clears the domain's internal or wrong-CA certificate and waits with a visible state: challenge pending, issued, or failed with a plain-language reason and the CA's own message. A finished request shows the issuer, expiry, and the date renewal starts (a third of the lifetime before expiry).

Staging is for rehearsal on a domain that has no real certificate yet (still on the internal certificate or on an earlier staging one). The preflight blocks it, and the server refuses it independently, when any working Let's Encrypt certificate exists on the server (switching the CA drops every stored ACME certificate) or the domain has a working uploaded or proxy certificate. An expired or stalled certificate may be replaced. Going from staging to production is always allowed.

Public certificates are a server setting, so the action applies to every domain on this server, not only the one you clicked. A failed port 80 self-check can be acknowledged when you know the port is open (some routers cannot reach themselves); the other checks cannot.

From a terminal:

```bash
levelrail-cli domains cert shop.example.com --staging --wait
levelrail-cli domains cert shop.example.com --wait
levelrail-cli domains cert shop.example.com --preflight
```

The API is `GET /api/v1/domains/{domain}/cert/preflight`, `POST /api/v1/domains/{domain}/cert` (root ability, audited) and `GET /api/v1/domains/{domain}/cert/status`.

### Where to see certificate status

| Where | What it shows |
| --- | --- |
| Domains page, a domain's Overview, the app's domain editor | A badge per domain: **Internal certificate**, **Staging**, **Let's Encrypt** (with days left), **Uploaded certificate**, **Proxy certificate** or **No certificate**, plus the last renewal attempt, its result and the next retry |
| `levelrail-cli domains certificates` and `GET /api/v1/certificates` | The same facts per certificate: `kind`, `days_left`, `last_renewal`, `next_retry_at` |
| Doctor, check "Certificate expiry" | Fails when an auto-renewed certificate expired, its renewal stalled or failed, or it has fewer than `APP_CERT_FAIL_DAYS` days left (default 14). For short lived certificates the window is `APP_CERT_FAIL_LIFETIME_RATIO` of the lifetime (default 0.2) when that is shorter. The typed fix **Renew now** clears the stored certificate and asks for a new one |
| Attention center | An item for a failing renewal or a certificate inside the failure window, with the CA's last error |

A renewal watchdog retries stuck or failing renewals on its own with exponential backoff (first retry after `APP_CERT_WATCHDOG_BACKOFF`, default 30 minutes, doubling to at most 12 hours, checked every `APP_CERT_WATCHDOG_INTERVAL`, default 10 minutes). It reuses the normal renewal path (it never runs a second ACME client), leaves a still-valid certificate in place and only asks the ingress to try again, clears a certificate that has already expired, and pauses while a Let's Encrypt rate limit is in the way. The rate-limit ledger lives in memory, so a restart forgets it and the CA's own answer remains the final word. See [Environment variables](/environment-variables#certificates-and-request-thresholds) for the knobs.

The certificate list shows a domain whose first certificate never issued as failed, with a retry. **Retry all stalled** requests renewal for each in turn and stops at a rate limit.

**Renew now** on the dashboard asks you to confirm first. Renewing removes the current certificate, for every name on it, before a new one is requested, so if the request fails HTTPS stops working until one is issued. The dialog also shows the CA's last error when there is one.

### HSTS (HTTP Strict Transport Security)

Turn on **Enable HSTS** on the Domains page (or `levelrail-cli settings ingress set --hsts-enabled`) to send `Strict-Transport-Security` on every https response, including the dashboard's HTML page, no restart required. It is never sent over plain HTTP. HSTS defaults to off on purpose.

`APP_ENABLE_HSTS=true` still works. The two are additive: HSTS is sent if either the dashboard toggle or the environment variable is on, so upgrading never turns HSTS off for a deployment that already had it on.

<Warning>
HSTS tells browsers to refuse plain HTTP and refuse certificate warnings on this host for one year (`max-age=31536000`). Enabling it before ACME is working (while still on self-signed certificates) can lock you out of your own dashboard. Only enable it once real, browser-trusted certificates are issuing.
</Warning>

### Bring your own certificate

For domains ACME can't reach (internal-only hosts, externally issued wildcards, or certificates provisioned before DNS cuts over), upload a certificate and key. Caddy loads it directly and skips automatic issuance for that host.

```bash
levelrail-cli domains tls-cert set <app> <domain> --cert-file fullchain.pem --key-file privkey.pem
levelrail-cli domains tls-cert get <app> <domain>
```

The API is `PUT /api/v1/apps/{name}/domains/{domain}/tls-cert`, and the dashboard has a per-domain TLS control.

An upload is all or nothing: if saving the key or the record fails, the previous certificate is restored and the error names the failing step. The certificate shows as Pending until an ingress pass loads it, then In use. Uploading needs the control plane master key (`APP_MASTER_KEY` or `APP_MASTER_KEY_FILE`).

### Domains that are dropped or downgraded

The ingress pass never degrades a domain silently. Each pass records a per-domain issue, shown on the domain list (and by `levelrail-cli domains list`): an uploaded certificate that cannot be read (automatic issuance is used instead), a basic auth password that cannot be read (the domain is not routed rather than served open), a wildcard with no DNS-01 provider, or a standalone target that is unavailable. A dropped domain also turns the ingress Ready condition False with the domain names; fixing the cause clears it on the next pass. Each issue on the domain list has a Fix button: **Use automatic certificate** (root only, clears the uploaded certificate) or **Upload again** for a certificate, **Set password** for basic auth, **Connect DNS provider** for a wildcard, **Open app** or **Check target** for an unavailable target.

Internal names (`.internal`, `.lan`, `.home.arpa`, `.corp` and similar) never go to Let's Encrypt and get an internal certificate; add more suffixes with the `ingress.internal_suffixes` setting. A host under a newly added suffix switches from its public certificate to the internal one unless an own certificate covers it.

## Your own certificates (wildcard, internal CA)

Upload a wildcard or internal CA certificate once, and it serves the dashboard and every app whose host it covers. It works with no internet: covered names are not sent to Let's Encrypt. A certificate uploaded for a single app still wins for that domain.

OCSP stapling is one global switch (`tls.library.ocsp_stapling`): turning it off also covers per app uploads, and it takes effect while the library holds a certificate.

On the dashboard, open **Domains** and then **Own certificates**. **Upload certificate** takes the certificate, key and optional chain as pasted text or files. The first step only checks them (key match, chain order, expiry, names covered, hosts that would change) and the second step saves. The **Coverage** card shows which certificate serves every host and lists the uncovered ones. Uploading needs the control plane master key and the root ability.

### Offline walkthrough

Create a CA and a wildcard for `lab.example.internal` with OpenSSL:

```bash
openssl req -x509 -newkey rsa:3072 -nodes -days 3650 -subj "/CN=Lab root" \
  -keyout ca.key -out ca.pem
openssl req -newkey rsa:2048 -nodes -subj "/CN=*.lab.example.internal" \
  -keyout wildcard.key -out wildcard.csr
printf 'subjectAltName=DNS:*.lab.example.internal,DNS:lab.example.internal\nextendedKeyUsage=serverAuth\n' > ext.cnf
openssl x509 -req -in wildcard.csr -CA ca.pem -CAkey ca.key -CAcreateserial \
  -days 397 -extfile ext.cnf -out wildcard.pem
```

Check it, upload it, then look at coverage:

```bash
levelrail-cli certs library validate --cert-file wildcard.pem --key-file wildcard.key --chain-file ca.pem
levelrail-cli certs library add --name "Lab wildcard" --cert-file wildcard.pem --key-file wildcard.key --chain-file ca.pem
levelrail-cli certs library coverage
```

Keep `ca.key` offline: the server never needs it. Trust `ca.pem` on the machines that visit these hosts, and add it under [Trust your own root CA](#trust-your-own-root-ca) so the server trusts it too.

To renew, sign a new certificate and replace the old one. Kept versions can be served again until they expire:

```bash
levelrail-cli certs library replace <id> --cert-file wildcard-new.pem --key-file wildcard-new.key --chain-file ca.pem
levelrail-cli certs library versions <id>
levelrail-cli certs library rollback <id> --version 1
levelrail-cli certs library remove <id>
```

The API is `GET` and `POST /api/v1/tls/library`, `POST /api/v1/tls/library/validate`, `GET /api/v1/tls/library/coverage`, `GET`, `PUT` and `DELETE /api/v1/tls/library/{id}`, `GET /api/v1/tls/library/{id}/versions` and `POST /api/v1/tls/library/{id}/rollback`.

## Trust your own root CA

If your Git server, health check targets or internal services use certificates from a private certificate authority, add its root certificate so the server trusts it alongside the system roots. This works fully offline: nothing is downloaded and no public CA is contacted.

On the dashboard, open **Domains** and then **Trusted CAs**. **Add CA** checks the certificate (subject, expiry, CA flag) before anything is saved. From the CLI:

```bash
levelrail-cli certs trust add --file root-ca.pem --name "Lab root" --dry-run
levelrail-cli certs trust add --file root-ca.pem --name "Lab root"
levelrail-cli certs trust list
levelrail-cli certs trust remove <id>
levelrail-cli certs trust bundle --out ca-bundle.pem
```

The API is `GET` and `POST /api/v1/tls/trust`, `DELETE /api/v1/tls/trust/{id}` and `GET /api/v1/tls/trust/bundle.pem`. Listing, adding and removing need the root ability. Downloading the bundle needs `read:sensitive`. Each entry is one CA certificate, and expired certificates are refused. A CA without name constraints can sign any name, and the check step warns you about it.

Git clones and health checks use the trusted roots. Two runtime settings, both on by default, apply without a restart:

| Setting | What it does |
| --- | --- |
| `tls.trust.inject_into_builds` | Points `SSL_CERT_FILE` and `GIT_SSL_CAINFO` of build and git child processes at a bundle of the system roots plus yours |
| `tls.trust.push_to_agents` | Sends your root CAs to connected agents for their outbound HTTPS. The agent link to this server keeps its own enrollment CA |

### Private Docker registries

The Docker daemon pulls images with its own trust store and does not read this list. For a registry signed by your CA, copy the certificate to every node that pulls from it:

```bash
sudo mkdir -p /etc/docker/certs.d/registry.example.internal:5000
sudo cp root-ca.pem /etc/docker/certs.d/registry.example.internal:5000/ca.crt
```

The directory name is the registry host and port, exactly as written in the image reference.

## DNS-01 for single hosts

By default only wildcard hosts use DNS-01. If port 80 is closed or the server is behind CGNAT, turn it on for every host. This is a runtime setting (`ingress.dns01_all_hosts`): you manage it from the ingress settings card or the CLI, a stored value applies without a restart, and `APP_INGRESS_DNS01_ALL_HOSTS` only seeds the default while nothing is stored.

```bash
levelrail-cli settings ingress dns01 show
levelrail-cli settings ingress dns01 enable
levelrail-cli settings ingress dns01 disable
```

API: `GET` and `PUT /api/v1/settings/ingress/dns01`. Enabling is refused while no DNS provider is connected (see below). This path is not yet verified against a real CA.

Moving a live domain from another server? DNS-01 lets the certificate be issued before DNS changes: see [Move a domain with no downtime](/move-a-domain-with-no-downtime).

## GoDaddy DNS

GoDaddy is a token-style DNS provider next to DigitalOcean, Hetzner, Porkbun and deSEC. Store the credential as `key:secret`, an API key pair created in the GoDaddy developer portal (a production key, not an OTE test key). It lists your active domains as zones and manages records and DNS-01 challenge records. Each change replaces only the one name and type it targets, so other records stay as they are. GoDaddy rejects TTLs below 600 seconds, so smaller values are raised to 600. SRV records and creating or deleting zones are not available through this provider.

## Namecheap DNS

Namecheap is a token-style DNS provider next to GoDaddy. Store the credential as `apiuser:apikey:clientip`: your Namecheap API user, its API key, and the public IP of this control plane, which must be on the API whitelist in your Namecheap account. It lists the domains of the account as zones and manages records and DNS-01 challenge records. Namecheap replaces every record of a domain in one call, so each change first reads all current records, merges the one record set and writes everything back. A change is refused when the read fails or returns no records, so a bad read can never wipe a domain. The domain must use Namecheap nameservers. SRV records and creating or deleting zones are not available through this provider. The lowest TTL is 60 seconds.

## Wildcard domains: DNS-01 providers

Wildcard domains like `*.example.com` need ACME's DNS-01 challenge (HTTP-01 cannot validate wildcards). DNS-01 works by creating a short-lived TXT record at your DNS provider, so you must grant API access.

Providers are configured platform-wide on the **Domains** page or with the CLI. You can connect several at once: each domain uses the provider that holds its DNS zone. When two providers hold the same zone, the one your public name servers point to is used. When no connected provider is known to hold the zone, the first one connected in this order is used: Cloudflare, Route53, Google Cloud DNS, then the token-style providers.

If you connected your Cloudflare account and its token may edit DNS, certificates use that token too, so you do not need to paste a second one. It is used only while no DNS provider is enabled here, and only for domains whose zone that account manages. Other domains keep HTTP-01.

<Tabs>
<Tab title="Cloudflare">

Use an API token scoped to `Zone:DNS:Edit` and `Zone:Zone:Read` for your zone, never the global API key.

```bash
levelrail-cli domains cloudflare-dns set --cf-api-token <token>
levelrail-cli domains cloudflare-dns get
levelrail-cli domains cloudflare-dns clear
```

The API is `GET/PUT/DELETE /api/v1/settings/cloudflare-dns`.

</Tab>
<Tab title="Route53">

Use an AWS IAM access key pair with `route53:ChangeResourceRecordSets`, `route53:ListResourceRecordSets` and `route53:GetChange`. The region and hosted zone ID are optional.

```bash
levelrail-cli domains route53-dns set --aws-access-key-id <id> --aws-secret-access-key <secret>
levelrail-cli domains route53-dns get
levelrail-cli domains route53-dns clear
```

The API is `GET/PUT/DELETE /api/v1/settings/route53-dns`.

</Tab>
<Tab title="Google Cloud DNS">

Use a service account JSON key with DNS administrator access to the project that holds your zone.

```bash
levelrail-cli domains google-cloud-dns set --key-file ./key.json
levelrail-cli domains google-cloud-dns test
levelrail-cli domains google-cloud-dns get
levelrail-cli domains google-cloud-dns clear
```

The API is `GET/PUT/DELETE /api/v1/settings/google-cloud-dns`.

</Tab>
</Tabs>

Credentials are envelope-encrypted at rest and never returned by GET: responses report only whether a credential is present.

## Trusted HTTPS on your local network

For a home server that should not be reachable from the internet. You need a
domain whose DNS is managed by a connected [DNS provider](#wildcard-domains-dns-01-providers).
Pick a subdomain such as `home.example.com`:

```sh
levelrail-cli domains lan set home.example.com            # preview
levelrail-cli domains lan set home.example.com --confirm  # apply
levelrail-cli domains lan status
```

The same is on the dashboard's ingress settings page. Levelrail creates
`*.home.example.com` pointing at this server's private address and issues one
wildcard certificate over DNS-01, so ports 80 and 443 stay closed to the
internet. Set the apps base domain or the dashboard domain to a name under it to
serve those on your network. Pass `--address` if the detected address is wrong
(for example when Levelrail runs in a container).

Some routers drop public DNS answers that contain private addresses (DNS
rebinding protection). Allow your domain in the router if names do not resolve.

## Fix my HTTPS

One check covers the common causes of broken HTTPS for a domain: DNS records, ports 80 and 443, CAA records, a proxy such as Cloudflare, certificate authority errors and rate limits, internal names, own certificates and the chain actually served.

```bash
levelrail-cli domains fix-https shop.example.com
```

Each finding is `ok`, `warn` or `error`. Where a fix exists it names it and prints the command, or the exact record to enter. The check changes nothing; see [HTTPS fixes in place](/domain-diagnosis#https-fixes-in-place) for applying one. The API is `GET /api/v1/domains/{domain}/https-check`.

Ports are probed from this server. To check them from the internet, set `doctor.reachability_dialback_url`; without it, reachability from outside is reported as unknown.

## Require a client certificate

A domain can require visitors to present a certificate signed by your CA (mutual TLS). A visitor without one is refused during the TLS handshake. Open the domain's settings and choose **Require a client certificate**, or use the CLI:

```bash
levelrail-cli domains client-cert set web admin.example.com --ca-file ca.pem --confirm
levelrail-cli domains client-cert get web admin.example.com
levelrail-cli domains client-cert clear web admin.example.com
```

The CA file holds public certificates only; a private key or an expired certificate is rejected.

- The requirement covers that one domain. The app's other addresses stay open, and wildcard domains are not supported.
- It turns on strict SNI for every domain on the server: a request whose TLS server name differs from its `Host` header, or that sends none, gets 421. So it needs the server-wide root ability and a confirmation (`--confirm`).
- Automatic certificates for the domain then renew over HTTP-01 or DNS-01, not TLS-ALPN-01.
- With socket activation there is no HTTP-01, so it is refused unless the domain uses DNS-01 or an uploaded certificate.
- It is refused when TLS ends at a proxy in front of this server. Require the certificate on that proxy.

The API is `GET`, `PUT` (body `{"ca_pem": "..."}`) and `DELETE` on `/api/v1/apps/{name}/domains/{domain}/client-certificate`.

## Next steps

<CardGroup cols={2}>
  <Card title="Add a domain and HTTPS" href="/domains-and-ingress">
    Point DNS at your server and go live.
  </Card>
  <Card title="Protect and shape traffic" href="/domain-edge-controls">
    WAF, rate limits, maintenance mode, redirects and sign-in.
  </Card>
  <Card title="Routing, failover and status" href="/domain-routing">
    Request flow, client IPs, failover, TCP streams and the doctor.
  </Card>
</CardGroup>

## OVHcloud DNS

OVHcloud is a token-style DNS provider. Store the credential as `appkey:appsecret:consumerkey`, or prefix it with `ca:` or `us:` for those regions (the default is the EU API). Create the application on the OVHcloud API page and request a consumer key with GET on `/domain/zone`, and GET, POST, PUT and DELETE on `/domain/zone/*`. Every request is signed with the application secret and consumer key, using the API's own clock so a skewed server time does not break it. It lists the zones of the account and manages records and DNS-01 challenge records; after each change the zone is refreshed so OVHcloud serves it. Creating or deleting zones is not available through this provider.

## Infomaniak DNS

Infomaniak is a token-style DNS provider. Create an API token on the Infomaniak API token page with the `domain:read`, `dns:read` and `dns:write` scopes and store it as the credential. Every domain of the account is listed as a zone. It manages records and DNS-01 challenge records; record TTLs are held between 60 seconds and one day, as the API requires. Creating or deleting zones is not available through this provider.

## Trust internal certificates on your devices

Names on your private network get certificates from Levelrail's built-in authority, so browsers warn until the device trusts its root certificate. The root is public and safe to share, its private key never leaves the server. The authority exists once the first internal name is served over HTTPS.

Only trust it on devices you own. Whoever controls the server can then sign a certificate for any site that device visits. Always compare the SHA-256 fingerprint on the device with the one in the dashboard, especially if you reach the server over plain HTTP.

In the dashboard, open **Domains**, **Certificates**, the trust view, and choose **Trust on a device**. Pick the device to get its file and steps.

### iPhone and iPad

1. Scan the QR code and tap **Allow** to download the profile.
2. Open **Settings**, **General**, **VPN & Device Management**, and tap the profile. iOS shows it as not signed, which is expected.
3. Tap **More Details**, then the certificate, and compare its SHA-256 with the one in the dashboard. Install the profile only if they match.
4. Open **Settings**, **General**, **About**, **Certificate Trust Settings** and turn on full trust for the certificate.

### Android

1. Scan the QR code and download the `.cer` file.
2. Open **Settings**, search for **CA certificate**, choose **Install anyway** and pick the file.

Browsers use it. Many apps only accept the certificates built into Android.

### Phone links

The QR code holds a link that works without signing in, because a phone usually has no session. It serves only the public certificate, stops working after 15 minutes, and ends early if the authority is replaced. Change the lifetime with the runtime setting `tls.internal_ca.link_minutes`. A phone cannot open a `localhost` address, so open the dashboard by its network address or domain first. An HTTPS address is used when the page or the saved dashboard address has one; over plain HTTP the dashboard and the CLI warn you, because someone on the network could swap the certificate. To print the links instead, run:

```sh
levelrail-cli certs internal-ca link
```

### Windows

Download the `.cer` file, double-click it, choose **Install Certificate**, **Local Machine**, and place it in **Trusted Root Certification Authorities**.

### Computers, with the CLI

```sh
levelrail-cli certs internal-ca trust --apply
```

This prints the certificate, its fingerprint, the exact commands and how to undo them, then asks before it runs anything. macOS and Linux ask for your password through `sudo`; on Windows open the terminal as administrator. There is no flag to skip the question, and it refuses to run without a terminal. Add `--dry-run` to only see the plan. It supports macOS, Windows, Debian, Ubuntu, Fedora and RHEL.

Without `--apply`, `certs internal-ca trust` saves `root.pem` and prints the commands without running them:

| System | Commands |
| --- | --- |
| macOS | `sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain root.pem` |
| Debian or Ubuntu | `sudo cp root.pem /usr/local/share/ca-certificates/levelrail-internal.crt` then `sudo update-ca-certificates` |
| Fedora or RHEL | `sudo cp root.pem /etc/pki/ca-trust/source/anchors/levelrail-internal.crt` then `sudo update-ca-trust` |
| Windows (as administrator) | `certutil -addstore -f ROOT root.pem` |

Firefox keeps its own store (NSS): import the file under Settings, Certificates, View Certificates, Authorities.

### Files and API

| What | CLI | API |
| --- | --- | --- |
| PEM and fingerprint | `certs internal-ca get --out root.pem` | `GET /api/v1/tls/internal-ca` |
| `.cer` for Windows and Android | `certs internal-ca get --format cer` | `GET /api/v1/tls/internal-ca/file?format=cer` |
| Apple profile | `certs internal-ca get --format mobileconfig` | `GET /api/v1/tls/internal-ca/file?format=mobileconfig` |
| Phone links | `certs internal-ca link` | `GET /api/v1/tls/internal-ca/link` |

## Request a certificate from your company CA

If your company's certificate authority signs certificates for you, Levelrail can
make the signing request (CSR). The private key is generated on the server,
stored encrypted like other library keys, and never shown or downloaded. You need
the root ability.

1. Create the request. `--key` is `ecdsa-p256` (default), `rsa2048` or `rsa3072`;
   `--org` and `--org-unit` are optional.

   ```bash
   levelrail-cli certs library request create --san '*.corp.example.com' --san corp.example.com
   ```

2. Download the CSR and send it to your CA team.

   ```bash
   levelrail-cli certs library request csr <id> --out req.csr
   ```

3. Upload the signed certificate, with any intermediate certificates.

   ```bash
   levelrail-cli certs library request complete <id> --cert-file signed.pem --chain-file chain.pem
   ```

The certificate joins your own certificates library and serves every host it
covers. It must be signed over this request's CSR, otherwise it is refused.

`certs library request list` shows every request. `certs library request cancel <id>`
cancels a pending one and erases its private key.

A pending request expires after `tls.library.request_ttl_days` (default 30, 0 keeps
it forever): it is marked `expired`, its private key is erased, and it can no longer
be completed. `certs library request delete <id>` removes a cancelled or expired
request from the list. A pending one must be cancelled first.
Database backups taken before the wipe still hold the encrypted key.

The API is `POST` and `GET /api/v1/tls/library-requests`, `GET .../{id}`,
`GET .../{id}/csr`, `POST .../{id}/complete`, `DELETE .../{id}` (cancel) and
`DELETE .../{id}/record` (delete).

## Served certificate check

Levelrail regularly connects to its own HTTPS listener as each routed host and compares
the certificate it gets with the one that host should serve:

| Source | What is expected |
| --- | --- |
| library | the active version of the library certificate |
| app_upload | the certificate uploaded for that domain |
| automatic | a valid certificate, and not an internal or self-signed one for a public name |

A host is flagged on a mismatch, a handshake error, names that do not cover it, or a
certificate close to expiry (`tls.library.expiry_warn_days`, for automatic certificates
only in the last quarter of their lifetime). Flagged hosts raise the
`cert_served_mismatch` alert, which clears when they are fine again.

```bash
levelrail-cli certs served          # last result
levelrail-cli certs served --run    # check now (root ability, once a minute)
```

The API is `GET /api/v1/tls/served` and `POST /api/v1/tls/served/check`.

| Setting | Default | Meaning |
| --- | --- | --- |
| `tls.served_check.interval_minutes` | 360 | time between checks, 0 turns the schedule off |
| `tls.served_check.timeout_seconds` | 10 | wait for one handshake |
| `tls.served_check.max_hosts` | 500 | most hosts checked in one cycle |

The last result is stored, so it is still shown after a restart.

## Safe replace

Replacing or rolling back a certificate in your own library is checked before and after, so it cannot silently break hosts.

Before anything changes, a preview lists the hosts that would lose coverage, the ones that would move to automatic issuance, and the ones that would get a different issuer or chain. A swap that stops serving a host is refused unless you confirm it.

```bash
levelrail-cli certs library replace <id> --cert-file new.pem --key-file new.key --dry-run
levelrail-cli certs library replace <id> --cert-file new.pem --key-file new.key --confirm-lost-hosts
levelrail-cli certs library rollback <id> --version 1 --dry-run
```

After the swap, the server makes a TLS handshake with its own ingress for each served host and compares the served certificate with the new one. If a host serves something else or the handshake fails, the previous version is restored, the event is recorded in the audit log, and the request answers 502 with the result per host. `tls.library.swap_check_hosts` caps how many hosts are checked and `tls.library.swap_check_timeout_seconds` how long the ingress has to pick up the change.

On an offline or air-gapped setup whose ingress the server cannot dial, pass `--no-swap-check`. The swap then happens with a warning and no automatic rollback.

In the API, `PUT /api/v1/tls/library/{id}` and `POST .../{id}/rollback` take `confirm_lost_hosts` and `swap_check` (send `false` to skip). The rollback also takes `dry_run`.

## Do something when a certificate renews

When a host starts serving a new certificate for the same names, Levelrail emits `cert.renewed`. That covers automatic renewals, replacing or rolling back a certificate in your library, and uploading a new one for an app. The event carries the host, the source (`automatic`, `library` or `app_upload`), the old and new SHA-256 fingerprint, the expiry, the issuer and the public certificate chain. It never carries a private key.

The first certificate seen for a host is not a renewal. `tls.renewal_watch.interval_seconds` (default 300, 0 turns it off) sets how often certificates are compared. Internal CA and self-signed rotations are skipped unless `tls.renewal_watch.include_internal` is on. One check sends at most `tls.renewal_watch.max_events_per_scan` events (default 50), the rest follow in later checks.

### Webhook

Subscribe an [event webhook](event-webhooks.md) to `cert.renewed`. Deliveries are signed like any other. The `data` object holds `host`, `source`, `old_fingerprint`, `new_fingerprint`, `not_after`, `issuer` and `chain_pem`.

### Pipeline

Add `on: cert_renewed`, optionally limited to hosts with globs, where `*` matches exactly one label (`*.example.com` matches `nas.example.com`, not `a.b.example.com`). An instance pipeline sees every host. A project or app pipeline sees only hosts its own apps serve. The job gets `CERT_HOST`, `CERT_SOURCE`, `CERT_FINGERPRINT`, `CERT_OLD_FINGERPRINT`, `CERT_NOT_AFTER`, `CERT_ISSUER`, `CERT_CHAIN_PEM` and `CERT_TEST`.

This project pipeline copies the chain to a NAS over SSH. `NAS_SSH_KEY`, `NAS_KNOWN_HOSTS` and `NAS_TARGET` (for example `admin@nas.local`) are project secrets.

```yaml
version: 1
name: send-chain-to-nas
on:
  cert_renewed:
    hosts: "*.example.com"
jobs:
  copy:
    image: alpine:3
    steps:
      - name: copy
        secrets: [NAS_SSH_KEY, NAS_KNOWN_HOSTS, NAS_TARGET]
        run: |
          apk add --no-cache openssh-client
          umask 077
          printf '%s\n' "$NAS_SSH_KEY" > id
          printf '%s\n' "$NAS_KNOWN_HOSTS" > known_hosts
          printf '%s' "$CERT_CHAIN_PEM" > chain.pem
          scp -i id -o UserKnownHostsFile=known_hosts chain.pem "$NAS_TARGET:/volume1/certs/fullchain.pem"
```

Only the public chain is sent, so the target must already hold the matching key. Reload commands go in the same step, over `ssh`.

### List and test

```bash
levelrail-cli certs hooks                              # what runs on renewal
levelrail-cli certs hooks test --host nas.example.com  # send a test event
```

Both need the root ability. The test sends the host's current certificate with `test` set (`CERT_TEST=true` in pipelines), so subscribed webhooks receive it and pipelines that set `hosts` run. Each caller can send one test a minute. It is recorded in the audit log. The API is `GET /api/v1/tls/renewal-hooks` and `POST /api/v1/tls/renewal-hooks/test`.

## Export a certificate

Take a certificate out of Levelrail for another server, a load balancer or a Kubernetes cluster. Open a certificate in Domains > Certificates and press Export, or use the CLI:

```bash
levelrail-cli certs export --library <id> -o site.pem                       # chain only
levelrail-cli certs export --host nas.example.com --include-key --yes       # zip with fullchain.pem and privkey.pem
levelrail-cli certs export --library <id> --format pfx --include-key --yes --password-file pw.txt -o site.pfx
levelrail-cli certs export --library <id> --format k8s-secret --name site-tls --namespace web --include-key --yes -o secret.yaml
```

Formats are `pem-bundle`, `pfx` (PKCS#12), `jks` and `k8s-secret` (a `kubernetes.io/tls` Secret). `pfx` and `jks` always carry the private key, so they need `--include-key --yes` and a password of 8 or more characters, read from `--password-file` or the `LEVELRAIL_EXPORT_PASSWORD` environment variable (never a flag value). The password is not stored or audited. `jks` is the same PKCS#12 file named `.p12`: Java 9 and later read it as a keystore directly, and the alias is chosen by Java. Add `--legacy` (API `legacy: true`) for the older encryption that Java 8 and old appliances accept. It uses weak RC2 or 3DES with a SHA1 MAC, so use it only for Java 8 or older tools. The private key is only included when you ask for it and confirm, which needs the root ability, is rate limited by `tls.export.key_per_minute` and is written to the audit log with the certificate fingerprint (never the key). Per-app access rules apply: a denied app's certificates are not found. The CLI writes files readable by you only and does not overwrite an existing file unless `--force` is given with `-o`. The API is `POST /api/v1/tls/export`.

## Import a folder of certificates

Moving from another server usually means a folder of mixed files. In Domains > Certificates > Library, press Import certificates and drop the folder (or pick files). Levelrail reads PEM, DER and PKCS#7 files in the browser, pairs each certificate with its private key by public key, and attaches intermediates by issuer. Each row shows the names it covers, its expiry, and whether the key and chain were found. Rename rows, press Validate all, then Import. Certificates without a matching key cannot be imported, and stray keys are ignored. Keys stay in the browser until you import and are dropped when the dialog closes. Encrypted keys and PFX files are not read here: convert them to PEM first.

## Rotate many certificates at once

Use this when a private key leaked or a CA is no longer trusted. Pick the certificates, review the plan, then run it. Needs the root ability.

- Dashboard: in Domains > Certificates, press Select, tick hosts and press Rotate. In Own certificates, use the row menu: Rotate this certificate, or Rotate all from this issuer. In the dialog, "Also everything using this key" and "Also everything from this issuer" widen the selection.
- CLI: `levelrail-cli certs rotate plan --issuer "Old CA"`, then `certs rotate apply --issuer "Old CA" --wait`. Flags: `--library`, `--domain`, `--issuer`, `--key-fingerprint`, `--all`, `--dry-run`, `--continue-on-error`, `--confirm-lost-hosts`, `--cert-file` and `--key-file` (one `--library` only).
- API: `POST /api/v1/tls/rotate/plan`, `POST /api/v1/tls/rotate/apply`, `GET /api/v1/tls/rotate/{job}`.

What each certificate gets: automatic hosts request a new certificate now; library certificates with new files are swapped with the handshake check and rolled back on failure; library certificates without files get a new key and a signing request for your CA (a pending task); hand uploaded host certificates wait for a new upload (a pending task). The job stops at the first failure unless continue on error is set. Each step is audited without key material.

Runtime settings: `tls.rotate.max_items`, `tls.rotate.item_timeout_seconds`, `tls.rotate.jobs_kept`.

## Expiry calendar and weekly digest

Subscribe a calendar app to every certificate expiry (library, uploaded, automatic, internal CA root).

- Make a feed: `levelrail-cli certs calendar token create --name "Work" --scope counts|names`. The address is shown once; only a hash is stored. `names` lists hosts, `counts` keeps titles generic.
- `levelrail-cli certs calendar token list|revoke <id>`, `levelrail-cli certs calendar url --feed-token T`.
- Feed: `GET /api/v1/hooks/tls-calendar/T` (no other login, rate limited per client, unknown or revoked tokens get 404). Reminders come from `tls.calendar.alarm_days` (default 14:3).
- Weekly digest: off by default. Settings `tls.digest.enabled`, `weekday`, `hour`, `days_ahead`, `channel_ids`. Test with `levelrail-cli certs digest test` or `POST /api/v1/tls/digest/test`.
