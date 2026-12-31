---
title: "How to connect to a database from your laptop in Levelrail"
sidebarTitle: "Connect from your laptop"
description: "Open an encrypted tunnel from your computer to a Levelrail Postgres database with the CLI and connect with psql, without exposing the database to the internet."
---

After this guide `psql` on your laptop talks to a Levelrail Postgres database through a local port. The database stays private: nothing is published to the internet.

You need the CLI [installed](/install-the-cli), `psql` on your laptop, and an account with root access to the database. The tunnel works for databases that run on the control plane server.

## Steps

<Steps>
<Step title="Sign in">
```bash
levelrail-cli login --device --api-url https://console.example.com
```
</Step>
<Step title="Get a short-lived login">
```bash
levelrail-cli databases access temp main --preset read_only --minutes 60
```

The command prints a user name and a password. The password is shown once. Use `--preset read_write` if you must change rows. The login is removed when it expires. In the dashboard the same button is **Get temporary credentials** on the database's **Access** tab.
</Step>
<Step title="Open the tunnel">
```bash
levelrail-cli databases tunnel main --port 5433
```

It prints `tunnel to database "main" listening on 127.0.0.1:5433 (Ctrl+C to stop)`. Leave it running. Without `--port` the CLI picks a free port and prints it.
</Step>
<Step title="Connect from a second terminal">
```bash
psql -h 127.0.0.1 -p 5433 -U <user-from-step-2> -d postgres
```

Paste the password when `psql` asks. Point a desktop client at the same host, port, user and database.
</Step>
<Step title="Close it">
Press Ctrl+C in the tunnel terminal. To end the login before it expires, list it and revoke it:

```bash
levelrail-cli databases access list main
levelrail-cli databases access revoke main <id>
```
</Step>
</Steps>

## Frequently asked questions

### Can I skip typing the host and port?

`levelrail-cli databases connect main --user <user>` opens the same tunnel and prints a ready-made connection string. Add `--launch` to start `psql` for you.

### Do I need to make the database public?

No. The tunnel goes through the control plane with your own API credentials, and it is recorded in the audit log.

## Related

- [Database access and network](/database-access)
- [CLI reference](/cli-reference)
- [Back up a database](/how-to/back-up-a-database)
