---
title: "Deploy policies"
description: Guardrails checked before every deploy at organization, project and environment scope, with warn or enforce modes and an audited override.
"og:url": "https://docs.levelrail.com/deploy-policies"
---

A deploy policy is a set of rules an app must satisfy before it deploys. Rules are set at organization, project or environment scope. For each rule the most specific scope wins, so an environment can relax or tighten what the organization set.

Each rule is **enforce** (blocks the deploy), **warn** (reported, never blocks) or **off**.

## Rules

| Rule | Value | Violation code |
| --- | --- | --- |
| `allowed_registries` | registry hosts | `policy_registry_not_allowed` |
| `require_readiness_probe` | none | `policy_readiness_probe_required` |
| `max_memory_mb` | MB ceiling | `policy_memory_ceiling_exceeded` |
| `max_cpu` | core ceiling | `policy_cpu_ceiling_exceeded` |
| `forbid_privileged` | none | `policy_privileged_forbidden` |
| `forbid_host_mounts` | allowed path prefixes (optional) | `policy_host_mount_forbidden` |
| `required_labels` | label keys | `policy_label_required` |
| `max_replicas` | replica ceiling | `policy_replicas_exceeded` |
| `forbid_latest_tag` | none | `policy_latest_tag_forbidden` |
| `require_image_digest` | none | `policy_image_digest_required` |
| `require_resource_limits` | none | `policy_resource_limits_required` |
| `require_provenance_commit_match` | none | `policy_provenance_commit_mismatch`, `policy_provenance_lookup_failed`, `policy_provenance_missing` |
| `require_recent_backup` | window in hours (optional, default is the setting `policy.backup_window_hours`, 24) | `policy_recent_backup_required` |
| `require_proven_restore` | window in hours (optional, default is the setting `policy.proven_restore_window_hours`, 168) | `policy_proven_restore_required` |
| `require_rehearsal` | window in hours (optional, default is the setting `policy.rehearsal_window_hours`, 168) | `policy_rehearsal_required` |
| `require_error_budget` | lowest percent of error budget left (optional, default is the setting `policy.error_budget_min_percent`, 0) | `policy_error_budget_spent` |
| `require_read_only_root` | none | `policy_read_only_root_required` |
| `require_egress_policy` | none | `policy_egress_unrestricted` |
| `refused_licenses` | SPDX license ids | `policy_license_refused`, `policy_license_list_unreadable`, `policy_license_list_missing` (always a warning) |
| `require_image_signature` | none (signers are the setting `policy.image_trusted_signers`) | `policy_image_signature_required`, `policy_image_signature_unverifiable` |

`forbid_latest_tag` flags an image with no tag or the `latest` tag; a digest pin passes. `require_image_digest` needs `name@sha256:digest`. `require_resource_limits` needs both a memory and a CPU limit. All three are off until you set a mode.

`require_recent_backup` refuses a deploy of an app that has data but no successful backup inside the window. Data means each writable named volume the app owns and the attached managed database. An app with neither is unaffected. The window is the rule's limit in hours, or the runtime setting `policy.backup_window_hours` when the limit is empty. A running or failed backup does not count, and a backup history that cannot be read counts as no backup. The message names what is missing and tells you to create a backup from the app's Backups tab, then deploy again. It also applies to scheduled deploys, PR comment commands and the dry run. It is off until you set a mode.

`require_proven_restore` goes one step past a backup: it refuses a deploy of an app whose data has not been restored in a passed drill inside the window. It covers the same resources as `require_recent_backup`, and a resource with no passed drill, or only a failed one, blocks the deploy. The window is the rule's limit in hours, or the runtime setting `policy.proven_restore_window_hours` when the limit is empty. Run `levelrail-cli apps drill <app>`, wait for it to pass, then deploy again. It is off until you set a mode.

`require_rehearsal` refuses a release of an app linked to a managed SQL or MongoDB database unless that database's newest finished restore drill restored it (`restore_ok`) inside the window. A drill of an earlier database with the same name does not count, and anything that cannot be read refuses the release. An app with no such database is unaffected. Rehearse now with `levelrail-cli apps rehearse <app> --from-backup`, wait for it to pass, then deploy again. Databases backed up only to a local or node target cannot be drilled, so the rule refuses them. An IaC plan and preflight only warn; the deploy itself refuses. It is off until you set a mode.

`require_error_budget` holds releases while an app is over its service goal. It reads every SLO burn alert rule on the app, over the same window as the rule, and refuses when one has no budget left, or less than the percent in the rule. An app with no such rule is unaffected. If the request metrics cannot be read, the release is refused. Rollbacks stay available, and a release that fixes the cause can go through the audited override. A preflight or IaC plan has no request history and passes. It is off until you set a mode.

