---
title: "Egress dry run (beta)"
description: "See which names an app asked the mesh DNS server for that its egress allowlist would deny, before you rely on the allowlist. Read only, nothing is enforced."
"og:url": "https://docs.levelrail.com/egress-dry-run"
---

**Beta.** The report is read only. It changes no firewall rule and no allowlist.

An app with an egress allowlist can reach only the hosts you list. Before you tighten one, the dry run shows which names the app actually looked up, and which of them the allowlist would refuse.

## What it needs

- [DNS query visibility](/dns-visibility) on (`dns.query_log_enabled`), with privacy `full` or `names_only`. Under `counters_only` no names are stored, so the report says it has no data.
- The app resolves through the mesh DNS server on its node ([Mesh DNS on the bridge gateways](/mesh-dns)). Lookups that never reach that server are not seen.
- An egress allowlist on the app (`levelrail-cli apps egress set`). Without one the report says nothing would be denied.

Set `dns.query_log_retention_hours` (for example `168`) to keep a week of observation across restarts and upgrades. The control plane then saves per name counters and each lookup in its database, every minute, before a report is read and on shutdown, and the report is built from them. A new value applies live, and a shorter one narrows the report at once. At `0`, the default, nothing is written to disk and the report covers only what is in memory. It follows the privacy level, so under `counters_only` no names are saved or shown.

Counters are kept per name per hour, so the oldest edge of the window is accurate to the hour. Anything older than the retention is deleted. `dns.egress_log_max_rows` (default `50000`, range 100 to 1000000, live) caps the saved lookups and the hourly counters, oldest first. Deleting an app deletes both. Read the single lookups back with:

```sh
levelrail-cli apps egress log web --limit 100
```

or `GET /api/v1/apps/{name}/egress-log?limit=100` (read access to the app).

## Read the report

```sh
levelrail-cli apps egress report web
```

Each row is one name, how many times it was asked, when it was first and last seen and the verdict. The report also states its window (`retention_hours` and `window_start` in the API). Names the allowlist would refuse come first. Names the mesh server answered from its own zone are left out, they are not outbound traffic.

Example (illustrative, built from the test fixture, not captured on a host):

```text
NAME                     COUNT  FIRST SEEN           LAST SEEN            VERDICT
tracker.bad.test         1      2026-12-01 14:02:11  2026-12-01 14:02:11  would be denied
api.example.com          2      2026-12-01 09:15:40  2026-12-01 14:02:11  allowed
cdn.static.example.org   1      2026-12-01 14:02:11  2026-12-01 14:02:11  allowed
window: saved lookups from the last 168 hours (dns.query_log_retention_hours)
```

Use `--json` for the full body, or call `GET /api/v1/apps/{name}/egress-report`. It needs read access to the app.

## Turn what was watched into an allowlist

Keep names for at least a week (`dns.query_log_retention_hours` of `168` or more), let the app run, then:

```sh
levelrail-cli apps egress propose web
levelrail-cli apps egress propose web --save
```

The proposal is read only until you save it, and saving adds to the current allowlist without removing anything. It cannot see connections to a bare IP address, which port is used (443 is filled in, change it with `--port`), lookups that bypass the mesh DNS or servers without it. The same data is at `GET /api/v1/apps/{name}/egress-proposal?days=7`.

## Limit

`dns.egress_report_max_names` (default `500`, range 10 to 10000, live) caps how many distinct names one report lists. When more exist, the output says how many were cut. The default is seeded from `LEVELRAIL_DNS_EGRESS_REPORT_MAX_NAMES`, and the setting can be changed in Settings, the API or the CLI without a restart.

## Limits of the dry run

- It matches names against the allowlist hosts. It does not look at ports or at connections to a bare IP address.
- Enforcement works on resolved addresses, so a name that shares an address with an allowed host is not blocked even if the report lists it as denied.

## Ports and port ranges

Allowlist entries take `host:port` or `host:first-last`, for example `api.example.com:8000-8100`. A single port behaves exactly as before. The range end must be at or above the start, and one entry may cover at most `dns.egress_max_port_span` ports (default `1024`, range 1 to 65535, live), because every port becomes one firewall set member per resolved address. The API takes `port` plus an optional `port_end`. The report still matches names only, ports are enforced by the egress sidecar. The sidecar script change is checked by unit tests only, not on a real host.

## Status and limits

- The saved report, the saved log and the port range entries are covered by unit tests, not run against a real host. The firewall change for port ranges has not been proven on a real host, so test an allowlist on a staging app before you rely on it.
- The log stores names the app asked the mesh DNS server for. Connections to a bare IP address never appear in it.
- `levelrail-cli apps egress log` and the report only see lookups that reached the mesh DNS server, so an app that does not use it shows nothing.

Tracked in [issue 1850](https://github.com/glincker/levelrail/issues/1850).
