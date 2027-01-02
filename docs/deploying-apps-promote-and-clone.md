---
title: "Promote and clone environments"
sidebarTitle: "Promote an app's image to another environment, protect environments with approvals, and clone a whole environment."
description: ""
"og:url": "https://docs.levelrail.com/deploying-apps-promote-and-clone"
---

## Promote between environments

An environment is a label inside a project. Promote moves one app's current image onto a sibling app in another environment of the same project:

```bash
levelrail-cli apps promote NAME --to ENVIRONMENT_ID --preview   # show what would change
levelrail-cli apps promote NAME --to ENVIRONMENT_ID [--target APP] [--confirm]
```

`POST /api/v1/apps/{name}/promote` looks for an app tagged with the destination environment in the source app's project. There is no declared one-to-one link between apps in different environments, since apps are independently named. If exactly one candidate exists it is used. With more than one, pass `--target`. `GET .../promote/preview?to=ENV_ID[&target=NAME]` shows the diff first.

By default only the image changes. Env vars, ports, domains, volumes, node placement, and resource limits stay the target's own. `--include-env` also applies added and removed plain env keys (values of keys both apps have are never overwritten). `--force` promotes even when the source is unhealthy or its last deploy failed. A minimum healthy time can be required with the `deploys.promote_min_healthy` runtime setting (off by default): the source must be healthy with no deploy, config or health status change for that long, otherwise the promotion is refused with the time left. `--override-soak` promotes anyway and is written to the audit log. Pipeline promote steps follow the same setting and have no override. `--override-freeze` with `--override-reason` promotes through an active freeze window. The preview and the promote response list the image's latest finished scan by severity. With the `promote.vuln_gate` runtime setting at `critical`, `high`, `medium` or `low` (default `off`), promoting into a protected environment is refused when the scan has findings at or above that severity, and `--force` promotes anyway. With `promote.vuln_gate_action` set to `hold` (default `block`), a hit is not refused: the promote goes to the approvers of the protected environment, who see the findings next to the request. Images without a finished scan are not stopped.

