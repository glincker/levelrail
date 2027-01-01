---
title: "Session policy"
description: "How long a session stays signed in for everyone and per team: idle timeout, maximum session age, IP allowlist and required two-factor sign-in, enforced on every request, plus a host-side lockout recovery."
"og:url": "https://docs.levelrail.com/session-policy"
---

There are two layers. **Instance limits** apply to everyone and answer "how long can a session stay on". A **team policy** adds rules for that team's members and can only tighten the instance limits, never loosen them. Every authenticated request is checked against the policies of all the teams the caller belongs to, before any handler runs. Someone in several teams gets the strictest combination: the shortest timeouts, every allowlist, the smallest session cap, and MFA if any team requires it.

## Instance limits

| Limit | Default | Range | Setting |
| --- | --- | --- | --- |
| Session lifetime | 24 hours | 15 minutes to 90 days | `sessions.max_lifetime` |
| Idle timeout | 8 hours | 5 minutes to 90 days, or off | `sessions.idle_timeout` |
| Keep me signed in | 30 days | 1 to 90 days, 0 turns it off | `sessions.remember_days` |
| Idle timeout when kept signed in | 7 days | 5 minutes to 90 days, or off | `sessions.remember_idle` |
| Sessions per person | no limit | 1 to 1000, oldest signed out first | `sessions.max_per_user` |
| Sign-out warning | 5 minutes | 1 minute to 1 hour | `sessions.expiry_notice` |

They are live settings: a saved value applies to the next request, without a restart. Environment variables only seed the defaults. A shorter lifetime also applies to sessions that are already signed in. A longer one applies to new sign-ins.

With **Keep me signed in** turned on, the sign-in page shows a checkbox. A session signed in with it lasts the longer time and uses the kept idle timeout instead of the normal one. Team policies still apply to it. Saved and environment values win over these defaults. An instance that already saved `sessions.remember_days` also gets the 7 day idle timeout on kept sessions.

```bash
levelrail-cli session-policy instance
levelrail-cli session-policy instance-set --max-age 24h --idle 8h --remember-days 30 --remember-idle 168h --max-sessions 5
levelrail-cli session-policy sign-out-everyone --yes
```

A change that allows longer sessions, or that ends sessions that are live now, asks for confirmation (`--yes`, or `"confirm": true` in the API). Signing everyone out keeps API tokens and trusted browsers, so CI keeps running.

### Before a session ends

The dashboard shows a warning shortly before a session ends. **Stay signed in** restarts the idle timeout. It never moves the maximum lifetime: when that is what is left, the warning asks you to save your work and sign in again. API tokens cannot use it.

## Team rules

| Rule | Effect | Applies to |
| --- | --- | --- |
| Idle timeout | A session unused for this long is ended (at least 5 minutes) | Sessions |
| Maximum session age | A session older than this is ended, however active (at least 15 minutes) | Sessions |
| Allowed networks | Requests from any other address are refused with `ip_not_allowed`. One IP or CIDR per entry, IPv4 or IPv6, up to 100 | Sessions and API tokens |
| Concurrent sessions | At most this many full sessions per person (1 to 1000, 0 is no cap). Over the cap, **evict oldest** ends the oldest sessions (`session_evicted`, 401) or **reject** refuses the newer session (`session_limit`, 409). With several caps, the smallest applies and reject wins | Sessions |
| Require two-factor sign-in | A user without an authenticator app or passkey can only reach the enrollment and sign-out routes until they add one (`mfa_enrollment_required`). SAML sign-ins count as MFA, since the IdP handles it | Sessions |

An ended session answers 401 with `session_idle_timeout` or `session_max_lifetime` and is revoked, so the dashboard returns to the sign-in page. Between a team rule and an instance limit, the shorter wins.

If the policy cannot be read, requests are refused with 503 rather than let through.

## Configure

Open **Settings, Session policy**, choose **Edit policy** on a team, start from a profile (Relaxed, Balanced or Strict), adjust it, and save. The sentence next to **Save** says what the policy does. Or:

```bash
levelrail-cli session-policy set org_default --idle 30m --max-age 12h --allow 203.0.113.0/24 --allow 2001:db8::/32 --require-mfa --max-sessions 3 --on-limit evict_oldest
levelrail-cli session-policy list
levelrail-cli session-policy effective
levelrail-cli session-policy clear org_default
```

`set` replaces the whole policy: a rule you leave out is turned off. Every user is a member of the default team (`org_default`), so its policy is effectively instance-wide.

### Lockout protection

