---
title: "Secret rotation policies"
description: Give an app secret a rotation schedule, let the control plane generate and apply new values, and see what is due or stuck.
"og:url": "https://docs.levelrail.com/secret-rotation"
---

A rotation policy puts a schedule on one app secret: how often it should change, who owns it, and whether the control plane may generate the new value itself. This is separate from [master key rotation](master-key-rotation.md), which re-wraps the keys that protect every secret.

## What a policy holds

| Field | Meaning |
| --- | --- |
| Interval | Days between rotations. The clock starts from the later of the last policy rotation and the last time the value was written, so editing the value by hand also resets it. |
| Grace window | Hours the previous value stays available as `<KEY>_PREVIOUS` in the app's environment, so a consumer that still holds the old value is not cut off at once. `0` keeps nothing. |
| Owner | Who is accountable for this secret. Defaults to the person who created the policy. |
| Auto-rotate | Lets the control plane generate a random 64 character value and apply it. Leave it off for credentials issued by a third party. |

A policy never stores a value. Values are never logged and never returned by any rotation endpoint.

## Status

Each policy reports a status computed from the next due date: `ok`, `due_soon` (inside `APP_SECRET_ROTATION_DUE_SOON_DAYS`), `overdue`, or `unknown`. Overdue policies and rotations that need attention appear in the attention center.

## What a rotation does

1. Checks the secret exists and is not locked. A locked secret is never rotated; unlock it first.
2. Stores the old value as `<KEY>_PREVIOUS` when a grace window is set.
3. Records progress, writes the new value, and writes an audit entry.
4. Restarts the app through the normal health-gated cutover. A stopped app is not started, it picks the value up when it next starts.

When the grace window ends, `<KEY>_PREVIOUS` is deleted and that is audited too.

## When a rotation half succeeds

If the new value is stored but the restart fails, the policy moves to `restart_failed` and shows in the attention center as an incident. The control plane retries only the restart on every pass and never generates a second value. You can also press **Rotate now** (or run `apps secrets rotation rotate`) to retry it immediately. If the value could not be written at all, nothing was changed and the policy moves to `failed` with a plain reason. A failed policy is not retried automatically: fix the cause, then rotate by hand.

## Dashboard

Open an app's **Environment** page and use the **Rotation** section. It lists each secret with its policy, status and next due date, and **Rotate now** asks for confirmation before replacing the value and restarting the app.

### Secrets close to expiry

Security, Rotations lists secrets close to expiry (root only). **Replace** on a row saves a new value and then its new expiry date, or marks it as not expiring. If the value is not confirmed saved, the date is left alone. Restart is a separate step that applies every saved change of the app. Build-time secrets need a redeploy instead.

**Settings > Security** also lists secrets not changed for longer than the limit, oldest first, with their names and age only.

## CLI

```sh
levelrail-cli apps secrets rotation set web JWT_SECRET --interval-days 30 --grace-hours 24 --auto
levelrail-cli apps secrets rotation list web
levelrail-cli apps secrets rotation due
levelrail-cli apps secrets rotation rotate web JWT_SECRET --yes
levelrail-cli apps secrets rotation remove web JWT_SECRET
levelrail-cli apps secrets rotation replace web JWT_SECRET --value-file ./new-secret.txt --yes
```

`due` lists policies across every app and needs the root ability.

`rotation replace` writes a new value and does not restart the app unless you pass `--apply`. Pass the value with `--value-file` (a path, or `-` for stdin), or leave it out to have one generated. The old value is kept as `<KEY>_PREVIOUS` for the grace window, and `--yes` is required. Without `--apply`, the command prints the one to run to pick the new value up. Never pass the value as a command argument.

## Replace a secret that leaked into the logs

In the dashboard, open the app's **Environment** page and select **Replace** on a finding under **Seen in logs**. Enter the new value: it is stored, the app restarts, and the finding closes only after that restart is healthy. Each step shows its own result. An answer the server did not confirm is shown as unconfirmed. While the window stays open, **Restart and close** or **Check again** finishes the job without entering the value again.

The value is never kept in the browser, so after you close the window or reload the page you must type it again. If the earlier try already stored it, the server answers that the value is the same: confirm that the stored value is the new one, then select **Restart and close**. That run reports that it did not change the value. Closing the window does not stop a step already sent, and **Replace** stays disabled for that finding while the run goes on in the same page. A reload loses track of the run, so check the app's deploys before you start again.

