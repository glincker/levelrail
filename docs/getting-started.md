---
title: "Getting started"
icon: "/assets/icons/rocket-launch.svg"
sidebarTitle: "Quickstart: first app"
description: Install Levelrail on a Linux server with one command, open the dashboard, deploy a template and a Git app, then add a domain with HTTPS.
"og:image": "https://docs.levelrail.com/public/og/getting-started.png"
"twitter:image": "https://docs.levelrail.com/public/og/getting-started.png"
"og:url": "https://docs.levelrail.com/getting-started"
---

Go from an empty Linux server to a running app with HTTPS. You install Levelrail, open the dashboard, deploy an app, then add your domain.

## Before you start

- **Server:** Linux with systemd and root access, `amd64` or `arm64`. 1 vCPU and 1 GB RAM boots it, 2 vCPU and 2 GB gives you more room.
- **Ports:** 80 and 443 free and reachable from the internet. Keep 8080 closed to the internet.
- **Domain:** optional. You can start with an automatic `sslip.io` test address.

Need a server? See [What you need](/what-you-need) or [Install on a cloud VM](/install-on-cloud). If a proxy already uses 80 and 443, follow [Server already runs a proxy](/install-scenarios#server-already-runs-a-proxy). Every other route is in [Installing](/installing).

## 1. Install

<Steps>
<Step title="Run the installer on your server">
```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -
sudo sh install.sh
```

Success looks like `Levelrail vX.Y.Z installed and running.` and a setup link. The installer adds Docker if it is missing.
</Step>
<Step title="Save the master key">
Copy `/var/lib/levelrail-data/master.key` somewhere safe, away from this server.

<Warning>
Every stored secret is encrypted with this key. If you lose it, those secrets cannot be recovered.
</Warning>
</Step>
</Steps>

## 2. Open the dashboard

From your own computer, open a tunnel to the server:

```bash
ssh -L 8080:127.0.0.1:8080 <user>@<server-ip>
```

Keep it running and open `http://127.0.0.1:8080/login#setup=<token>`, using the token from the installer output. Choose your admin password. If the installer printed a port other than 8080, use that port in both places.

Success looks like the setup wizard opening, signed in as you.

### Setup wizard

Pick what you want to do: deploy your code, run a ready app, bring what already runs, or look around. The wizard guides you from there. You can skip the address, app and optional steps and return to them later.

<Accordion title="If the setup link does not work">

Print a new setup token on the server. The installer does not print the token when its output is not a terminal (for example in cloud-init), so this is also the way to get it then:

```bash
sudo APP_DATA_DIR=/var/lib/levelrail-data levelrail setup-token
```

Enter the token on the sign-in page. To create the first admin from a terminal instead, set `APP_SETUP_TOKEN` to it, set `APP_ADMIN_PASSWORD` (or answer the prompt), then run `levelrail-cli setup admin --api-url http://127.0.0.1:8080`. It is refused once an admin exists.

The dashboard port is in the systemd unit: `systemctl cat levelrail | grep APP_HTTP_ADDR`.

</Accordion>

## 3. Deploy a one-click template

<Tabs>
<Tab title="Dashboard">
Open **Apps**, **New app**, **Browse templates**. Pick a card, review it and deploy.
</Tab>
<Tab title="Terminal">
Run on the server:

```bash
levelrail-cli templates deploy gatus --name my-status-page
levelrail-cli apps status my-status-page
levelrail-cli open my-status-page
```
</Tab>
</Tabs>

Success looks like a healthy app. `open` shows its address. Browse everything in the [template catalog](/template-catalog).

## 4. Deploy from Git

<Tabs>
<Tab title="Dashboard">
Choose **New app** and paste a repository URL. Review the plan, confirm it, and watch the build log live.
</Tab>
<Tab title="Terminal">
Preview the plan, then deploy it:

```bash
levelrail-cli import https://github.com/your-org/your-app
levelrail-cli import https://github.com/your-org/your-app --deploy
```
</Tab>
</Tabs>

For private repositories and deploy on push, connect your [Git provider](/git-integrations).

### Other routes

<Tabs>
<Tab title="Built image">
Set `--port` to the port your container listens on:

```bash
levelrail-cli apps create --name web --image ghcr.io/your-org/web:1.0 --port 8080
```
</Tab>
<Tab title="Config file">
Run `levelrail-cli init` to write an `app.yaml` for your project, or start from this one:

```yaml
version: 1
services:
  web:
    build:
      type: dockerfile
    port: 8080
    domains:
      - app.example.com
    health:
      readiness: { path: /healthz, interval: 5s, timeout: 2s }
```

Check it locally with no server call, then create the app:

```bash
levelrail-cli apps validate --file app.yaml
levelrail-cli apps create --file app.yaml --repo https://github.com/your-org/your-app --image-repo ghcr.io/your-org/your-app
```

See every field in the [app spec reference](/app-spec-reference).
</Tab>
<Tab title="From your computer">
Run `levelrail-cli deploy` in your project folder. No git remote needed. See [Deploy from your computer](/deploy-from-cli).
</Tab>
</Tabs>

### Check that it is running

Replace `web` with your app name:

```bash
levelrail-cli apps status web
levelrail-cli apps logs web --follow
levelrail-cli open web
```

If it does not come up, `levelrail-cli apps diagnose web` explains why. See [Deploy failures](/deploy-failures) for fixes.

### Roll back

Return to the previous successful deploy:

```bash
levelrail-cli rollback web
```

## 5. Add a domain with HTTPS

<Steps>
<Step title="Turn on HTTPS">
Press **Enable HTTPS** on the Domains page, or run:

```bash
levelrail-cli settings ingress https enable --wait 2m
```

Your dashboard gets an `sslip.io` test address with a certificate. Use your own domain for production.

<Warning>
After this, sign in with the https address. Signing in over plain HTTP stops working.
</Warning>
</Step>
<Step title="Point your domain at the server">
At your DNS provider, create an `A` record with the server's public IP.
</Step>
<Step title="Attach it to your app">
```bash
levelrail-cli apps domains add web app.example.com --wait
```

The command exits when the domain is live. Open `https://app.example.com` to see your app. If it is not live yet, the [Go live checklist](/go-live) shows what is left.
</Step>
</Steps>

## Troubleshooting the first run

Find the message you see.

<Accordion title="First-run messages and fixes">

| You see | What to do |
| --- | --- |
| `<N> preflight check(s) failed. Fix them, or re-run with --force to continue anyway.` | Read the rows marked `FAIL` above that message and fix them. `--force` continues anyway. |
| Port row: `already in use by ... Automatic TLS needs 80/443. Re-run with --coexist to run behind it, or set LEVELRAIL_HTTP_PORT/LEVELRAIL_HTTPS_PORT to pick other ports (accepting that automatic ACME certs won't work)` | Stop the other service, or use coexist mode. See [Server already runs a proxy](/install-scenarios#server-already-runs-a-proxy). |
| `port 8080 ... taken, using <port> instead` | Not an error. Use the printed port in the dashboard link and the SSH tunnel. |
| `systemd is required as the init system (OpenRC and Alpine are not supported)` | Use a systemd distribution such as Ubuntu or Debian. |
| `--runtime existing found no working Docker or Podman. Start one, or use --runtime docker to install Docker` | Start Docker with `sudo systemctl start docker`, check `sudo docker ps`, then run the installer again. |
| `<X> GB free on <dir>, need <Y> GB` | Free disk space or use a larger server. |
| `ufw is active and does not allow port(s) ...` | Run the command the row prints, for example `sudo ufw allow 80/tcp && sudo ufw allow 443/tcp`. |
| `port(s) ... did not answer on <ip>. Apps and TLS certificates need 80 and 443 open.` | Open 80 and 443 in the cloud firewall, see [Cloud firewall rules](/cloud-firewall-rules). |
| `<domain> does not resolve: create an A record pointing at this server's public IPv4 address` | Create the record, then check it with `dig +short <domain>` from your own machine. |
| `control plane did not become healthy within 60s` | Run `systemctl status levelrail` and `journalctl -u levelrail -n 100 --no-pager`. A port already in use is the usual cause. |
| `could not list releases from GitHub. Set LEVELRAIL_VERSION=vX.Y.Z to pin one.` | The server cannot reach GitHub. Check outbound HTTPS, or pin a release. |
| `checksum mismatch for ...` | Run the installer again. Do not set `LEVELRAIL_SKIP_CHECKSUM=1` to get past it. |
| `plan import: ... connection refused` or `start device login: ... connection refused` | The CLI points at an address where the control plane is not listening. Run `systemctl start levelrail`, or pass `--api-url http://127.0.0.1:<dashboard port>` (or set `APP_API_URL`). |
| HTTPS fails on the first try | Fix the cause, then run `levelrail-cli settings ingress https status` to re-check, or click **Re-check** in the dashboard. |

</Accordion>

More: [Troubleshooting](/troubleshooting), [Installing: Troubleshooting](/installing#troubleshooting) and the [FAQ](/faq).

## Use the CLI from your laptop

Install it:

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install-cli.sh$' checksums.txt | sha256sum -c -  # macOS: shasum -a 256 -c -
sh install-cli.sh
```

On the dashboard home, find **Connect your CLI**, press **Show my command**, and paste the line into your terminal. It looks like this:

```bash
levelrail-cli login --api-url https://console.example.com --code ABCD-EF23
```

Success looks like `logged in as "you@example.com"`. The code works once and expires in minutes. Add `--profile NAME` to manage a second server. More in [Install the CLI](/install-the-cli).

<Accordion title="Signing in with a password, approvals and CI tokens">

If you sign in with your password instead (`levelrail-cli login --api-url https://console.example.com`), a new device needs approval from a browser where you are signed in. The CLI tells you exactly where:

```text
This sign-in comes from a new device, so it needs your approval.

  1. Open https://console.example.com/approve-sign-in?request=la_Kx3pQ
     in the browser where you are signed in to the dashboard.
  2. Type this number when asked: 42

Or run "levelrail-cli auth approve la_Kx3pQ --match 42" with a token that holds signin:approve, or with your root device login.
Faster: open the dashboard, select "Connect CLI" in the header, copy the command and run it (levelrail-cli login --api-url <url> --code XXXX-XXXX).
Waiting up to 3m0s. Press Ctrl+C to cancel.
```

On a desktop terminal the CLI opens that page for you (`--open`, or `--open=false` to turn it off). Over SSH and in scripts it does not. In a script it stops at once with the same instructions on one line, unless you pass `--wait`. Change the wait with `--approval-timeout` or `APP_LOGIN_APPROVAL_TIMEOUT`. `login --device` still works when you prefer to start from the CLI and approve in the dashboard. For CI, create an API token under **Settings, API tokens** and set it as `APP_API_TOKEN`.

</Accordion>

## Finish setting up for real use

Start with your [first backup](/backups#first-backup-in-5-minutes). Then follow the **Get started** checklist in the dashboard, or from a terminal:

```bash
levelrail-cli setup status
levelrail-cli setup next
```

<Accordion title="Every checklist step and when it counts as done">

| Step | Done when | Optional |
| --- | --- | --- |
| Secure the admin account | Two-factor authentication or a passkey is set up | no |
| Set the public dashboard address | The dashboard URL is an `https://` address | no |
| Connect a Git provider | GitHub, GitLab, Bitbucket, or Gitea is connected | yes |
| Deploy your first app | At least one app exists | no |
| Put the app on your domain | A domain is attached to an app | no |
| Connect a DNS provider or proxy | Cloudflare or Route 53 is connected, or you run behind a proxy | yes |
| Get a valid TLS certificate | Every domain has a healthy certificate (not needed behind a proxy that ends TLS) | no |
| Add a backup target | A backup target exists | no |
| Take the first backup | A control plane backup exists | no |
| Verify a restore | A backup has passed verification | no |
| Add a notification channel and alert rule | A channel exists and an alert rule is set | no |
| Invite a teammate | A second user or a pending invite exists | yes |
| Choose an upgrade policy | Automatic upgrades are enabled | yes |

</Accordion>

## Next steps

- [Back up your control plane](/backups#first-backup-in-5-minutes)
- [Add a database](/managing-databases)
- [Get alerts](/observability)
- [Add a second server](/multi-node-quickstart)
- [CLI reference](/cli-reference)
