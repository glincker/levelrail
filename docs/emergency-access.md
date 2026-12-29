---
title: "Emergency access"
description: "Get back into a control plane you cannot sign in to: reset the admin password, mint a root token from the host, or use a break-glass token made earlier."
"og:url": "https://docs.levelrail.com/emergency-access"
---

If sign-in is broken (a lost password, passkeys that cannot work without HTTPS, a lockout after failed attempts, a stale session), you do not need to reinstall. Every route below needs root on the host that runs the control plane, the same trust boundary as the data directory itself. None of them is reachable over the network, so none of them widens the attack surface.

## Reset the admin password

```bash
sudo APP_DATA_DIR=/var/lib/levelrail-data /usr/local/bin/levelrail recover-admin --username admin
```

The username must already exist: a name that does not match stops with the list of admin accounts. Add `--create` to make a new root account.

Lost your authenticator and recovery codes too? Add `--reset-2fa`. It removes two-factor authentication from that account (passkeys are kept), revokes its sessions and trusted browsers, and writes an audit entry. It runs only on the server host; there is no HTTP equivalent.

Another root user can also reset it from Settings > Users, or with `levelrail-cli users reset-2fa <id>`. Both ask you to confirm it is you, and neither works on your own account. The wrong-code budget and lockout length are the `auth.mfa_max_failures` and `auth.mfa_lockout` settings.

This sets a new random password and prints it once. The password is temporary: the next dashboard sign-in asks for a new one before anything else opens. To choose it yourself add `--password <new>`, and `--no-password-change` when a script has to keep using it. A password that is too short or too long is refused before anything changes.

It also ends that account's sessions, clears its login lockout and cancels its waiting approvals, one-time sign-in and session links, emailed password reset links, pairing codes, calendar feed address and approved device, agent and MCP sign-ins that were not collected yet. Every run writes an audit entry (`account.password_reset_by_host`), without the password, and `--revoke-access` adds one with the counts (`account.access_revoked_by_host`). Use it when you can reach the sign-in page but cannot get past it.

API tokens, agents, connected MCP apps, passkeys and linked sign-ins (Google, GitHub, SAML) work without the password, so they are kept and counted in the output. If someone else may have had the account, add `--revoke-access` to revoke or remove all of them. CI jobs and scripts that use this account's tokens stop working. The dashboard also lists the account's passkeys right after you set the new password, so you can remove one you do not recognize.

## Allow sign-ins again after a hold

```bash
sudo APP_DATA_DIR=/var/lib/levelrail-data /usr/local/bin/levelrail security reset-approval-policy
```

