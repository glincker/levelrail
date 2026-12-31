---
title: "Security center"
description: "The security center scores your instance from its real state, lists what to fix first, manages sessions and devices, and sets sign-in approval and token policy."
"og:url": "https://docs.levelrail.com/security-center"
---

The security center is one page, **Security center** in the sidebar (`/security`). It answers three questions: how exposed is this instance right now, what should you fix first, and who is signed in. It reads the control plane's own state (accounts, tokens, sessions, settings, certificates, the [exposure audit](/exposure-audit)) and never calls anything outside your servers.

## Security score and checklist

`GET /api/v1/security/posture` returns a score from 0 to 100, a grade, and counts by severity. Each failing check costs points: 25 for critical, 15 for high, 8 for medium and 3 for low. A check that could not be read shows as unknown and costs nothing, so a missing data source never makes the score look worse or better than it is.

Anyone with `read` gets the score and counts, plus a short checklist for their own account (two-factor or passkey, recovery codes, a reset flag). Admins (`root`) also get the full platform checklist with the names of the accounts, tokens, domains and nodes behind each failing check. The result is cached for `APP_SECURITY_POSTURE_CACHE_TTL` (default 30s); the exposure audit inside it, which may ask remote agents for their containers, refreshes every `APP_SECURITY_POSTURE_EXPOSURE_TTL` (default 5m). Changing the policy, revoking sessions or a "this wasn't me" report refreshes it at once.

| Check | Severity | Data source | Fix |
| --- | --- | --- | --- |
| Admins without two-factor or a passkey | critical | users with `root`, TOTP status, registered passkeys | Settings > Security |
| Accounts flagged for a new password | critical | "this wasn't me" reports | change the password |
| The Docker API is reachable from the internet | critical | exposure audit findings for ports 2375 and 2376 | Firewall, `firewall exposure` |
| API tokens that hold root | high | live tokens | Settings > API tokens |
| New browser approval is off | high | `APP_AUTH_NEW_DEVICE_APPROVAL` | set it back to `true` |
| Container ports open to the internet | high | exposure audit | Firewall, `firewall exposure` |
| Off-box control plane backups are off | high | disaster recovery status | Control plane backup |
| Domains without a publicly trusted certificate | high | routed domains, stored certificates, ACME setting | Domains |
| Bursts of failed sign-ins | high | failed sign-in counter, see below | Audit log |
| Accounts with no recovery codes left | medium | TOTP status | Settings > Security |
| API tokens that never expire | medium | live tokens | one click: limit new tokens to 90 days |
| API tokens that can approve sign-ins | medium | live tokens holding `signin:approve` | Settings > API tokens |
| Admins can sign in with a code | medium | `auth.code_login` | one click: turn it off |
| HSTS is off while real certificates are in place | medium | HSTS setting and certificates | one click: probe, then turn it on |
| Node agents older than the minimum version | medium | each node's reported agent version | Nodes |
| Routed domains without an enabled shield | low | per-domain shield policies, skipped while a proxy hides client IPs | Domains, Shield |
| No admin has a passkey | low | registered passkeys | Settings > Security |
| API tokens unused for a long time | low | last use, `warn_unused_days` | Settings > API tokens |
| Old sessions still signed in | low | sessions older than `APP_SECURITY_SESSION_MAX_AGE_DAYS` (default 7) | Sessions tab |
| Only password sign-ins need new browser approval | low | `auth.approval_scope` | one click: every method |
| Sign-ins with no other live session are allowed | low | `auth.approval_without_session` | one click: hold, once an approval path exists |
| The master key is missing, or was rotated longer ago than the warn window | low | rotation history, `APP_DOCTOR_MASTER_KEY_ROTATION_WARN_DAYS` | `secrets rotate-master-key` |
| Secrets older than 90 days | low | secret update times | rotate the secret |
| SSH accepts password logins on this server | high | the SSH daemon configuration files on the control plane host | `security host plan` |
| SSH lets root log in with a password | high | the SSH daemon configuration files | `security host plan` |
| Automatic security updates are off | medium | apt or dnf configuration and timers | `security host plan` |
| Minimum TLS version is below 1.2 | high | the `ingress.tls_min_version` setting | the fix plan sets it to 1.2, or `settings runtime set ingress.tls_min_version 1.2` |
| Short-lived token limit is unset or above 30 days | low | the `tokens.max_ttl` setting | `settings runtime set tokens.max_ttl 24h` |
| Production environments without protection | high | environments of kind production and their protected flag | Settings > Environments |
| API tokens (root included) that can write or deploy but have no agent name | medium | live tokens, their abilities and agent label (AI control only governs labelled tokens) | Settings > API tokens |
| AI control is in admin mode | medium | AI control mode | Settings > AI control |
| Agent tokens can change production | medium | labelled tokens (root included) that can write or deploy; passes only while AI control is off or observe, because the environment guard does not cover apply and environment routes | Settings > AI control |
| Production apps with no enforcing deploy policy | medium | deploy policy rules in enforce mode at org, project and environment level (warn-only rules and freeze windows do not count) | Settings > Deploy policies |
| The audit log is not sent anywhere | low | enabled audit export destinations | Settings > Data export |

