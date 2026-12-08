---
title: Deploy receipts
description: A downloadable record of one deploy, with the commit, image digest, who asked, who approved and which gates ran.
"og:url": "https://docs.levelrail.com/deploy-receipts"
---

Every deploy has a receipt: one document that answers what ran, who asked for it, who approved it and which checks it passed. It is built on request from data the control plane already stores, so there is nothing to enable and no extra storage.

When the install has a master key, the receipt is signed with the same installation key that signs [audit anchors](/audit-log), under its own domain. A signed receipt carries `signed: true`, `sig`, `key_id` and `install_id` and can be checked offline. Without a master key the signature fields are absent and the receipt is an unsigned summary, not an attestation.

## What it contains

| Field | Source |
| --- | --- |
| `commit` | SHA, branch, author and message from the trigger |
| `image` | tag, digest and `digest_source` (resolved, already pinned, local build and so on) |
| `requester`, `approval` | who asked, the approval record, who decided and when, any freeze override reason |
| `sbom` | package count, scan status and finding counts; `recorded: false` with a note `not recorded` when no SBOM exists (for example builds on remote nodes) |
| `gate_timeline` | readiness and post-cutover watch events in order |
| `verdict`, `rerun_of` | how the deploy ended and the attempt it retried |

It never contains env values, secret values, tokens or build arguments. Anything unknown is written as `not recorded` rather than guessed.

## Download

- The optional `provenance` section (builder, source URI, attested commit, and whether it matches the deployed commit) is read from the image's SLSA attestation. It is display data: the attestation signature is not checked and the receipt signature does not cover it.
- Dashboard: the **Receipt** button on a deploy's page.
- CLI: `levelrail-cli apps deploys receipt NAME DEPLOY_ID --out receipt.json` (add `--format md` for a readable version).
- API: `GET /api/v1/apps/{name}/deployments/{id}/receipt` with optional `?format=md`. Needs read access to the app.

## Approvals

For a protected environment the receipt names both people: the requester and the approver. The approval is matched to the deploy by the image and the time it was decided, so a deploy that bypassed approval shows `no approval on record`.

## Signing and verification

The signature covers these lines, joined by single newlines with no trailing newline, after the first two header lines `levelrail-deploy-receipt-v1` and the install id (32 hex characters). Each body line is `name=value` in this order.

Schema version 2 (current): `schema_version`, `deploy_id`, `app`, `status`, `started_at`, `finished_at`, `commit_sha`, `image_digest`, `requester_id`, `requester_name`, `approval_id`, `approver_id`, `approver_name`, `approved_at`, `generated_at`, `incomplete`, `verdict`, `source`, `image_tag`, `rerun_of`, `approval_status`, `approval_matched_by`, `freeze_override`, `gate_sha256`, `sbom_sha256`. The last two are the sha256 of the canonical JSON of the `gate_timeline` list and of the `sbom` object, so every step and SBOM field is covered. Schema version 1 receipts carry only the first fifteen lines and still verify.

A missing value is empty. A receipt with a newline inside a signed field is served unsigned.

Not signed: `key_id` (it selects the key), `signed`, `sig`, `lookup_errors`, `commit` branch, author and message, `image` digest source, `requester` and `approver` kind, and the `approval` id, action and requester details beyond the lines above. Changing an unsigned field does not break the signature, so treat them as hints.

The domain line differs from the anchor domain `levelrail-audit-anchor-v1`, so an anchor signature never verifies as a receipt signature, and the reverse. One key serves both.

`levelrail-cli receipts verify FILE [--key KEY]` checks a downloaded receipt with no server connection. `--key` is a base64 Ed25519 public key, or a file holding it or the `audit-anchor-key` JSON. Without `--key` the key is fetched from `GET /api/v1/audit-log/anchor-key`. The exit code is non-zero when the signature does not verify.

## Trust model

A valid signature proves the signed lines were produced by the holder of the install key and not changed since. It says nothing about unsigned fields. Without `--key`, the CLI fetches the public key from the same server that served the receipt, so a compromised server could supply a matching key: that check is not independent. Pin the key once from a trusted channel and pass it with `--key` for an offline, independent check. The command prints the signed lines it checked and a note that unsigned fields were not checked.
