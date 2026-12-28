---
title: Audit log
description: Search the audit log by time, actor, method and status, verify its hash chain, and export what you filtered.
"og:url": "https://docs.levelrail.com/audit-log"
---

Every write, deploy and root-tier request is recorded, newest first. The log is free, tamper-evident and exportable.

## Filter

Dashboard: Settings, Audit log. The bar has a time range, method, actor, client, free text, failed only and agent chips. Every filter is kept in the page URL, so a filtered view can be shared as a link. A time range is pinned when you pick it, so the list, paging and export all use the same window.

API: `GET /api/v1/audit-log` accepts `since` (inclusive) and `until` (exclusive) as RFC3339 timestamps, `actor` (exact name), `status=failed`, `method`, `path`, `path_under` (that path and everything below it), `client_kind`, `agent`, `action`, `q` and `limit` (default 50, maximum 200).

CLI:

```
levelrail-cli audit-log --since 24h --agent ci-bot --status failed
levelrail-cli audit-log --since 7d --actor alice --export csv --output-file audit.csv
```

`--since` and `--until` take a duration such as `24h` or `7d`, or an RFC3339 timestamp; the `list_audit_log` agent tool accepts the same. With `--limit` the CLI warns on stderr when rows were cut.

On the audit log page, **Custom range** takes a from and to date. Opening an entry shows its actor ID, event, remote address and entry ID, and **Copy as JSON** copies the whole entry.

## Export

The Export CSV button, `GET /api/v1/audit-log?format=csv` and `--export csv` use the same filter parameters. A single API request returns at most 200 rows (the page size); when more match, the response carries the header `X-Audit-Truncated: true`. The dashboard button and the CLI export both page with `before` until the filter is exhausted, so they write every matching row.

## Verify the chain

Each row carries a hash of its content and the previous row. Verify re-computes the chain and names the first row that was edited, removed or cut off.

- Dashboard: the Verify chain button opens a sheet with an optional entry range, the number of rows verified, the real chain head and the range end hash, and a warning when the chain is broken outside the range.
- API: `GET /api/v1/audit-log/verify?from=SEQ&to=SEQ`. Without a range it reports the whole chain. `to=0` or no `to` means open ended. The whole chain is always walked: `ok` covers the requested range, `chain_ok` the whole chain, and `problems_outside_range` counts breaks elsewhere. `head` and `head_hash` are the top of the chain; `range_end` and `range_end_hash` are where the range stopped. A range that reaches past the head, covers removed rows or ends on a removed row is not ok.
- CLI: `levelrail-cli audit-verify --range 100-200` (either side may be empty). It prints `range 100-200 intact` only for that range, warns when the chain is broken elsewhere, and exits 1 on any break.
- Agents: the `verify_audit_log` tool takes optional `from` and `to` and returns the same report. Root token.

## Signed anchors

Each exported anchor carries an Ed25519 signature (`ed_sig`) from an installation key that is stored encrypted under the master key. The public key and fingerprint are at `GET /api/v1/audit-log/anchor-key`, on the audit settings card and from `levelrail-cli audit-anchor-key`. Without a master key, anchors are exported unsigned.

The signature covers these lines, joined by single newlines with no trailing newline: `levelrail-audit-anchor-v1`, the install id (32 hex characters), the chain sequence in decimal, the chain head hash, and the anchor time as exported. `key_id` (the first 16 hex characters of the SHA-256 of the public key) is not signed; it selects the key. Anchors without `ed_sig` predate signing and stay valid as unsigned.

## Verify offline

`levelrail-cli audit-verify --file export.ndjson [--anchor anchors.ndjson] [--key PUBLIC_KEY]` checks an audit export with no server connection. It sorts the rows by chain sequence, checks that each row links to the one before it, and recomputes the hash of every plain-hash row. Rows chained under the server's secret key (`chain_alg` `k`) are linked but cannot be recomputed without that key, and the export omits the lifecycle detail some rows were hashed with, so only rows without detail recompute exactly.

### Chain-verifiable export

A normal export masks token-shaped strings and omits the lifecycle detail, so a row that carries either cannot be recomputed. Root can request `GET /api/v1/audit-log/export?chain=true` (NDJSON only) for rows with every hashed field exactly as stored, including `detail`, marked `chain_exact`. This export holds unmasked stored values, so keep it as private as the audit log itself.

The offline verifier reports rows in three groups: recomputed, linked only (keyed rows) and not recomputable (masked or detail-less rows without `chain_exact`). A mismatch on a `chain_exact` row is tampering; on any other row it only counts as not recomputable. Rows written before the chain existed are counted as legacy unchained and are not problems.

The result is not OK while any row was only link-checked, unless you pass `--allow-linked-only`. Files larger than `LEVELRAIL_AUDIT_VERIFY_MAX_MB` (default 512) are refused.

With `--anchor` it finds the newest anchor whose sequence is in the export and compares its hash to the row's chain hash. With `--key` (a base64 Ed25519 public key, or a file holding it or the `audit-anchor-key` JSON) it also verifies the anchor signature. The output lists rows verified, the head hash, anchor match, signature validity and key id; `--json` prints the same as JSON. The exit code is 1 on any break or mismatch.
