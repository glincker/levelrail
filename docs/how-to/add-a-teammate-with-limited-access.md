---
title: "How to add a teammate with limited access in Levelrail"
sidebarTitle: "Add a teammate"
description: "Choose a team role, invite a teammate by email, check what they can do and remove access later, with levelrail-cli."
---

After this guide a teammate can sign in with only the access you chose, and you know how to change or remove it.

You need an admin account and [`levelrail-cli`](/install-the-cli) signed in to your server.

## Pick the access level

A team invite takes one of three roles: `admin`, `developer` or `viewer`. List the team roles with their abilities before you choose.

```bash
levelrail-cli teams roles
```

For a teammate who only needs to read, use `viewer`. For someone who also deploys and changes apps, use `developer`. An invite cannot carry a custom ability list; see below to set one after they join.

## Invite the teammate

Find the team id, then invite them by email. The default team is `org_default`.

```bash
levelrail-cli teams list
levelrail-cli teams invites create org_default --role viewer --email teammate@example.com
levelrail-cli teams invites list org_default
```

The command prints a link once. If it also says `Not emailed`, send the link to the person yourself. Revoke an invite you no longer want with `levelrail-cli teams invites revoke org_default INVITE_ID`.

## Set custom abilities

To grant a specific list of abilities, wait until the teammate has joined, then replace their abilities. Get `USER_ID` from `users list`. The valid abilities are `read`, `read:sensitive`, `write`, `write:sensitive`, `deploy` and `root`.

```bash
levelrail-cli users list
levelrail-cli users set-abilities USER_ID --abilities read,deploy
```

You can also invite someone to the whole server with a custom role in the dashboard, under Settings, Users.

## Limit which environments they can reach

Access can also depend on environments. Read a user's grants, then replace them with the environments you allow.

```bash
levelrail-cli users grants get USER_ID
levelrail-cli users grants set USER_ID --environment ENVIRONMENT_ID
```

Replace `USER_ID` with the id from `users list`, and `ENVIRONMENT_ID` with the environment you allow. Repeat `--environment` for each one.

## Change or remove access later

Change a stored user's role or abilities without inviting them again.

```bash
levelrail-cli users set-abilities USER_ID --role viewer
levelrail-cli users role set USER_ID operator --expires 8h
```

`--expires` makes a temporary role lapse on its own. When the person leaves, use `levelrail-cli users offboard USER_ID --dry-run` first to see what they hold, then run it again with `--yes` to revoke it.

## Frequently asked questions

### What does each role allow?

Run `levelrail-cli teams roles` to see the abilities behind each team role before you invite someone. `users roles` lists the server presets used by `users set-abilities --role`.

### What if the teammate forgets their password?

An admin can make them choose a new one with `levelrail-cli users require-password-change USER_ID`. Use `users reset-2fa USER_ID` if they lost their two-factor device.
