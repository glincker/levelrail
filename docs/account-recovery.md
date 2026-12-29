---
title: Account recovery
description: Every way back into your account if you lose a password, a second factor or a browser, and how to check they work before you need them.
---

# Account recovery

Levelrail keeps sign-in strict, but you should never be locked out of your own platform. This page lists every way back in, in order of comfort, and the check that tells you whether each one works today.

## Check your recovery paths

Settings, Security, Account recovery shows a level: `safe`, `at_risk` or `exposed`.

```
levelrail-cli auth recovery status
levelrail-cli auth recovery test-email
```

The API is `GET /api/v1/auth/recovery-status` for any signed in user, and `POST /api/v1/auth/recovery-status/test-email` for an instance admin. The test goes to your own address only, asks for your password (and authenticator code if you use one) and is audited.

| Path | What it checks |
| --- | --- |
| `email_delivery` | System email is configured and a test send succeeded within `auth.recovery_email_verified_days` (default 30). |
| `account_email_verified` | Your account has an email, and you have signed in or received a test message. |
| `login_code_enabled` | Email one-time code sign-in is on for your kind of account (Settings, Security, code sign-in). |
| `mfa_recovery_codes` | With two-factor on, how many recovery codes remain. A warning shows under `auth.recovery_codes_warn_below` (default 3). |
| `second_admin` | Another admin exists. |
| `host_recovery_documented` | The host commands below exist. |

`safe` needs working, tested email delivery to an address on your account and no broken account path. `exposed` means no email path and no second admin or recovery codes. Everything else is `at_risk`. Emails are shown masked, such as `j***@example.com`.

The dashboard reminder and one inbox entry per admin (no email is sent) are controlled by `auth.recovery_nudge` and spaced by `auth.recovery_nudge_days` (default 7).

## Ways back in, most comfortable first

1. **Email one-time code.** On the sign-in page choose the code option. The code goes to your open dashboard sessions and your email.
2. **Password reset by email.** Use Forgot password on the sign-in page.
3. **Two-factor recovery codes.** Use a saved recovery code instead of the authenticator code. Regenerate them with `levelrail-cli auth 2fa recovery-codes --code <code>`. The dashboard warns you when 3 or fewer are left and offers to make new ones.
4. **A second admin.** Another admin can approve a new browser (`levelrail-cli auth approve <id>`) or make you a one-time login link.
5. **Host commands.** Run on the server, they need no session and work with the API down. Use `sudo /usr/local/bin/levelrail <command>`; with a custom setup put `APP_DATA_DIR=/path/to/data` after `sudo`.

| Command | Use |
| --- | --- |
| `levelrail recover-admin --username <email> [--password <new>] [--reset-2fa] [--revoke-access]` | Reset a password, optionally remove two-factor and everything else that signs in without the password. |
| `levelrail approve-signin <request-id> --match <number>` | Approve a new browser. |
| `levelrail login-link [--user <email>] [--ttl 5m]` | Print a one-time dashboard sign-in link. |
| `levelrail access-policy-reset --yes` | Remove every session policy (IP allowlists, required MFA). |
| `levelrail security reset-approval-policy` | Reset the deploy approval policy. |

## Set up email

Settings, Email adds a provider: Resend, Amazon SES (API or SMTP), Postmark, SendGrid, Mailgun, Google Workspace or Gmail, Microsoft 365, Brevo or any SMTP server. See [Email notifications](/email-notifications). Then run the test above. Delivery proof comes from the email delivery log, so it also expires when old log rows are pruned.
