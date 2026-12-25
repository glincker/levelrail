# Move to a new domain

Move every app from one domain to another in one step, for example from `old.com` to `new.io`. `app.old.com` becomes `app.new.io`. Old names are never removed.

## Before you start

- Point the new domain at this server, or connect a DNS provider so the records can be written for you.
- You need write and deploy rights on every app that moves. Writing a DNS record also needs the DNS right.

## Review and move

Dashboard: open **Domains**, choose **Move to a new domain**, enter both domains and review the plan.

CLI:

```sh
levelrail-cli domains move-all old.com new.io --dry-run
levelrail-cli domains move-all old.com new.io
```

Use `--apps web,api` to move only some apps.

The plan lists each old and new name, the DNS state, the protection settings that are copied, the variables that change (names only), the apps that restart and anything that keeps a host or app out. A name that an edge firewall rule or an access preset mentions is left out, because those rules do not follow a name, and so is an app in an environment that needs approval. If something changes after you review it, the start is refused and you review again.

For each name the move adds the new host with its protection already in place, waits for HTTPS, changes the variables, restarts the app, checks its health and then redirects the old name. Before a new name is used and before the old one redirects, the protection of both is compared again, and the name stops there if it differs. The old name keeps serving while any app still names it in a variable.

Agent tokens can read a plan but cannot start, resume or undo a move. The move acts with your sign-in, so it stops when that ends. Each step in an app is in the audit log.

## Follow, resume and undo

```sh
levelrail-cli domains move-all status
levelrail-cli domains move-all resume <id>
levelrail-cli domains move-all undo <id>
```

Every step is saved. A move stopped by a server restart shows as interrupted and can be resumed. Undo removes the redirects and the names the move added, and restores a variable only if it still holds the value the move wrote. A new name stays if the old one is gone, or until the app runs with its old values again. DNS records stay.

Old variable values are stored encrypted, so moving an app with variables needs a master key. They are dropped after the undo, when the app is deleted, or after the runtime setting `domain_moves.undo_window` (30 days). After that, change the variables back yourself.

## What you change yourself

- Callback addresses at login providers and webhooks at other services.
- Email addresses, mail domains and secrets.
- The dashboard and registry addresses, in the server settings.
- Static sites, parked and standalone domains, shared variables and environment or branch variables.