To promote at a set time, add `--at` (API: `run_at`). The release is picked now and every check runs again at that time. See [Schedule a promotion](/scheduled-deploys#schedule-a-promotion).

A promotion does not change databases. When both apps use a PostgreSQL database, **Compare database schemas** in the dialog shows what the target is missing and the SQL to add it. See [Compare two schemas](/database-viewer#compare-two-schemas).

### Protected environments

Deploying to or promoting into a protected environment needs a second person to approve it.

<Steps>
<Step title="Request">

The requester sends the deploy or promote with `confirm: true`. Without it the request fails with a 409. The CLI asks for an interactive "yes" when `--confirm` is missing. With it, nothing is applied yet: the call creates a pending approval and returns `202 Accepted` with `pending_approval` set instead of `app`.

</Step>
<Step title="Approve">

A different user or token holding the `deploy` ability approves it with `POST /api/v1/deploy-approvals/{id}/approve`. The requester cannot approve or reject its own request, and the server answers 403, comparing both the principal type (user or token) and its ID. A CI token's request must be approved by another token or a human.

An approval counts only for the app or database it was requested for. If that one is deleted and another is created with the same name, approving answers 409: reject it and request again.

</Step>
<Step title="Run">

Approving runs the same path an unprotected deploy uses: desired state changes, an attempt is recorded, and the reconciler picks it up.

</Step>
</Steps>

A pending request can also end without being approved:

- Rejecting (`POST .../reject`, optional `{"reason": "..."}`) leaves desired state untouched.
- A request nobody decides expires after 24 hours (`APP_DEPLOY_APPROVAL_TTL`, a Go duration) and can no longer be decided. Expiry is applied lazily on read, and a background sweep marks expired rows for the UI.

There is no dedicated approver role. The existing ability model decides, and `deploy`, directly or through the `operator` and `admin` roles, is enough.

```bash
levelrail-cli deploy-approvals list [--status pending|all|approved|rejected|expired] [--service NAME]
levelrail-cli deploy-approvals get ID
levelrail-cli deploy-approvals approve ID
levelrail-cli deploy-approvals reject ID [--reason "why"]
```

A pending request shows as a banner on the app's detail page with inline **Approve** and **Reject**, and the cross-app queue is at `/approvals` in the sidebar, badged with the pending count. The list endpoint defaults to `status=pending`, and `status=all` includes decided and expired requests. Approvals can also be decided from chat, see [Chat deploy approvals](/chat-deploy-approvals).

### Clone an environment

Cloning copies a whole environment, with all its apps and their configuration, into a new environment in the same project. Use it for staging, per-pull-request copies, or onboarding a tenant. It copies configuration, not data.

Preview first, then clone:

```bash
levelrail-cli apps environments clone-preview ENV_ID --new-name staging
levelrail-cli apps environments clone ENV_ID --new-name staging \
  --app-rename web=web-staging --domain web=web-staging.example.com
```

For each app in the source environment the clone creates a new app with the same image and port, env vars (app level and shared environment level), resources, health checks, volumes and bind mounts, labels, command and entrypoint, pull policy, scheduled tasks (with fresh run history), registry credential, auto-rollback, exec-enabled and log drain settings, egress policy, hooks, storage target, replicas, and strategy.

| Treatment | What |
| --- | --- |
| Regenerated | App names, because they are globally unique (auto-suggested from the source name and the new environment name, override with `--app-rename SOURCE=NEWNAME`). Services of a compose app are named `<new app>-<service>` and cannot be renamed to anything else, so they still reach each other. Docker volume names, so the clone never points at the source's data. Volumes start empty. |
| Dropped | Domains (one domain belongs to one service, assign with `--domain SOURCE=d1,d2`), host port pins, database attachments, git build sources (the clone deploys the source's current image), and node placement. |
| Declared, no value | Secrets. Every secret key is declared on the clone with no value, like a new required secret. Add `--copy-secret-values` to copy real values, both per-app and shared. |

Cloning an environment or copying env vars carries secret values, Vault references and registry credentials only for callers with `read:sensitive`, and only when asked (`--copy-secret-values` on a clone). Without it the registry credential is cleared and secrets are declared with no value.

After the clone, the apps start deploying through the normal reconcile path. Check them with `levelrail-cli apps status NAME`, add domains with `apps domains add NAME DOMAIN`, set secrets with `apps secrets set NAME KEY VALUE`, and attach databases with `apps database set NAME --database-name DB`.

The API is `GET /api/v1/environments/{id}/clone/preview?new_environment_name=NAME` and `POST /api/v1/environments/{id}/clone`:

```json
{
  "new_environment_name": "staging",
  "copy_secret_values": false,
  "apps": [
    { "source_app": "web", "new_name": "web-staging", "domains": ["web-staging.example.com"] }
  ]
}
```

The `apps` array is optional. Omit it for auto-suggested names and no domains, or list only the apps you want to customize.

#### Troubleshooting a clone

<AccordionGroup>

<Accordion title="The clone failed partway">

A failed clone removes the apps it created, their secrets and the new environment, so you can fix the cause and retry with the same names. If a removal fails, the server logs it and keeps the environment: delete the leftover apps, then run `levelrail-cli apps environments delete ENV_ID`.

</Accordion>

<Accordion title="A domain assignment fails with &quot;is already in use by service&quot;">

The error names the app that owns the domain (`domain "shop.example.com" is already in use by service "shop"`). Pick a different domain, or remove it from that app first.

</Accordion>

<Accordion title="Secrets have no value even with --copy-secret-values">

Only secrets that had a value in the source are copied. Set the rest by hand on the clone.

</Accordion>

<Accordion title="A cloned app stays pending">

Read `levelrail-cli apps deploys list CLONE` for the error. Usual causes are limits that are too tight, a failed image pull, or a readiness probe that times out.

</Accordion>

</AccordionGroup>

To duplicate a single app instead, use `levelrail-cli apps clone NAME NEW_NAME`.