`require_image_signature` accepts only an image pinned by digest whose signature matches a trusted signer: `key:<base64 DER ECDSA key>` (cosign key signatures) or `keyless:<issuer>|<identity>` (exact match, Sigstore bundle attached through the registry referrers API). Anything that cannot be verified is refused with a typed reason (no trusted signers, not pinned, registry unreachable, trust root unavailable, timeout). Registries are read anonymously, and locally built images carry no signature, so scope the rule to deploys of prebuilt images. Keyless checks against real cosign output are not yet proven on a live registry.

`require_provenance_commit_match` is a consistency check on unsigned attestations, not proof of origin. It reads the SLSA provenance attached to the image through the registry referrers API and fails the deploy when the attested source commit differs from the commit the app was built from. It is off until you set a mode, applies only to apps built from git, and an unreadable registry fails the deploy when the rule is enforced. Set mode `require` (valid for this rule only, enforced like `enforce`) to also refuse an image with no attestation; the other modes pass with a "no provenance" note. The attestation signature is not verified. The lookup runs only during the deploy gate, through the public egress guard unless the registry is one you configured, and deploy reads and receipts show only the stored result.

`require_read_only_root` flags an app whose container root filesystem is writable. `require_egress_policy` is satisfied only by an egress allowlist on the app. Both are off until you set a mode.

`refused_licenses` reads the SBOM collected for the image and flags every package whose license is on your list. A value without a suffix also matches `-only`, `-or-later` and `+`. In an expression, `OR` is refused only when every choice is refused, and `AND` when any part is. The message names the packages. A prebuilt image is checked again after its SBOM is collected during the deploy. An image with no collected SBOM is not blocked, only reported as `policy_license_list_missing`, so turn on SBOM collection for the apps you want covered. A stored package list that cannot be read refuses the deploy. To fix a refusal, replace or upgrade the package and build again, or use **Allow for a limited time** on the blocked deploy (root). It is off until you set a mode.

A ceiling treats a missing limit as exceeding it, so an app with no memory limit fails a memory ceiling.

## Where it is enforced

- Preflight reports every violation as a check with its `code` and a `fix`: enforce is a fail, warn is a warning.
- A deploy that breaks an enforced rule is refused with HTTP 422, code `policy_violation` and a `violations` list, each with a stable `code`, a `message` and a `next_action`.
- Applying a compose file (`POST /api/v1/apps/{name}/compose`, including stacks, template installs and git deploys) runs the same gate for every service it adds or changes. A revision that changes nothing is not gated, an approved hold is not gated again, and `override_policy`, `override_policy_reason` and comma-separated `override_policy_codes` query parameters work as on the deploy endpoint. The refusal lists the violations of every service, each with its `service`, and an override names each one as `service:code`.
- Cloning an app, cloning an environment or a project (an override also uses `service:code`), importing from another platform and starting a canary run the rules about the spec itself (image, tags, limits, host mounts, replicas). The new copy has empty volumes and no backup history, so `require_recent_backup` is skipped for these. Restoring a recently deleted app is not gated, because it is recovery and comes back suspended. A canary promote is not gated separately.
- Creating an app, or changing its image with a plain `PUT /api/v1/apps/{name}`, runs the same gate. This covers `apply`, which writes apps that way. An override is never accepted there, so a file cannot weaken a guardrail; use the deploy endpoint with `override_policy` instead.
- A git push, a manual build and a spec file deploy (one or several services, including previews and versions built for a trial or canary) run the same gate on each service, with no override. A build is checked after it finishes and before anything changes. An image built on this server has no registry name, registry digest or signature, so `allowed_registries`, `require_image_digest` and `require_image_signature` in enforce mode refuse it: set those rules to warn or off for the projects or environments that build here. Putting back the release that already runs is not gated.
- `diff` and `apply --dry-run` show the findings on each app that would be created or get a new image: warn mode adds a warning line, enforce mode makes the item an error so the apply does not start.
- Rollbacks skip policy so restoring a known state is never blocked.

## Presets

Three starting points: **Start safe** (every rule in it warns), **Production** and **Strict**. A preset only fills the editor or prints its rules. Nothing is stored or applied until you save, so check it first to see which apps it would block.

## Compliance and fixes

The compliance list shows every app you can read with its open findings, judged by the saved rules. With no rule on, it says that nothing was checked. A rule that needs a registry read (image signature, provenance) is listed as **unknown** there, because only a deploy checks it.

Some findings have a fix: set missing resource limits from observed usage, turn on the read-only root, or pin the image to the digest that runs now. A fix always shows the change first and is applied with your own permissions, so approvals and protection still hold. It can restart the app, and a protected app may wait for approval, in which case nothing has changed yet. A finding with nothing safe to change says why.

