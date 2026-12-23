---
title: "Plugins"
tag: "Experimental"
description: "Run signed, operator-approved plugins in locked-down containers. The first release supports notification channels."
"og:url": "https://docs.levelrail.com/plugins"
---

A plugin is a separate program that extends the control plane without being loaded into it. It runs in its own container, talks to the control plane over a local socket, and can only do what you approved. It supports three kinds: a notification channel that delivers alert events somewhere the built-in channels do not, a panel provider, and a DNS provider that writes DNS records (see [DNS provider plugins](/plugins-first-party#dns-provider-plugins)).

Plugins are experimental and off by default. Set `APP_EXPERIMENTAL=plugins` and restart (see [experimental features](/experimental-features)). The decisions behind this design are in ADR 034.

## What a plugin can and cannot do

Plugins run third-party code on your server, next to a control plane that holds your master key and every stored credential. The design assumes a plugin may be hostile or buggy:

- It runs in a container with a read-only root filesystem, every Linux capability dropped, no new privileges, a process limit and memory and CPU limits. It runs as an unprivileged user and never gets the Docker socket.
- Its only mount is a private socket directory. It has no access to the control plane database, the master key, your apps' files or other plugins.
- With no declared outbound hosts it has no network at all. With declared hosts it joins a dedicated network that is separate from your apps, with container to container traffic switched off on a network created in open mode (proxy mode keeps it on because the proxy sidecar shares the network; per-plugin proxy credentials keep plugins apart). By default the declared hosts are enforced per host (setting `plugins.egress_mode`, default `proxy`). Only an explicit `open` (the setting, or `APP_PLUGIN_EGRESS_MODE=open` as the starting value) shows the hosts at approval without enforcing them, and then the dashboard says so and the plugin can reach the internet. In proxy mode the network has no gateway and the plugin can only reach its declared hosts through an allowlisting proxy sidecar; see [Restricting plugin egress](#restricting-plugin-egress).
- It receives only the event being delivered, its own non-secret config, and the credential for that one call. The control plane sends the credential with each call and never stores it in the plugin. A plugin must not persist or log it.
- It receives alert text under the `read` ability. Log excerpts reach it only if you also approved `read:sensitive`.
- A broken plugin cannot block alerting: calls have a timeout, a concurrency limit and a circuit breaker, and a failing plugin is restarted with backoff.

Every install, approval, enable, disable and removal is written to the audit log, and so is every use of an ability, one entry per delivered event.

## Trust a publisher key

Nothing third party loads until you trust a key. The trust list starts empty, and an install is refused unless its signature verifies against a key on the list.

A publisher signs the plugin's manifest and its image digest with an ed25519 key. To trust a key you have verified out of band:

```bash
levelrail-cli plugins trust add --name "Example Org" --public-key <base64 public key>
levelrail-cli plugins trust list
```

Removing a key stops every plugin it signed at the next supervisor pass:

```bash
levelrail-cli plugins trust remove <key-id>
```

## Install a plugin

A package is two things: an image pinned by digest (`name@sha256:...`, tags are refused) and a `plugin.yaml` manifest, plus a detached signature. The manifest is validated against a JSON Schema (the same rules the dashboard, CLI and API share).

```yaml
api_version: 1
name: example-notify
version: 0.1.0
kind: notification_channel
publisher: Example Org
description: Logs each alert event.
image: registry.example.com/example/plugin-notify@sha256:<64 hex>
abilities: [read]
outbound_hosts: []
contributes:
  panels:
    - id: delivery
      title: Delivery
      description: Where this plugin sends alerts.
      rows:
        - { label: Target, value: Example chat }
```

Inspect first. It verifies the package and shows the publisher, the abilities it asks for, the digest pin and the signature status, and writes nothing. From a file or from an https URL (a `<url>.sig` file next to the manifest is the signature):

```bash
levelrail-cli plugins inspect --manifest plugin.yaml --signature plugin.sig
levelrail-cli plugins inspect --url https://plugins.example.com/notify/plugin.yaml
```

Install records and verifies the package. By default it approves nothing and starts nothing. The signing key is found among your trusted keys, or pass `--key-id`:

```bash
levelrail-cli plugins install --manifest plugin.yaml --signature plugin.sig
levelrail-cli plugins install --url https://plugins.example.com/notify/plugin.yaml --approve read
```

`--approve` is the operator approving the exact ability set at install: it must list exactly the abilities the manifest requests, never fewer or more. In the dashboard, Install plugin shows the same review (publisher, verification, abilities, network) and an Approve and install button. Pass `--digest sha256:...` to refuse the install unless the manifest pins exactly the digest you expect. The install is refused if the signature does not verify, the key is not trusted, the manifest has an unknown field, or it asks for an ability plugins cannot hold.

Unsigned packages are refused. To run one you built yourself, set `APP_PLUGIN_ALLOW_UNSIGNED=true` on the control plane and restart. Unsigned plugins are labelled as such everywhere, and a signed plugin can never be replaced by an unsigned one.

## Approve abilities

Approval is explicit, either at install with the exact set or as a separate step. The dashboard shows exactly what the manifest requests before you confirm, and the CLI will not approve without an explicit list:

```bash
levelrail-cli plugins show example-notify
levelrail-cli plugins approve example-notify --abilities read
levelrail-cli plugins enable example-notify
```

Plugins can currently hold two abilities from the scoped-token vocabulary: `read` (receive the event) and `read:sensitive` (also receive log excerpts). `root` and every write ability are refused. A plugin that asks for something it did not declare in its signed manifest is stopped at the handshake.

## Upgrade, disable, uninstall

```bash
levelrail-cli plugins upgrade --url https://plugins.example.com/notify/plugin.yaml
levelrail-cli plugins disable example-notify
levelrail-cli plugins uninstall example-notify
```

An upgrade is a new signed package for an installed plugin. If it asks for an ability or an outbound host the installed version did not, the plugin is stopped and loses its approval until you approve the wider set (the dashboard shows the added abilities highlighted, and approving there grants exactly the listed set). An upgrade that asks for the same or less keeps your approval and the plugin keeps running on the new image. Use `disable` to stop a plugin and keep its approval, and `uninstall` to delete it. If the container cannot be removed right away the plugin stays in a removing state and cleanup is retried.

## Health and fixes

Each plugin shows its health (healthy, unhealthy, stopped), its verification status (verified, unsigned, key not trusted, not verified) and, when something is wrong, a Fix button on the Plugins page: restart an unhealthy plugin (clears the failure backoff and circuit breaker), jump to the trusted keys when its signing key was removed, approve a plugin that is waiting, or reinstall a signed package when verification no longer passes. `levelrail-cli plugins restart <name>` does the same restart. The MCP tools `list_plugins` and `get_plugin` expose the same data read only.

## Contributed panels

A manifest can contribute panels. A plugin never ships JavaScript, HTML or an iframe into the dashboard: it declares data and a closed set of widgets, and the dashboard renders them with its own components, labelled with the plugin and its publisher.

A static panel is a title, a description and label/value rows of plain text, shown on the Plugins page.

A dynamic panel (plugin kind `panel_provider`) has a `source` and `widgets`. The control plane calls the plugin's `PanelService.PanelData` for the source, binds the returned JSON document to the widgets and sends the dashboard only typed text and numbers. Where it shows is set by `slot`: `plugins` (the default, Settings > Plugins), `app-detail` (the app Overview page, scoped to that app), `settings` (Settings > General) or `dashboard` (the home page).

Widgets: `stat`, `table`, `list`, `chart`, `markdown`, `status` and `button`. Each reads a dotted `field` path from the source's JSON. A button names an `action` and an optional `confirm` text (the dashboard asks before running it) and calls `PanelService.PanelAction`.

```yaml
api_version: 1
name: deploy-panel
version: 1.0.0
kind: panel_provider
publisher: Example Org
image: registry.example.com/team/deploy-panel@sha256:<64 hex>
abilities: [read]
contributes:
  panels:
    - id: deploys
      title: Recent deploys
      slot: app-detail
      source: { id: deploys, abilities: [read] }
      widgets:
        - { type: stat, title: Deploys this week, field: total, unit: deploys }
        - type: table
          title: Latest
          field: rows
          columns: [{ key: sha, label: Commit }, { key: status, label: Status }]
        - { type: markdown, field: note }
        - { type: button, action: refresh, label: Refresh, confirm: "Refresh the list now?" }
  commands:
    - { id: deploys, description: Show recent deploys, panel: deploys }
    - { id: refresh, description: Refresh the list, panel: deploys, action: refresh }
```

The plugin answers `PanelData` with, for example, `{"total": 12, "rows": [{"sha": "a1b2c3", "status": "ok"}], "note": "All **green**."}`.

What the control plane enforces on every panel call:

- Only an enabled `panel_provider`, only a panel and action the manifest declares, and only abilities the operator approved. A panel source may use `read` only (never `read:sensitive`, never a write ability). Revoking the approval stops the panel immediately.
- A call timeout (`APP_PLUGIN_CALL_TIMEOUT`, default 10 seconds), a concurrency cap and the circuit breaker shared with other plugin calls. Every call is audited as a plugin ability use before it is made, and a failed audit refuses the call.
- A response size cap of 128 KiB, a table cap of 200 rows (the dashboard shows 50 at a time), cell and item length caps, and a nesting limit. Oversize or malformed data is rejected with a clear error, and a missing field fails only its own widget.
- Markdown is reduced to paragraphs, lists, bold, code and http(s) links. Raw HTML, images, entities and `javascript:` or `data:` links are removed on the server, and the dashboard renders what is left as text nodes, never as HTML.
- Scope: an app page passes `app_id`, and the control plane checks the caller may see that app before the plugin ever sees the id.

Each panel shows its own loading, error and Retry state, so one failing plugin never blanks a page.

### Commands

`commands` add CLI subcommands run through the same checks: `levelrail-cli plugins run <plugin> <command> [--app NAME]` prints the panel data (the caller's token needs `read`) or presses the button named by `action` (the caller's token needs `write:sensitive`; these are API token abilities, separate from the `read` and `read:sensitive` abilities a plugin requests). Add `--json` for machine output.

## Use it as an alert channel

Once a plugin is enabled, add a notification channel whose kind is `plugin:<name>` (for example `plugin:example-notify`). The channel's target field holds the credential the plugin needs, such as a token. It is stored sealed like any other channel credential and sent to the plugin on each call only. Alert rules then deliver through the plugin like any other channel, with the same delivery history. Test sends and deploy notices are not supported for plugin channels yet.

## Write a plugin

This is the author contract. The wire format is `proto/plugin/v1/plugin.proto`. Start from `test/fixtures/plugin-notify` (a small channel plus a signer) or from `plugins/zulip`, which uses the helper package `plugins/internal/pluginkit`.

### Kinds and services

Every plugin serves `PluginService`, whatever its kind:

- `Describe` runs first. The host sends the contract versions it speaks (version 1 today). The plugin replies with its contract version, name, version, kind, requested abilities and a JSON Schema for its own config. The host refuses a contract version it does not speak. The host also refuses a Describe whose name or kind differs from the manifest, or that asks for an ability the signed manifest does not declare.
- `Health` is checked on a schedule. Three failed checks in a row (or a stopped container) remove the container, record the error, and restart it with exponential backoff up to `APP_PLUGIN_BACKOFF_MAX`.

Then one service for its kind:

| `kind` in the manifest | Service | Methods |
| --- | --- | --- |
| `notification_channel` | `NotificationChannelService` | `Send` (one alert event) |
| `dns_provider` | `DnsProviderService` | `ListZones`, `ListRecords`, `UpsertRecord`, `DeleteRecord`, `VerifyRecord` |
| `panel_provider` | `PanelService` | `PanelData`, `PanelAction` (see [Contributed panels](#contributed-panels)) |

### Runtime contract

- The plugin serves gRPC on the unix socket at the path in `PLUGIN_SOCKET` (`/run/plugin/plugin.sock` in the container). The host dials the plugin. The plugin has no control plane token and never calls the control plane.
- The socket directory is the only mount. The root filesystem is read only, `/tmp` is a 16 MiB tmpfs (noexec, nosuid, nodev), and nothing else is writable.
- All Linux capabilities are dropped and no-new-privileges is set. The process runs as a non-root user: the control plane's own uid, or 65532 when the control plane runs as root.
- Per container: 128 MiB memory, 0.5 CPU and 128 processes by default.
- Message caps: 64 KiB per event, 16 KiB of config, 4 KiB of credential, 128 KiB per panel response.

The operator sets these limits on the control plane:

| Variable | Default | Limit |
| --- | --- | --- |
| `APP_PLUGIN_MEMORY_MB` | 128 | memory per plugin container |
| `APP_PLUGIN_CPUS` | 0.5 | CPUs per plugin container |
| `APP_PLUGIN_START_TIMEOUT` | 20s | time to start and answer `Describe` |
| `APP_PLUGIN_CALL_TIMEOUT` | 10s | one call |
| `APP_PLUGIN_MAX_CONCURRENT` | 4 | calls in flight at once |
| `APP_PLUGIN_BREAKER_FAILURES` | 5 | failures before the circuit breaker opens |
| `APP_PLUGIN_BACKOFF_MAX` | 5m | longest wait between restarts |
| `APP_PLUGIN_MAX_PAYLOAD_KB` | 64 | KiB per event |

### Credentials

- A channel or DNS credential reaches the plugin in the request of the call that needs it (`secret` in `SendRequest` and in each DNS request). It is never in the environment, the image or a file on disk.
- Config (`config_json`) is not secret. It is stored at install with `--config`.
- Do not log, store or echo the credential, including in the `detail` field or in error text. The host removes the credential from the details and errors it receives, but a plugin that writes it to its own logs still leaks it.

### Network

| Manifest setting | Meaning |
| --- | --- |
| no outbound hosts | no network at all |
| `outbound_hosts` | bare hostnames the plugin may reach on port 443 (up to 16). A port cannot be given here. |
| `outbound_hosts_from_config` | names of config fields whose values each give one host, such as `base_url` in the zulip plugin (up to 8). Empty values are skipped, malformed ones fail the install. Each value may be a hostname or an http or https URL. A port in it is kept, otherwise 443. |

In proxy mode, the default (`plugins.egress_mode` set to `proxy`), the plugin gets `HTTPS_PROXY` and `HTTP_PROXY` (and lowercase copies) pointing at an allowlisting sidecar, with a per-plugin proxy credential in the URL. Use your HTTP client's default proxy handling, including proxy authentication, and do not log these variables. Raw sockets and clients that ignore those variables cannot connect.

The sidecar refuses any host that is not declared, any name that resolves to an internal, loopback, link-local or metadata address, and any request outside the allowed ports. Refusals are logged without payloads and counted.

Open mode is an explicit opt out. Declared hosts are shown at approval but not enforced, so the plugin can reach the internet. Do not rely on the allowlist in open mode.

### Manifest fields

The manifest is validated against `internal/plugin/manifest.schema.json`. Unknown fields are refused.

| Field | Required | Meaning |
| --- | --- | --- |
| `api_version` | yes | Must be `1`. |
| `name` | yes | 2 to 40 characters: lowercase letters, digits and dashes, starting with a letter. |
| `version` | yes | Version string, up to 40 characters. |
| `kind` | yes | `notification_channel`, `panel_provider` or `dns_provider`. |
| `publisher` | yes | Shown at install, up to 80 characters. |
| `description` | no | Up to 400 characters. |
| `image` | yes | Registry reference pinned by digest (`name@sha256:<64 hex>`). Tags are refused. |
| `abilities` | yes | `read` and/or `read:sensitive`. Notification and DNS plugins must request `read`. Root and write abilities are refused. |
| `outbound_hosts` | no | See [Network](#network). |
| `outbound_hosts_from_config` | no | See [Network](#network). |
| `contributes.panels` | no | Up to 8 panels, each with `id`, `title` and optional `description`, `slot`, `source`, `widgets` and `rows`. |
| `contributes.commands` | no | Up to 16 commands, each with `id`, `panel` and optional `description` and `action`. |

A minimal notification channel manifest, copied from `plugins/zulip/plugin.yaml`:

```yaml
api_version: 1
name: zulip
version: 0.1.0
kind: notification_channel
publisher: GLINCKER
description: Posts alerts to a Zulip stream topic as a bot.
image: ghcr.io/glincker/levelrail-plugin-zulip@sha256:0000000000000000000000000000000000000000000000000000000000000000
abilities: [read]
outbound_hosts_from_config: [base_url]
contributes:
  panels:
    - id: delivery
      title: Delivery
      description: Where this plugin sends alerts and what it needs.
      rows:
        - { label: Destination, value: Zulip stream }
        - { label: Channel target, value: "Bot email and API key, joined by a colon" }
```

### Build, sign and install locally

`scripts/plugins-build.sh` builds the image and writes a manifest with the digest pinned, plus a detached signature, into `dist/plugins/<name>/`:

```bash
scripts/plugins-build.sh all zulip
levelrail-cli plugins trust add --name "Example Org" --public-key <base64 public key>
levelrail-cli plugins inspect --manifest dist/plugins/zulip/plugin.yaml --signature dist/plugins/zulip/plugin.sig
levelrail-cli plugins install --manifest dist/plugins/zulip/plugin.yaml --signature dist/plugins/zulip/plugin.sig --config zulip-config.json --approve read
levelrail-cli plugins enable zulip
```

- With `PLUGINS_KEY` unset, the script signs with a throwaway test key. Use it only against a test control plane. For your own key and image, follow [publishing plugins](/plugin-publishing).
- `inspect` verifies the package and shows the abilities and hosts. It installs nothing.
- `install` records the plugin in the installed state. `--approve` must list exactly the abilities the manifest requests, and `enable` starts it.
- Test a channel by adding an alert channel of kind `plugin:zulip` (see [Use it as an alert channel](#use-it-as-an-alert-channel)). For a DNS plugin, run `levelrail-cli plugins test <name>`.

## Marketplace

The Marketplace tab on the Plugins page lists plugins from signed indexes. An index is a JSON file signed by a root key; the control plane only shows listings whose index signature verifies against that source's root key. To publish your own, see [publishing plugins](/plugin-publishing).

Sources: set `APP_MARKETPLACE_URL` and `APP_MARKETPLACE_ROOT_KEY` (base64 ed25519 public key) for a default source, and add more under Marketplace sources in the dashboard or with the CLI. With neither, the tab is empty and nothing is fetched. Fetches are https only, go through the same SSRF guard as every other outbound request, are capped at 1 MiB, cached with an ETag and refreshed once a day or when you press Re-check.

An index that fails its signature, is malformed, is too large, or is older than one the control plane already saw (each index has a `generated_at` and an ever increasing `sequence`) is ignored and shown with a typed error and a Re-check button. A network failure keeps showing the last good copy, marked stale.

Install is one confirmed step. The sheet shows the publisher, the publisher key fingerprint, the image digest, the abilities that will be approved and the outbound hosts. If the publisher key is not on your trust list you must tick "Trust the publisher key" too; the key is added labelled "added from marketplace", and declining does nothing. On confirm the control plane fetches the manifest again, checks that its name, version, digest, abilities and hosts equal the signed listing and that its signature verifies under the publisher key the index vouches for, then installs, approves exactly the abilities the sheet showed and enables. If the listing changed after you opened the sheet, the install is refused and you review again. A failed install removes the key and plugin it added. Installs and updates are written to the audit log.

An update appears as an Update available badge. If it asks for an ability or outbound host the installed version did not, the sheet highlights it and you approve the exact new set; the control plane never approves more than you saw. It refuses to roll a plugin back to an older version and refuses a listing signed by a different publisher key than the installed plugin.

```bash
levelrail-cli plugins marketplace search chat
levelrail-cli plugins marketplace info example-notify
levelrail-cli plugins marketplace install example-notify --approve-abilities read --trust-publisher --yes
levelrail-cli plugins marketplace update --all --approve-abilities read --yes
levelrail-cli plugins marketplace sources add --url https://plugins.example.com/index.json --root-key <base64>
```

`--yes` is required to proceed and `--approve-abilities` must list exactly the abilities `info` shows. The MCP tool `list_marketplace_plugins` lists the same catalog read only; there is no install tool over MCP.

## Not yet

- A hosted public index. The control plane ships with no default source until the project publishes one.
- More UI extension points. Plugins can add panels and CLI commands, but not whole pages or forms yet.
- Auto-update. Upgrades are an explicit operator action.
- CDN providers and other kinds, Route53 as a DNS plugin, and plugins on remote nodes.
- A supply chain scan of the plugin image.
- Rootless Docker uid mapping for the socket directory.

## Restricting plugin egress

Declared hosts are enforced by default (`plugins.egress_mode` is `proxy`; change it live in Settings, the API or `settings set`). An install that sets `APP_PLUGIN_EGRESS_MODE=open` keeps open until the setting is changed; one that sets nothing now enforces. The control plane then runs a small proxy container (the same image, started as `plugin-egress`) and gives every plugin with declared hosts a private network that has no route out. Each plugin gets its own proxy credential and can reach only the hosts in its approved list, on port 443 unless the entry names a port. Names are resolved by the proxy and any internal, loopback, link-local or metadata address is refused even if the name points to it.

- Set `APP_PLUGIN_EGRESS_IMAGE` to the image that runs the proxy. Release builds default to the matching `ghcr.io/glincker/levelrail` tag; a development build must set it.
- Fail closed: if the proxy is down or its image is missing, plugins that need the network stay stopped with the reason shown in their last error. They never fall back to the open network.
- Switching between modes replaces the plugin network once, so plugins with declared hosts restart.
- Plugins must use their HTTP client's default proxy handling. A plugin that opens raw sockets, or ignores `HTTPS_PROXY`, cannot reach the network in proxy mode.
- Refused requests are logged by the proxy (plugin, host, port, reason, no payload) and counted per plugin and reason.

### Developing plugins locally on macOS

Docker Desktop cannot carry a unix socket through a bind mount, so a sidecar started the production way cannot be reached from the host. `scripts/dev-local.sh` builds a sidecar image from your checkout, sets `APP_PLUGIN_EGRESS_IMAGE` to it and, on macOS only, sets `APP_PLUGIN_EGRESS_CONTROL=exec`. The control plane then pushes the policy and reads denial counts with `docker exec` into the sidecar, whose socket lives on its own in-container tmpfs. Nothing new listens on any address, enforcement and deny by default are unchanged, and production images never use this path (the default is the bind mounted socket).

The plugin RPC channel has the same problem and the same fix. With `APP_PLUGIN_RPC_CONTROL=exec` (exactly that value, set by `scripts/dev-local.sh` on macOS only) the plugin's socket lives on its own container tmpfs, with no host bind mount, and the control plane reaches it through `docker exec -i <plugin> /plugin rpc-bridge`, a stdio relay built into every first-party plugin. No listener and no host port exist, and a Docker client that cannot exec makes the plugin fail to start instead of falling back. Production keeps the bind mounted socket. Because the registry digests pinned in the manifests are not pullable on a laptop, `scripts/dev-plugins-local.sh` builds the provider plugins from your checkout, signs them with a throwaway key kept outside the repo and reinstalls them into the local control plane.

### What each mode enforces

- `open` (explicit opt out): declared hosts are shown at approval but are not enforced. A plugin with declared hosts shares a network with a gateway and can reach the internet. No sidecar runs, so there are no denial counts.
- `proxy` (default): the plugin network has no gateway. Every outbound request goes through the sidecar, which allows only the plugin's approved hosts (and ports), resolves names itself and refuses internal, loopback, link-local and metadata addresses. A plugin with no declared hosts has no network in either mode.

### Reading denial counts

In proxy mode `GET /api/v1/plugins` and `GET /api/v1/plugins/{name}` carry an `egress_denials` object per plugin. It needs the same ability as listing plugins.

```json
"egress_denials": {
  "total": 4,
  "by_reason": { "host_not_allowed": 3, "blocked_address": 1 },
  "last_denied": "2026-10-31T11:00:00Z"
}
```

- Reasons: `host_not_allowed`, `blocked_address`, `resolve_failed`, `dial_failed`, `too_many_tunnels`, `rate_limited`, `bad_request`, `unknown_caller`.
- Counts are since the sidecar last started and reset when it restarts. Only counts and the time of the latest refusal are kept: no hosts, URLs, paths, headers or credentials. The refused host is in the sidecar log line.
- In open mode, or when the sidecar cannot be read, `total` is 0 and `by_reason` is empty. The control plane reads the sidecar at most once per `APP_PLUGIN_EGRESS_DENIALS_TTL` and never blocks a list call longer than `APP_PLUGIN_EGRESS_DENIALS_TIMEOUT`.
- A rising `host_not_allowed` count usually means the plugin calls a host missing from its manifest. Add it in a new version and approve it again.
- A plugin that talks to an address you configure yourself (a self-hosted chat server, for example) needs that host in its approved list.