If `auth.approval_without_session` is `hold` and no one can approve a sign-in, this sets it back to `allow` and writes an audit row. It works with the control plane stopped. The host `approve-signin` command also keeps working while the setting is `hold`. See [Security center](/security-center#approval-without-a-session).

## Mint a short-lived root token

```bash
sudo APP_DATA_DIR=/var/lib/levelrail-data /usr/local/bin/levelrail emergency-token --ttl 1h
```

This prints a root API token once and never stores it in plaintext. Use it when the dashboard is unusable but you still need to fix something, for example enabling HTTPS or creating a user:

```bash
APP_API_URL=http://<server>:8080 APP_API_TOKEN=<token> levelrail-cli settings ingress get
```

What keeps it safe:

- Host access only: it opens the data directory directly, so it cannot be called over HTTP.
- Capped: at most `tokens.emergency_max_live` (default 3, seeded by `APP_TOKENS_EMERGENCY_MAX_LIVE`, 0 means no limit) emergency tokens are valid at once. Minting another revokes the oldest ones beyond the cap, prints how many, and records the count in the audit entry. Revoked and expired tokens are removed later by the token retention settings, or sooner with `levelrail-cli tokens prune`.
- Cleaning up: `levelrail-cli tokens ls --kind emergency` lists them. `levelrail-cli tokens revoke --kind emergency` previews the count and names, asks you to confirm, then revokes (it needs a signed-in session, not an API token). `levelrail-cli tokens prune --older-than 30d` deletes revoked and expired tokens older than 30 days, after showing the counts and asking. `levelrail-cli doctor` warns (check `tokens_hygiene`) when more emergency tokens are valid than the cap, when expired tokens stay past the retention window, or when tokens are about to expire, and prints the exact command for each.
- Short lived: the default is one hour. `--ttl` accepts 1 minute up to 24 hours, and `APP_EMERGENCY_TOKEN_MAX_TTL` raises or lowers that cap on the control plane.
- Visible and revocable: it appears as `emergency (host)` under **Settings, CLI Access** with its expiry, and you can revoke it there before it runs out.
- Audited: every mint is written to the audit log and the control plane log.
- Owned by an admin: it acts as the named admin (`--username`) or the first admin, never as an anonymous credential.

## Make a break-glass token in advance

While you can still sign in, create a token in **Settings, CLI Access** named `break-glass`, with the abilities you would need and an expiry (30 days is a reasonable rotation). Store it in your password manager, outside the server. It works from anywhere and does not need host access, so treat it like a root password: scope it, expire it, and revoke it once used.

## Other recovery routes

| Situation | Route |
| --- | --- |
| First run, no admin yet | `sudo APP_DATA_DIR=/var/lib/levelrail-data levelrail setup-token` (or `docker compose exec levelrail /app/levelrail setup-token`) prints the one-time setup token |
| Bad upgrade | Restore the pre-migration snapshot with `levelrail restore-db` |
| Session policy blocks your address | `levelrail access-policy-reset --yes` removes every session policy |
| CLI already logged in | `levelrail-cli auth login --device`, approved from any signed-in session |

## Emergency lock

On a suspected compromise a root user can lock the instance with `POST /api/v1/security/emergency-lock`. The body carries `confirm: "LOCK"`, a `reason` and a fresh `step_up` proof (the dashboard's step-up grant or the owner's password). One action then:

- freezes every deploy, including overrides, until unlocked. The freeze is stored in the database and survives a restart;
- ends every other session and revokes every token, including CI exchange and other owner-less tokens. The acting session (or the acting token) stays, and so do the control plane's own short-lived tokens (assistant, stack drift and stack sync). Node and agent credentials are certificates and join tokens, not API tokens, and are not touched. CI and stack OIDC exchanges are refused while locked;
- writes one audit row (`emergency.lock`) with the reason and the counts, never a secret.

If any revocation fails, the call answers `207` with the failure counts, and the audit row records them; run it again. Nothing is deleted. Saved freeze overrides do not apply during a lock. Rollbacks, the reconciler (health restarts, crash recovery) and backups keep running; scheduled restarts and scheduled deploys are skipped, and git or webhook pushes are refused, not held, so push again after the unlock. Deploys queued before the lock run after it.

Unlock with `POST /api/v1/security/emergency-unlock` (root, `confirm: "UNLOCK"`, a `reason`, the same `step_up` as the lock, audited as `emergency.unlock`). Check the state with `GET /api/v1/security/emergency-lock`. Unlocking lifts the deploy freeze only: revoked sessions and tokens stay revoked, so sign in again or mint new tokens.

If you locked yourself out of every root credential, lift the lock from the host. It works with the control plane stopped and writes an audit row:

```bash
sudo APP_DATA_DIR=/var/lib/levelrail-data /usr/local/bin/levelrail emergency-unlock --yes
sudo APP_DATA_DIR=/var/lib/levelrail-data /usr/local/bin/levelrail emergency-token --ttl 1h
```

### From the CLI

```bash
lrail security lock --reason "suspected token leak" --confirm LOCK
lrail security lock-status
lrail security unlock --reason "rotated and verified" --confirm UNLOCK
```

The reason is required. The word `LOCK` (or `UNLOCK`) must be typed at the prompt or passed with `--confirm`; `--yes` does not replace it. Your password is asked for at a hidden prompt, never taken from flags or the environment. When some revocations fail the lock still holds, the command exits `9` with the counts, and running it again retries them. `lock-status` and all three commands accept `--json`.

## Locked out by a session policy

An IP allowlist or a required second factor in a [session policy](session-policy.md) can lock everyone out, including holders of an emergency token. Remove every session policy from the host, then sign in again:

```bash
sudo APP_DATA_DIR=/var/lib/levelrail-data /usr/local/bin/levelrail access-policy-reset --yes
```

The reset is written to the audit log.

## Single sign-on is broken

When [SAML single sign-on](sso-saml.md) is required, root users keep password sign-in on purpose: it is the break-glass path when the identity provider is down or misconfigured. Sign in as root with the password, fix or disable the connection, or turn off **Require SSO for non-root users**. `recover-admin` above resets that password if it is lost.

## Passkeys and HTTPS

Passkeys only work on an HTTPS dashboard URL. On a fresh server without HTTPS, sign-in falls back to the password automatically. Turn on HTTPS under **Domains** and passkeys become available.

## See also

Roles and access control are covered in [Access control](/access-control).