Egress is never changed for you. Choose the allowed hosts with `levelrail-cli apps egress set APP --allow host:port`. `levelrail-cli apps egress report APP` lists the names the app asks for.

## Exceptions

An exception allows one app to break one rule until a date, with a reason. Granting and removing one needs the root ability, and anyone who can read the app sees it. It lasts at most the setting `policy.exception_max_days` (default 90). While it is active the finding shows as allowed and does not block. When it ends the rule applies again, and you are warned before that happens. Deleting an app deletes its exceptions. `require_image_signature` cannot be waived.

## Override

Pass `override_policy: true`, `override_policy_reason` and `override_policy_codes` (the `code` of every violation you accept) on the deploy request. The deploy is still refused when a rule you did not name blocks it. The caller needs the root ability. In the CLI use `--override-policy --override-policy-reason TEXT --override-policy-codes CODE,CODE`; the refused deploy prints the codes. The override is recorded as a `policy.override` app event and noted on the deploy attempt.

## Dashboard

Settings, Deploy policies. Pick a scope, set each rule, then use the dry run to see which current apps would be blocked before you save.

On the **Deploy approvals** page, rejecting a request lets you give a reason that the requester sees. Each request shows its expiry and, once decided, who decided it. A [release group](/release-groups) run raises one request per protected app, and the run rolls out only when all of them are approved.

## CLI

```
levelrail-cli policy list
levelrail-cli policy set org --rule allowed_registries=enforce:ghcr.io --rule max_memory_mb=warn:2048
levelrail-cli policy set project:PROJECT_ID --clear
levelrail-cli policy check --fail
levelrail-cli policy presets
levelrail-cli policy compliance --fail-on enforce
levelrail-cli policy fix APP CODE
levelrail-cli policy fix APP CODE --yes
levelrail-cli policy allow APP RULE --until 2027-01-31 --reason "waiting for the upstream image"
levelrail-cli policy exceptions --app APP
levelrail-cli policy unallow ID
```

`policy check` is a dry run. With `--rule` and `--scope` it previews unsaved rules. `--fail` exits non-zero when any app would be blocked.

`policy compliance --fail-on enforce` exits non-zero when an app is failing, `--fail-on warn` also on warnings. Both also fail when no rule is on or no app was checked, so an empty check never passes a pipeline. Unknown findings do not fail it.

`policy fix` without `--yes` asks in a terminal and only previews in a script.

`--history-days 30` also says which successful deploys of that period the image rules (allowed registries, latest tag, digest) would have flagged. Other rules are not judged, because a past deploy records its image and not its settings. The dashboard dry run shows the same. `APP_POLICY_HISTORY_MAX_DAYS` caps the period.

In [`levelrail-cli tui`](/cli-tui), press `a` to approve or reject waiting requests.

## API

- `GET /api/v1/deploy-policies`
- `PUT /api/v1/deploy-policies/{scope}/{id}` with `{"rules": {...}}`, scope `org` (id `org`), `project` or `environment`
- `DELETE /api/v1/deploy-policies/{scope}/{id}`
- `POST /api/v1/deploy-policies/check`
- `GET /api/v1/deploy-policies/presets`
- `GET /api/v1/deploy-policies/compliance?project=ID`
- `POST /api/v1/deploy-policies/fixes` with `{"app", "code", "dry_run", "expected_plan_hash"}`; it only previews unless `dry_run` is `false`. Applying needs the `plan_hash` of the preview as `expected_plan_hash`: without it the call is refused with `400`, and a change that no longer matches it with `409` (`fix_changed`)
- `GET|POST /api/v1/deploy-policies/exceptions` and `DELETE /api/v1/deploy-policies/exceptions/{id}`
- `GET|POST|DELETE /api/v1/deploy-policies/signers` and `POST /api/v1/deploy-policies/signers/test`: the trusted signer list shared by every scope (CLI: `signers list|add|remove|test`). Keys must be ECDSA public keys in PEM form. Keyless identities are matched exactly, so patterns such as `.*` are refused.

There is no MCP tool for policies yet: the tool list is at its token budget, so it returns once heavier tool descriptions are trimmed.

## Not covered yet

Builds from git check policy after the build, not before it starts. The privileged rule applies to preflight requests that declare it, since apps have no privileged setting today.

Turning `require_image_signature` on while no trusted signer is configured is refused with the code `policy_signers_required`, since every deploy would fail. Each signature check writes a `policy.signature` event on the app with the verdict (signer matched, or the reason). The security posture lists an info item, `unsigned_images_allowed`, while no scope enforces the rule; it never lowers the score. Set the rule per project with `policy set project:ID --rule require_image_signature=enforce`.