`apps secrets leaks <name>` lists secrets the app printed in its own logs, with the next command for each one in the NEXT column. For one of the app's own secrets, one command does the whole repair:

```sh
levelrail-cli apps secrets leaks web --replace sl_1a2b --value-file ./new-secret.txt
```

It shows what will change and asks first (`--yes` skips the question, `--dry-run` only shows the plan). Then it stores the new value, restarts the app, waits until that restart is healthy and dismisses the finding. Use `--value-file -` to read the value from stdin; piped input also needs `--yes`. `--generate` lets the server create a random value: use it only for a secret your own app defines, never for a key another company issued.

- **Revoke the old key at its issuer.** Levelrail cannot do that for you. The app can also still read the old value as `<KEY>_PREVIOUS` until the grace window ends.
- **If the restart fails or takes too long, the finding stays open** and the new value stays stored. The command prints what to run next. Do not replace the value a second time.
- **If the app prints the secret again after the restart began, the finding stays open.** Fix the code that prints it first. A finding closed this way opens again on the next hit, without the quiet window a plain `--dismiss` has.
- **If log leak detection is off, or hits were dropped, the finding stays open**, because nothing can prove the app stopped printing the secret.
- A value equal to the stored one is refused, because it would not replace anything.
- Like `rotation replace`, it creates a rotation policy for the secret when none exists.

These are refused before anything changes, with what to do instead: shared secrets, database and bucket credentials, values from an external secret store or an integration, key shapes that are not stored secrets, old values kept as `<KEY>_PREVIOUS`, locked secrets, secrets also used while building, and apps that are stopped, protected or on Kubernetes.

These are not refused up front, the server decides. The dashboard warns about them first:

- **The app is in a protected environment.** If you may not change apps there, the server refuses and nothing is stored. If you may store but not restart, the value is stored and the finding stays open.
- **The app is managed by a stack.** A later apply with `--secret` may overwrite the value, unless the stack marks it as [`existing: true`](/stacks). A stack with the `lock` drift policy refuses the change with `409`, and nothing is stored.

## API

| Route | Purpose |
| --- | --- |
| `GET /api/v1/apps/{name}/secret-rotation` | Policies of one app. |
| `PUT /api/v1/apps/{name}/secrets/{key}/rotation` | Create or update a policy. |
| `DELETE /api/v1/apps/{name}/secrets/{key}/rotation` | Remove a policy. |
| `POST /api/v1/apps/{name}/secrets/{key}/rotation/rotate` | Rotate now. Answers `409` for a non-auto policy or a refused rotation, `502` when the restart failed. |
| `GET /api/v1/secret-rotation` | Every policy, root only. |

## Limits

- Per-app secrets are covered by policy. The rotation engine can also rotate a shared variable (policy service name starting with `shared:`) and restarts its consuming apps one at a time, stopping at the first failure.
- Database role passwords keep their own [rotation path](database-access.md). A policy does not rotate them, because nothing would receive the new password.
- Generated values are random hex strings. A secret that must follow a specific format should not be auto-rotated.
- Apps that read `<KEY>_PREVIOUS` get a grace window. Apps that do not move to the new value at the restart.

## Troubleshooting

### Rotation status shows "overdue" but was never set to rotate

Likely cause: The rotation policy is set to a very short interval (for example, 1 day), and the last rotation was more than that interval ago.

How to confirm: Check the policy details: `levelrail-cli apps secrets rotation list <app>` shows the interval and next due date. Compare the next due date to today.

Fix: Rotate the secret manually: `levelrail-cli apps secrets rotation rotate <app> <key> --yes`. Then adjust the interval if needed: `levelrail-cli apps secrets rotation set <app> <key> --interval-days 30`.

Still stuck: Check when the secret was last written: `levelrail-cli audit-log --resource <app> | grep <key> | tail -5`.

### Rotation fails with "restart_failed"

Likely cause: The app failed to come up healthy after the new secret was applied.

How to confirm: Check the app status: `levelrail-cli apps status <app>` shows the current state. Check recent logs: `levelrail-cli apps logs <app> --since 5m` for errors related to the secret.

Fix: The new secret value has already been applied. Verify the secret is correct in your app configuration, then retry the restart: `levelrail-cli apps secrets rotation rotate <app> <key> --yes`. Or manually inspect and correct the issue, then restart the app: `levelrail-cli apps restart <app>`.

Still stuck: Check if the app is expecting a specific secret format or has the secret hardcoded somewhere (which would break after rotation).

