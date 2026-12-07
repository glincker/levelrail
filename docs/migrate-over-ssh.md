---
title: "Migrate to Levelrail over SSH"
sidebarTitle: "Over SSH"
description: "Import apps, images and volumes from an old Docker host with only an SSH login. The importer only reads, and installs nothing there."
"og:url": "https://docs.levelrail.com/migrate-over-ssh"
---

The apps on your old Docker host are staged on Levelrail, using nothing but an SSH login.

<Note>
**Commands checked against v1.6.1 on 2026-12-06.** Read the plan before you apply it, and move one low-risk app first.
</Note>

<span id="address-not-allowed" /><span id="api" /><span id="connect" /><span id="hardening-the-old-host-optional" /><span id="host-key-mismatch" /><span id="how-do-i-connect-connect" /><span id="how-does-the-ssh-import-work-how-it-works" /><span id="how-it-works" /><span id="is-there-an-api-api" /><span id="login-refused" /><span id="moving-an-app-between-levelrail-instances" /><span id="no-socket-at-that-path" /><span id="permission-denied-on-the-socket" /><span id="should-i-harden-the-old-host-hardening-the-old-host-optional" /><span id="socket-forwarding-refused" /><span id="what-does-it-never-do-what-it-never-does" /><span id="what-does-it-read-on-the-old-host-what-it-reads" /><span id="what-it-never-does" /><span id="what-it-reads" />

## Before you start
- Levelrail is [installed](/installing) and `levelrail-cli auth login` works.
- You have an SSH key for a user that can use the old host's Docker socket (`docker` group or root). Make a key just for this move.
- For a private address, see [private networks](/migration-reference#reaching-a-source-on-a-private-network).

<Tabs>
<Tab title="Let your AI agent do it">

In the folder you will start the agent from, set the secrets yourself. Never paste them into the chat.
```bash
export APP_API_URL=https://levelrail.example.com
export APP_API_TOKEN=...             # Levelrail token with write:sensitive
levelrail-cli mcp add claude-code --mode read-only
levelrail-cli mcp verify claude-code
```
`mcp add` shows a diff and asks before it writes `.mcp.json`. `mcp verify` prints a fix for anything that fails. It needs [`levelrail-mcp`](/ai-assistant) on your `PATH`.

The MCP migration tools are read-only. Changes run through `levelrail-cli` in the agent's terminal, so keep command approval on. Paste this:
```text
Migrate the apps on root@old.example.com to Levelrail over SSH. The key is at ~/.ssh/old_key.
Follow https://docs.levelrail.com/migrate-over-ssh.
Read state with the Levelrail MCP tools (enable the migrate toolset). Make changes with levelrail-cli.
Any tokens are already in the environment. Never print them or ask me to paste them.
Start with --test-connection, ask me to confirm the host key fingerprint, then run --plan only.
Before every apply, data copy, volume copy, cutover or rollback, show the exact command and wait for my yes.
Do not stop or change anything on the old platform.
```

</Tab>
<Tab title="Dashboard">

1. Open **Migrate** (in Settings or the command palette) and choose your source. In the migration wizard choose **Connect over SSH**.
2. Enter the address, user and key. Press **Read host key**, compare the fingerprint and confirm it.
3. Press **Test connection**. It shows the counts it can read. Then press **Read inventory**.
4. Select apps, press **Stage apps**, move images, then press **Verify all**.
5. **Volumes**: copy over SSH. **Cutover**: use **Guided cutover** per app.

</Tab>
<Tab title="CLI">

### 1. Test the connection
```bash
levelrail-cli import apps --from docker-ssh --ssh root@old.example.com --ssh-key ~/.ssh/old_key --test-connection
```
With no `--fingerprint` it lists the host keys. Compare one on the old host with `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub`, then rerun with `--fingerprint SHA256:...`. You see container, volume and image counts.

### 2. Plan
```bash
levelrail-cli import apps --from docker-ssh --ssh root@old.example.com --ssh-key ~/.ssh/old_key \
  --fingerprint SHA256:... --plan
```
You see "Plan (nothing was created)" with a verdict per app.

### 3. Stage
```bash
levelrail-cli import apps --from docker-ssh --ssh root@old.example.com --ssh-key ~/.ssh/old_key \
  --fingerprint SHA256:... --apply
```
You see "Staged (stopped and not routed)" and a session id starting `appimp-`.

### 4. Move images and volumes
```bash
levelrail-cli import apps --session SESSION_ID --transfer-images
levelrail-cli import apps --session SESSION_ID --copy-volumes
```
Images are checked after loading and each volume reports file counts. Stopped containers and bind mounts need the [`rsync` commands](/migration-reference-hosts#images-and-volumes).

### 5. Verify
```bash
levelrail-cli import apps --session SESSION_ID --verify
```
Each app ends `verified` or `verify-failed`, and is stopped again.

### 6. Cut over
Add any domain the plan did not find with `levelrail-cli apps domains add`, copy [database data](/migration-reference#step-2-copy-database-data), pause the old app, run the volume copy once more, then switch DNS:
```bash
levelrail-cli apps start web
levelrail-cli migrate cutover
levelrail-cli migrate cutover --verify
```
It prints the record to set per domain, and the last command checks it after you change DNS.

</Tab>
</Tabs>

## Roll back
Point DNS back at the old host and start anything you stopped there. To remove what was staged:
```bash
levelrail-cli import apps --session SESSION_ID --rollback
```
<span id="how-do-i-move-an-app-between-levelrail-instances-moving-an-app-between-levelrail-instances" /><span id="how-do-images-and-volumes-move-images-and-volumes" /><span id="images-and-volumes" />

## What does not move
| Item | What to do |
| --- | --- |
| The old platform's stored settings, including domains kept only there | Add them to each app |
| Database contents | Copy them, see [data copy](/migration-reference#step-2-copy-database-data) |
| Stopped containers' volumes and bind mounts | Run the printed `rsync` commands |

<span id="what-do-i-do-when-the-connection-fails-failures-and-their-fixes" />

## When the connection fails {#failures-and-their-fixes}
| Message | Fix |
| --- | --- |
| Login refused | Check the key, passphrase and user |
| Host key mismatch | The server shows another key. Trust it only if you expected the change |
| Permission denied on the socket | Add the SSH user to the `docker` group and log in again |
| No socket at that path | Pass `--ssh-socket`. Rootless Docker uses `/run/user/UID/docker.sock` |
| Socket forwarding refused | Allow `AllowStreamLocalForwarding` for the user in `sshd` |
| Address not allowed | [Allow private networks](/migration-reference#reaching-a-source-on-a-private-network) |

## Reference
[What is read, key handling and API](/migration-reference-hosts), [Dokku](/migrate-from-dokku), [migration agent](/migration-agent).
