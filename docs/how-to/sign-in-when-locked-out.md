---
title: "How to sign in when you are locked out of Levelrail"
sidebarTitle: "Sign in when locked out"
description: "Use the recovery path that still works when a password, authenticator or browser is lost, and check your recovery paths before you need them."
---

After this guide you can get back into your account with the first recovery path that still works. Check them now, while you can still sign in, so a lockout is only a short detour.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Try the easy paths first">
On the sign-in page, choose the one-time code option, or use **Forgot password** to get a reset email.
</Step>
<Step title="Use a two-factor recovery code">
If you have two-factor on, enter one of your saved recovery codes in place of the authenticator code.
</Step>
<Step title="Check your recovery paths">
Open **Settings**, then **Security**, then **Account recovery**. It shows a level of `safe`, `at_risk` or `exposed` and what to fix.
</Step>
</Steps>
</Tab>
<Tab title="CLI">
```bash
levelrail-cli auth recovery status
levelrail-cli auth recovery test-email
levelrail-cli auth approve ID
levelrail-cli auth 2fa recovery-codes --code CODE
```

`auth recovery status` lists each recovery path and whether it works today. `auth recovery test-email` sends a test message to your own address. `auth approve` lets another admin approve a new browser by its id. `auth 2fa recovery-codes` makes new recovery codes; it needs a current code.
</Tab>
</Tabs>

## Check before you need it

Run `levelrail-cli auth recovery status` once a month. Fix any path it marks as at risk. The most useful ones are a working email delivery test, a second admin and enough recovery codes. The dashboard reminds you when recovery codes run low.

## Frequently asked questions

### I have no email access and no recovery codes. What now?

Ask another admin to approve a new browser or to make you a one-time login link. If you are the only admin, you need access to the server itself. See [Recover a lost server](/recover-a-lost-server).

### The test email never arrived. Why?

The system email settings are wrong or the message went to spam. Fix the email settings, then run `auth recovery test-email` again.

### How many recovery codes should I keep?

Make new codes when three or fewer are left. The dashboard warns you at that point.

## Related

- [Recover a lost server](/recover-a-lost-server)
- [Set up alerts](/set-up-alerts)