### Grace window value (`<KEY>_PREVIOUS`) not available in the app

Likely cause: The grace window is set to 0 (disabled), or the restart happened before the app could read the previous value.

How to confirm: Check the policy: `levelrail-cli apps secrets rotation list <app>` shows the grace window duration. If it is 0, the previous value is not kept. Check how long the grace window is: after a rotation, `<KEY>_PREVIOUS` should be available for that many hours.

Fix: To enable the grace window, set it: `levelrail-cli apps secrets rotation set <app> <key> --grace-hours 24`. For the next rotation, the previous value will be available. To use the previous value now, you must manually set it back (since rotation has already happened).

Still stuck: See [What a rotation does](/secret-rotation#what-a-rotation-does) for the grace window behavior.

### Auto-rotate generated a value in wrong format

Likely cause: The auto-generated random hex string does not match the format the third-party service expects.

How to confirm: Check what the app is expecting (check the docs or the service provider). Auto-generated values are 64 random hex characters. If the service expects something different (for example, a URL-safe base64 string or a specific format), auto-rotate will not work.

Fix: Turn off auto-rotate for this secret: first remove the current policy (`levelrail-cli apps secrets rotation remove <app> <key>`), then recreate it without `--auto`: `levelrail-cli apps secrets rotation set <app> <key> --interval-days 30`. Manual rotation allows you to generate the value in the correct format from the third-party service and provide it.

Still stuck: See [Limits](/secret-rotation#limits) for details on auto-generated value format.

### Secret is locked and cannot be rotated

Likely cause: Another operation is currently writing to this secret (for example, a deploy in progress).

How to confirm: Check the secret's locked state: `levelrail-cli apps secrets list <app>` shows the locked state of every key (`--json` prints it for scripts), and the key reads as locked. Wait for any in-flight deploys to complete: `levelrail-cli apps status <app>` should show no pending state.

Fix: Wait for the lock to clear (usually takes 1-2 minutes as the current operation finishes). Then retry the rotation: `levelrail-cli apps secrets rotation rotate <app> <key> --yes`. If the lock persists after 10 minutes, restart the control plane or check logs for errors.

Still stuck: Check control plane logs for secret lock errors: `lrail logs --since 30m | grep "secret.*lock"`.

### Policy removed but `<KEY>_PREVIOUS` still exists

Likely cause: The grace window had not expired yet when the policy was deleted, so the previous value is still present.

How to confirm: Check if the env variable still exists: `levelrail-cli apps env <app> | grep PREVIOUS`. If it is there, wait for the grace window to expire and the app to be restarted, or manually delete it.

Fix: The `<KEY>_PREVIOUS` will be automatically deleted when the grace window expires and the app is next restarted. To remove it immediately, delete it manually: `levelrail-cli apps secrets delete <app> <KEY>_PREVIOUS` (add `--force` if the key is locked).

Still stuck: See [Dashboard](/secret-rotation#dashboard) or [Environment](/environment-and-secrets) to delete env variables manually.

## Shared variables

A secret shared variable at a project, organization or environment scope can be rotated in one call:

```
lrail shared-env rotate --scope project --id <id> DB_PASS --value-file ./new-secret.txt
```

The route is `POST /api/v1/{projects|organizations|environments}/{id}/env/secrets/{key}/rotate`. `--value-file -` reads the value from stdin. Without a value the server generates a random one, so always pass one for a key another company issued. It writes a new value (the request value, or a generated one) and restarts the apps that inherit the scope one at a time, stopping at the first failed restart. Run it again after a failure: the value already written is kept and only the apps that have not restarted since the rotation are restarted. Sending a different value before that answers 409 with the unfinished apps and stores nothing: rotate once without a value first. [Protected apps](/deploy-safety#protecting-an-app) are named in the answer (`held_apps`) and never block a new value. They keep running on the old value and are restarted after you unprotect them, and a second rotation also replaces the previous copy they may still depend on. Apps are matched by their project or environment, and an organization covers the apps of its projects.

Each app that picks up the new value gets its own audit entry (`secret.rotate.consumer`, or `secret.rotate.consumer_failed` for the one that stopped the run). A failed run names the apps updated so far in the server log. Two live settings pace the run: `secrets.rotation_batch_size` (apps per run, 0 for all, the next call or sweep continues with the rest) and `secrets.rotation_pause` (wait between apps, default 5s). This path is covered by unit tests with fakes and is unproven on a real host.
