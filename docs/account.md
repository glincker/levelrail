---
title: "Your account"
description: The Account page, your own profile, sign-in security, active sessions, API tokens and a plain-language view of what you can manage.
"og:url": "https://docs.levelrail.com/account"
---

Settings, Account is the personal half of access: everything about your own sign-in, in one place.

## Sections

- **Profile**: your email and a display name you can edit inline. Names and emails are normalized when saved (surrounding spaces trimmed, equivalent character forms unified, emails lowercased), and some invisible or control characters, such as zero-width characters and line breaks, are rejected with a message naming the field. Display names allow up to 100 characters and emails up to 254 bytes. The same rules apply to organization, team, project and token names.
- **Profile photo**: upload and crop a picture, import one from an `https` link, or design one from a style and a color. The browser shrinks an upload before sending it. For a link, the server downloads the picture once and keeps its own two small copies without metadata, never the link. Links accept PNG, JPEG and GIF (first frame). Limits are the `account.avatar_*` [runtime settings](/runtime-settings-security#account). Without a photo you get your initials; a Gravatar is used only if you switch it on (off by default, it shares a hash of your email with Gravatar).
- **Password**: change it; this signs out your other sessions.
- **Two-factor** and **Passkeys**: enrol or remove second factors. Passkeys show their provider, synced or device-bound status and last use, and can be renamed, tested and removed (see [Security](/security#passkeys)).
- **Active sessions and trusted devices**: every browser signed in as you. End one, or sign out all others. Trusted devices are browsers that skip the new-device check; remove any you no longer use.
- **Preferences**: your timezone, language, theme and the page the dashboard opens after sign-in. They follow your account to every browser.
- **Email address**: change the address you sign in with. A link goes to the new address first, you confirm it while signed in, and the old address gets a notice. It needs a password and a configured email sender; without one the card links to Email settings.
- **Linked accounts**: the identity providers linked to your sign-in, and the ones you can still link. See [Linked accounts](#linked-accounts).
- **My API tokens**: how many active tokens you hold, with a link to manage them.
- **My access**: your access level, teams, attached IAM policies and, for each area you cannot manage, the permission that is missing.
- **My activity**: what your own account did, newest first: sign-ins, token use, session changes, passkey and two-factor changes, preferences and exports. Filter by category. Only your own rows are ever listed.
- **Export my data**: a zip of your profile, preferences, sessions, tokens (never their secrets), linked providers, team roles and activity. Built in the background, kept for 15 minutes.
- **Danger zone**: delete your own account after re-confirming your password (or passkey) and typing your email. It lists what blocks it, each with a button to fix it: being the last administrator, or the only owner of a team that still has members or projects. Your tokens are revoked and you are signed out everywhere.

## Linked accounts

The **Linked accounts** card sits under Sign-in and security. Each linked provider shows the account it is linked to and when; a provider an admin has turned off stays listed, so you can still unlink it.

Linking and unlinking need fresh proof that it is you:

- With a password or passkey, you confirm with it each time.
- With neither, you need a browser session that a provider sign-in (OAuth or SAML) opened within the last 5 minutes (`APP_LINK_RECENT_SIGN_IN`, at most 15 minutes). Otherwise the answer is `recent_sign_in_required`: sign out and in again, then retry. Login links and token sessions never count.

Linking finishes only in the same live session that started it, applies the provider's allowed domains and Microsoft tenant, and does not sign you in again. Signing in with a linked provider does not ask for this server's authenticator code. An account that is disabled or must change its password cannot link.

You cannot unlink your last way in. A password or passkey counts unless enforced SSO blocks it, a linked provider counts only while it is turned on, and an authenticator app alone does not count.

Both changes appear in your activity, and are mailed to you when email is configured.

This is how a provider or SAML connection is attached to an existing account: sign-in never links by email, it answers that an account already exists. Root accounts cannot link SAML.

## One-time secret links

**Settings > Account** can create a link for a pasted password or key that opens exactly once. The link is shown only when you create it. Open links are listed there and can be deleted.

## From the API

| Route | What it does |
| --- | --- |
| `PATCH /api/v1/auth/profile` | Change your own display name (1 to 80 characters). Session only. |
| `GET /api/v1/auth/my-access` | Your tier, abilities, teams, linked providers, attached policies and per-area capabilities. |
| `GET /api/v1/security/sessions` | Your live sessions, trusted devices and tokens. Never returns token values. |
| `DELETE /api/v1/security/sessions/{id}` | End one of your sessions. |
| `POST /api/v1/auth/sessions/revoke-others` | End every session except this one. |
| `GET /api/v1/auth/my-activity` | Your own activity feed. By default only security events (sign-ins, password, two-factor, passkey, session, token, provider, email, export and delete changes); `?kind=all` adds raw API requests. `?kind=` also takes `sign_in`, `security`, `sessions`, `tokens`, `token_use`, `account`, `failed`; `?limit=` (1 to 100) and `?cursor=` from `next_cursor`. |
| `GET /api/v1/auth/my-credentials` | Your live sessions and active tokens, read only, never a token secret. |
| `GET` / `PUT /api/v1/auth/preferences` | Your timezone, language, theme, landing page and Gravatar choice. |
| `GET` / `PUT` / `DELETE /api/v1/me/preferences/appearance` | Your dashboard look saved to your account so it follows you across browsers. The body is a JSON object of strings, numbers, booleans and nested objects (up to 4 levels), at most `account.preferences_max_bytes` (default 8192; `413` over it). `GET` answers `{"value":null}` when nothing is saved. CLI: `levelrail-cli me appearance [get\|set <file\|->\|reset --yes]`. |
| `GET` / `PUT` / `DELETE /api/v1/me/preferences/ui-mode` | Your own [usage mode](/usage-modes) (`server`, `home`, `hybrid`, `computer`) so it follows you across browsers. `PUT` takes `{"mode":"<mode>"}` and answers `400` for any other value. `GET` answers `{"mode":null}` when none is saved, and `DELETE` removes it. It only ever reads and writes your own account. |
| `GET` / `PUT` / `DELETE /api/v1/me/preferences/view-mode` | Your dashboard or canvas view per surface (`project`, `infra`). `PUT` takes `{"surface":"project","mode":"canvas"}` and keeps the other surface. CLI: `levelrail-cli auth ui view-mode get\|set\|reset`. See [Canvas and dashboard views](/canvas-and-dashboard-views). |
| `GET` / `PUT` / `DELETE /api/v1/me/preferences/layout` | Your sidebar order, pins and dashboard cards, so they follow you across browsers. The body is the layout document (`{"v":1,...}`), unknown fields are refused, and `account.preferences_max_bytes` limits its size. CLI: `levelrail-cli auth ui layout get\|set\|reset`. |
| `POST /api/v1/auth/export`, `GET /api/v1/auth/export/{id}`, `GET /api/v1/auth/export/{id}/download` | Request, poll and download your data export. One request per minute per user (`429` with `Retry-After` otherwise); finished jobs are swept after 15 minutes. |
| `GET /api/v1/auth/delete-account/check`, `DELETE /api/v1/auth/account` | See what blocks deleting your account, then delete it (typed email plus a password or step-up proof). |
| `GET /api/v1/auth/linked-accounts` | Your linked providers (name, account label, date, whether each can be unlinked), the ones you can still link, and which proof applies (`step_up` or `recent_sign_in`). Never returns the provider's account id. |
| `POST /api/v1/auth/oauth/{provider}/link/start` | Start a link: returns `authorize_url`. Browser session only, with fresh proof. The old `GET` starts nothing and redirects to the account page. |
| `DELETE /api/v1/auth/link/{provider}` | Unlink a sign-in provider, with fresh proof: a step-up, or `password` (and `code` with two-factor) in the body. Refused with `last_sign_in_method` when it is your only way in. |
| SAML connections | Use `saml:<connection-id>` as `{provider}` in the two calls above. The CLI takes the same value: `auth link saml:<id>`, `auth unlink saml:<id>`. |
| `GET` / `POST /api/v1/auth/email-change`, `POST /api/v1/auth/email-change/confirm` | Whether email can be sent, request an address change (3 per hour per user, the same answer for a taken address), confirm it with the token from the mailed link's `#confirm_email=` fragment. The confirm step applies the address and spends the token in one transaction. Session only. |

Every route here is scoped to the caller, and the account always comes from your credential, never from the request. Another user's sessions read as not found unless you are an admin using `?user_id=`. A token can use the read routes when it belongs to a user and holds `read:sensitive` (activity, sessions, export) and the write routes with `write:sensitive`.

## From the CLI

```bash
levelrail-cli auth whoami --access
```

Prints your access level, abilities, teams and attached policies, then one line per area: `can` or `cannot`, with the missing ability for the latter. Add `--json` for the raw response.

```bash
levelrail-cli auth activity [--kind security] [--all] [--limit 25]
levelrail-cli auth email-change request --new-email you@new.example
levelrail-cli auth email-change confirm --token TOKEN
levelrail-cli auth preferences get
levelrail-cli auth preferences set --timezone Europe/Berlin --theme dark
levelrail-cli auth export --out my-data.zip
levelrail-cli auth linked
levelrail-cli auth link github
levelrail-cli auth unlink github
levelrail-cli auth delete-account --confirm you@example.com
```

`--all` shows raw API requests too. `email-change` and `delete-account` log in with `--username` and `--password` (prompted if omitted), and takes `--code` when two-factor is on. All of them accept `--json`.

`auth link` only opens the dashboard page (`--print` or `--json` prints the address): a terminal cannot finish a browser consent.

`auth unlink` asks for your password, and takes `--username`, `--password` and `--code`. With two-factor on, `--code` signs in and you are asked for the next code to confirm; without a terminal, add `--recovery-code`. This is a change: a token alone no longer unlinks, so update scripts that relied on it.

## From MCP

Read-only tools: `whoami`, `get_my_access`, `list_my_sessions`, `list_my_tokens` (never a secret) and `list_my_activity`. None of them changes the account.