Saving is refused when the new policy would block the admin saving it: your own current address must be allowed, and you must have a second factor before requiring one. **Your address** at the top of the page is the address the server sees.

Behind a reverse proxy, the address comes from `X-Forwarded-For` only when the TCP peer is loopback or listed in `APP_INGRESS_TRUSTED_PROXIES`. Otherwise the peer address is used and forwarded headers are ignored, so a client cannot spoof its way into an allowlist.

## Session binding

At sign-in a session remembers a coarse fingerprint: the browser family (with its major version for display) and the network prefix, IPv4 /24 or IPv6 /48. Addresses follow the same trusted-proxy rules as the rest of the API. The runtime setting `sessions.binding` decides what a change does:

| Value | Effect |
| --- | --- |
| `off` (default) | Nothing is compared. Mobile networks and roaming laptops keep working |
| `warn` | One security event per change, and a "Changed network" badge with the reason in **Sessions and devices** |
| `require` | The session is ended and the request answers 401 `session_rebind_required`: sign in again |

A browser update or a new address inside the same /24 or /48 is not a change. Only the browser family and the network prefix are compared and shown, never the full address or user agent. Keep `off` unless people sign in from fixed places; `require` suits admins on a fixed network.

```bash
levelrail-cli settings runtime set sessions.binding warn
levelrail-cli security sessions list
```

The last change per session is kept in memory, so it resets when the control plane restarts.

## Recovering from a lockout

If an allowlist or MFA requirement locks everyone out, remove every session policy and saved instance limit from the host. This opens the data directory directly, so it works without network access to the API, and it is written to the audit log:

```bash
sudo APP_DATA_DIR=/var/lib/levelrail-data /usr/local/bin/levelrail access-policy-reset --yes
```

Restart the control plane if it says instance limits were reset, then sign in again. `recover-admin` still resets an admin password, and `emergency-token` still mints a root token, but that token is subject to the allowlist like any other, so run `access-policy-reset` first if your address is blocked. See [Emergency access](emergency-access.md).

## Things to know

- Existing API tokens keep working without MFA; the MFA rule applies to dashboard sessions. Tokens are still bound by the allowlist.
- The session cap is enforced by the API middleware, not by the sign-in library: the library's own cap is a single global value and cannot differ per team. A new session is checked on its first request after sign-in or the two-factor step, so the sign-in itself succeeds and that first request is refused. Sessions already inside the cap are re-checked every 30 seconds. If sessions cannot be listed, the request is refused with 503.
- Pending two-factor sessions do not count towards the cap, only fully signed-in ones.
- Idle time is tracked to about 30 seconds of precision.
- Removing a user from a team removes that team's rules for them at their next request.

## API

| Method | Path | Ability |
| --- | --- | --- |
| `GET` | `/api/v1/security/session-policies` | `root` |
| `PUT` | `/api/v1/security/session-policies/{team_id}` | `root` |
| `DELETE` | `/api/v1/security/session-policies/{team_id}` | `root` |
| `GET` | `/api/v1/security/session-policies/{team_id}/impact` | `root` |
| `GET` | `/api/v1/security/session-policy/effective` | any signed-in user |
| `GET` | `/api/v1/security/session-policy/instance` | `root` |
| `PUT` | `/api/v1/security/session-policy/instance` | `root` |
| `POST` | `/api/v1/security/sessions/revoke-all` | `root` |
| `GET` | `/api/v1/auth/session/status` | signed-in session |
| `POST` | `/api/v1/auth/session/extend` | signed-in session |

The body of a `PUT` is `{"idle_timeout": "30m", "max_lifetime": "12h", "ip_allowlist": ["203.0.113.0/24"], "require_mfa": true, "max_concurrent_sessions": 3, "on_limit": "evict_oldest"}`. `on_limit` is `evict_oldest` (default) or `reject`.

## Require a passkey for root accounts

The runtime setting `security.require_passkey_for_root` (off by default) holds every root-level account without a registered passkey at enrollment: it can reach only the passkey, two-factor and sign-out routes until one is added (`passkey_enrollment_required`). An authenticator app alone no longer counts for root. SAML sign-ins are exempt, as with the MFA rule.

Turning it on while any root account has no passkey is refused with `409 root_passkey_missing`, which names the accounts. Set it with `lrail settings runtime set security.require_passkey_for_root true` or under Settings, Runtime.

The rule applies to dashboard sessions. API tokens owned by a root user are not held by it, so automation keeps working. While the rule is on, root cannot be granted to a user without a passkey, and a root user cannot remove their last passkey. If passkeys are unavailable on the instance, the rule is not enforced and a warning is logged, so root is never locked out by it.
