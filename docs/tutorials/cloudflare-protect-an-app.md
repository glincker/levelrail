---
title: "Put an app behind Cloudflare Tunnel and Access"
sidebarTitle: "Protect an app with Cloudflare"
description: Use the Cloudflare hub to publish an app through a tunnel, require a sign-in with Cloudflare Access, review the plan first, and roll the change back.
"og:url": "https://docs.levelrail.com/tutorials/cloudflare-protect-an-app"
---

By the end of this tutorial one app is reachable only through a Cloudflare Tunnel, and only the people you name can sign in to it. Levelrail makes a plan first, applies it in steps, and reverts on its own if you cannot reach the new hostname.

## Before you start

- A running Levelrail instance with the CLI logged in as a user who can change Cloudflare settings, and an authenticator code ready (applying is a critical change).
- An app already deployed, for example `blog`.
- A Cloudflare zone for the hostname, and Cloudflare Zero Trust set up with a team domain. Access cannot be used before that.
- A scoped Cloudflare API token (Global API Keys are refused) with these permission groups:
  - Zone: Zone: Read
  - Zone: DNS: Edit
  - Account: Cloudflare Tunnel: Edit
  - Account: Access: Apps and Policies: Edit

Create it at the token page that `levelrail-cli cloudflare scopes` links to, and save it to a file such as `./cf-token` (never paste it into a command line).

<Steps>
<Step title="Connect the token">

```bash
levelrail-cli cloudflare connect --token-file ./cf-token
levelrail-cli cloudflare scopes
```

`connect` stores the token encrypted and prints the feature matrix. `scopes` lists any feature that is missing a permission and where to add it. Tunnels, DNS and Access should all read enabled.

In the dashboard, open Hubs, then Cloudflare, and use the connect form there.

</Step>
<Step title="See how the app is exposed now">

```bash
levelrail-cli cloudflare protect status --app blog
```

The output shows the public ports, whether the app is behind a tunnel or Access, the TLS state, any findings, and a score from 0 to 100.

</Step>
<Step title="Make a plan">

```bash
levelrail-cli cloudflare protect plan \
  --app blog \
  --hostname blog.example.com \
  --zone example.com \
  --email you@example.com
```

You need at least one `--email`, `--email-domain` or `--idp` for the access rule. The flags can be repeated. Omit `--app` to protect the Levelrail dashboard itself.

The plan lists the steps (tunnel, DNS record, Access application and policy, a service token, verify, close ports) and marks critical ones. It changes nothing. Note the plan id.

</Step>
<Step title="Apply it">

```bash
levelrail-cli cloudflare protect apply --plan <PLAN_ID> --dry-run
levelrail-cli cloudflare protect apply --plan <PLAN_ID> --otp <AUTHENTICATOR_CODE>
```

The dry run shows the rollout without creating it. The real apply creates the tunnel, DNS and Access pieces. The rollout then waits in `pending_verify`: open `https://blog.example.com`, sign in through Access, and the rollout is confirmed. If nobody confirms before the revert time, Levelrail undoes the rollout.

</Step>
<Step title="Close the public ports (optional)">

```bash
levelrail-cli cloudflare protect close-ports --rollout <ROLLOUT_ID> --dry-run
levelrail-cli cloudflare protect close-ports --rollout <ROLLOUT_ID> --otp <AUTHENTICATOR_CODE>
```

When Levelrail cannot close a port itself, it prints `run on the host:` commands for you to run.

</Step>
</Steps>

## Verify

```bash
levelrail-cli cloudflare protect rollouts
levelrail-cli cloudflare protect status --app blog
```

The rollout state should be confirmed, `tunnel` and `access` should read true, and the score should be higher than before. In a private browser window, `https://blog.example.com` shows the Cloudflare sign-in page, and a person not on the list is refused.

## Undo

```bash
levelrail-cli cloudflare protect rollback
```

This undoes the active rollout, or add `--rollout <ROLLOUT_ID>`. It needs no authenticator code. If the public hostname is locked out, run it on the server against the local listener with `--api-url http://127.0.0.1:8080` and a root token.

Everything here also works as `levelrail-cli hub cloudflare protect ...`.

## Where to go next

- [Cloudflare Tunnel](/cloudflare-tunnel): the tunnel on its own.
- [Run behind Cloudflare](/behind-cloudflare): what the proxy does not hide.