### Recommendations on a fresh server

A brand new single server cannot do everything on day one, so two failing checks are shown as **Recommended** and cost no score until they matter: off-box control plane backups, and a master key that has never been rotated (the doctor already treats that as informational, so the two views agree). Both stay visible with their fix. They start costing points when at least one app is deployed, or at once if you set `APP_SECURITY_POSTURE_STRICT=true`. A master key that was rotated and is now older than the warn window is a real failing check, and a missing master key always is. Recommended items are counted separately in `counts.recommended` and carry `"recommended": true`. No check was removed or weakened: only whether it lowers the score changed.

HSTS is never on by default. The **Enable HSTS** button first probes every public domain over HTTPS and only turns it on when each serves a publicly trusted certificate; a self-signed or internal certificate blocks it, because browsers give no way past an HSTS error. It covers subdomains and browsers remember it for 180 days. `levelrail-cli security hsts status|enable|disable` does the same, and `PUT /api/v1/security/hsts` refuses with 409 until the probe passes.

A domain counts as served without public TLS when ACME is off, or when its only certificate is from the control plane's internal issuer or has expired. A proxy in front that terminates TLS (`tls_terminated_upstream`) passes the check.

From the CLI:

```bash
levelrail-cli security posture
levelrail-cli security posture --json
```

## Harden this server

The **Server** tab (`/security?tab=server`, admins), `GET /api/v1/security/host-hardening` (root) and `levelrail-cli security host` check three things on the control plane host: SSH password login, SSH root login and automatic security updates. The checks only read files. They run no commands and change nothing.

| Check | Passes when | Fails when |
| --- | --- | --- |
| SSH password login | `PasswordAuthentication no`, and keyboard-interactive or PAM is off | password authentication is on, or unset |
| SSH root login | `PermitRootLogin` is `no`, `prohibit-password` or `forced-commands-only` (unset counts on Debian and Ubuntu) | `PermitRootLogin yes` |
| Security updates | the update tool is configured to install, its timers are enabled and, on apt, a security origin is listed | the tool is missing, switched off or its timer is masked |

A result is **unknown**, never a pass, when it cannot be proven:

- the control plane runs in a container, or process 1 is not systemd
- the host is not Linux, or not Debian, Ubuntu, Fedora, RHEL, CentOS Stream, Rocky or AlmaLinux
- a configuration file or an included file cannot be read (some drop-ins are readable by root only), is over 64 KB, or the include chain is too deep
- a `Match` block can change the answer for some connections, `AuthenticationMethods` is set, or keyboard-interactive could still prompt for a password
- the SSH service is started with extra options that override the files
- `PermitRootLogin` is unset on the RHEL family, or apt settings use the block form

Unknown host checks cost no score. They are counted in `counts.unverified`, not `counts.unknown`, so a container install does not break `security posture --fail-under`.

Limits: the checks read the files on disk, so a change that the SSH service has not reloaded yet is reported as if it were live. Only the control plane host is checked, not other nodes.

### Fix plan

`levelrail-cli security host plan` and the Server tab show ordered steps with commands to copy: prove key login works, back up, write the setting, validate and reload, open a new session, and how to roll back. Nothing is applied for you. Changing SSH settings can lock you out, so keep your current session open and have provider console access first.

## Exposure report

The **Exposure** tab (admins) answers "what can the internet reach" for every app and database: its domains, its published host ports and whether a firewall rule narrows each one. `GET /api/v1/security/reachability` returns the same report (root).

Each finding has a typed fix and a **Re-check** button re-measures it, including the score above:

| Finding | Fix |
| --- | --- |
| An app is published on a direct host port | Automatic: **Serve through the proxy** recreates the container and closes the port (apps on the control plane's own node). Guided for apps on other nodes. |
| A domain has no shield | Automatic: **Apply recommended shield** applies the recommended rate limits. |
| A database or other container port is open to everyone | Guided: opens the database access page or the firewall controls where you pick the allowed addresses. |
| The Docker API is reachable | Guided: opens the firewall controls. |

From the CLI: `levelrail-cli security reachability`, `--recheck` and `--fix ID` (see the [CLI reference](/cli-reference)). The port findings are the same ones the [exposure audit](/exposure-audit) reports, so fixing them raises the score. A node whose firewall rules cannot be read is flagged, because its restricted ports may show as open.

## Sessions and devices

The **Sessions and devices** tab, `GET /api/v1/security/sessions`, and `levelrail-cli security sessions list` show:

- every live session of the account: browser (a short label like "Firefox on Linux" built from a fixed list, never the raw User-Agent), the network it signed in from (the /24 or /48 of its address, which is the only location this platform knows: no GeoIP database is used), when it signed in, when it was last active, and which one is this browser;
- trusted browsers, which skip new browser approval;
- the account's API tokens with when each was last used.

**Sign out** ends one session (`DELETE /api/v1/security/sessions/{id}`, `security sessions revoke <id>`). **Sign out all other sessions** (`POST /api/v1/security/sessions/revoke-others`, `security sessions revoke-others`) keeps the browser you are using and also resets trusted browsers, waiting sign-ins and `signin:approve` tokens, like changing the password does.

An admin can pick another account in the tab, or pass `--user <user id>` (`?user_id=` on the API), to see and end its sessions. Every revoke is audited (`security.session_revoked`, `security.sessions_revoked`), with the target account when it is not the caller's own. Anyone else asking for a session that is not theirs gets a not found answer, so session ids cannot be probed. A token used for these routes must belong to a user and hold `write:sensitive` or `signin:approve`.

## Sign-in protection

### Approval scope

New browser approval (see [Identity and access](/identity-and-access#new-browser-approval)) always applies to password sign-ins. `auth.approval_scope` decides whether it also applies to passkey and OAuth sign-ins:

| Value | Password | Passkey | OAuth / OIDC |
| --- | --- | --- | --- |
| `password_only` (default) | held | not held | not held |
| `all_methods` | held | held | held |

A sign-in is only held when the account already has another live session, so the last way in is never blocked. A held OAuth sign-in returns to the sign-in page, which shows the number to type in the approving session. Set it in the **Policy** tab, with `levelrail-cli security policy set --approval-scope all_methods`, or `PUT /api/v1/security/policy` (root). `APP_AUTH_APPROVAL_SCOPE` sets the default before anyone saves one. If the policy cannot be read, the sign-in is held, never waved through.

### Approval without a session

#### The approval setting {#approval-without-session}

By default a sign-in with a correct password and no other live session goes straight in, because there is no session that could approve it. `auth.approval_without_session` decides what happens then:

| Value | Sign-in with no other live session |
| --- | --- |
| `allow` (default) | signs in, unless the account asked for approval itself |
| `hold` | waits for approval from a path outside the browser |

Use `hold` when you want a password alone never to be enough on a new browser. A held sign-in is approved by a `signin:approve` token owned by the account that signed in, or on the server with the host `approve-signin` command. Browsers that are already trusted keep skipping the pause.

Only a root user can change it, after a fresh password check (and authenticator code if the account has one). Every change is audited and emailed to the admins when mail is set up. Set it in the **Policy** tab, with `levelrail-cli security policy set --approval-without-session hold`, or `PUT /api/v1/security/policy` with `approval_without_session` and `step_up`. It cannot be set from an apply file or a stack sync. `APP_AUTH_APPROVAL_WITHOUT_SESSION` only seeds a fresh install.

Safeguards against locking yourself out:

- `hold` is refused (409 `approval_hold_no_channel`) unless you own a live `signin:approve` token or you confirm you can run commands on the server (`confirm_host_access`, `--confirm-host-access`, or the checkbox in the dashboard).
- The browser or CLI that sets `hold` stays trusted.
- If the policy cannot be read, the last value read is used, never a guess.
- On the server, `sudo APP_DATA_DIR=/var/lib/levelrail-data /usr/local/bin/levelrail security reset-approval-policy` sets it back to `allow` with the API down and writes an audit row. See [Emergency access](/emergency-access).

The policy response carries `approval_hold_note` in hold mode, and Doctor repeats it: hold has no effect while new-device approval is off, SSO and passkey sign-ins are not held under `password_only`, and trusted browsers skip it. [Doctor](/doctor) shows the mode and which approval paths exist, and the posture lists `allow` as a low hardening suggestion, never a failure.

Each account can also turn on **Require approval for new browsers on my account** in the Policy tab (`PUT /api/v1/security/account`). That applies approval to every method for that account whatever the platform scope is. Turning it off needs a signed-in dashboard session; a token can only turn it on.

Break-glass: `APP_AUTH_NEW_DEVICE_APPROVAL=false` on the control plane, then a restart, turns approval off for every method and every account, whatever the scope and account switches say. Use it only when nobody can approve, and set it back afterwards. `recover-admin` on the server still works.

### New sign-in alerts

When an account signs in from a browser and network it has not used before, its owner gets an email with the browser, network and time, and channels opted in to sign-in notices (the same switch as CLI login notices) get a short message. The first browser an account ever uses raises nothing, and a sign-in you approved yourself, or a session link, does not alert. At most `APP_SIGNIN_ALERTS_PER_ACCOUNT_PER_HOUR` (default 5) emails go out per account per hour. Known browsers are remembered as a hash of the browser label and network for `APP_KNOWN_BROWSER_RETENTION` (default 180 days).

The email carries a **this wasn't me** link. Opening it changes nothing; the page has one button. Pressing it (`POST /api/v1/auth/sign-in-alert/disown`) signs that session out, removes every trusted browser of the account, cancels its waiting sign-ins and flags the account for a new password. The flag shows in the checklist and the [attention center](/attention-center) until the password is changed or reset. The link:

- is an HMAC over a random id with a key derived from the control plane's encryption key, so it cannot be forged or altered;
- works once, recorded in the database before anything is revoked;
- expires after `APP_SIGNIN_ALERT_LINK_TTL` (default 6 hours);
- is rate limited per address and only accepted as a same-origin JSON request;
- is sent only to the account's own email, never to a channel, since anyone reading a channel could use it.

### Failed sign-in signals

Failed password sign-ins are counted per typed account name and per address over `APP_SECURITY_FAILED_LOGIN_WINDOW` (default 15 minutes). Reaching `APP_SECURITY_FAILED_LOGIN_ACCOUNT_THRESHOLD` (default 10) for one account or `APP_SECURITY_FAILED_LOGIN_IP_THRESHOLD` (default 20) from one address writes one audit row (`security.failed_logins`), posts one notice to opted-in channels, and adds an attention item (to admins, and to the account owner for their own account). A burst raises one alert per window, not one per attempt. The counts live in memory, so a restart starts them again. This is a signal only: the login throttle and account lockout in the auth engine are what slow guessing down. There is no "new country" signal, since the control plane has no GeoIP data.

## API token hygiene

Three policy settings, each in the Policy tab, `security policy set`, or `PUT /api/v1/security/policy`:

| Setting | Env default | What it does |
| --- | --- | --- |
| `max_token_lifetime_days` | `APP_TOKEN_MAX_LIFETIME_DAYS` (none) | new tokens must set `expires_in_days` from 1 to this; existing tokens are only flagged in the checklist |
| `warn_unused_days` | `APP_TOKEN_WARN_UNUSED_DAYS` (30) | tokens unused this long are listed in the checklist |
| `disable_unused_days` | `APP_TOKEN_DISABLE_UNUSED_DAYS` (off) | tokens unused this long are disabled after a notice |

The sweep runs every `APP_TOKEN_HYGIENE_SWEEP_INTERVAL` (default 1h). A token unused for `disable_unused_days` first gets a notice: an audit row (`security.token_unused_notice`), a channel message and an attention item for its owner and admins. If it is still unused `APP_TOKEN_HYGIENE_NOTICE_GRACE` (default 7 days) later, it is revoked (`security.token_unused_disabled`). Using the token at any point clears the notice. Tokens that belong to no user (minted by the platform itself) are never swept. A value of 0 turns a setting off.

```bash
levelrail-cli security policy get
levelrail-cli security policy set --max-token-lifetime-days 90 --disable-unused-days 120
```

## Audit events

`security.session_revoked`, `security.sessions_revoked`, `security.policy_updated`, `security.device_approval_changed`, `security.new_browser_sign_in`, `security.sign_in_disowned`, `security.token_unused_notice`, `security.token_unused_disabled` and `security.failed_logins`.

## Browser reports

The **Browser reports** tab of the Security page lists content security policy violations that browsers sent since the control plane started, by directive, blocked source and number of reports. API: `GET /api/v1/system/csp-reports` (root).

## Next steps

<CardGroup cols={2}>
<Card title="Identity and access" href="/identity-and-access">

Users, roles, tokens, sign in with a code and new browser approval.

</Card>
<Card title="Exposure audit" href="/exposure-audit">

Find and restrict container ports the internet can reach.

</Card>
</CardGroup>

## Agent and deploy-safety checks

The six checks for agent access, protected environments, deploy guards and audit export read only counts, flags and settings, never a token value. They show as **Recommended** and cost no score until an app is deployed (or `APP_SECURITY_POSTURE_STRICT=true`), so a fresh install is not marked down. The off-box audit anchor check already covers the anchor.

For CI, `levelrail-cli security posture --fail-under 80` exits 1 when the score is below the value, or when any check is unknown (a source could not be read), so an outage cannot raise the score. Production apps with no environment are resolved through their project's default environment. The full checklist needs a root token.

See also the [Encryption view](./encryption-view.md) for the per path encryption state.
