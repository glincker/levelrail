---
title: "Run Levelrail on a Synology NAS"
description: "Join a Synology NAS as a Levelrail node, or run the full server on it, with a Container Manager Project and no privileged container."
"og:url": "https://docs.levelrail.com/synology"
---

This guide installs Levelrail on a Synology NAS with Container Manager, from the DSM web interface.

There are two ways to use a NAS:

- **As its own server**, with the dashboard and apps on the NAS. Start at [Install the server](#install-the-server).
- **As a node** of a control plane you already run elsewhere. See [Join the NAS as an agent only](#join-the-nas-as-an-agent-only).

Pick one. Two instances on one NAS would compete for containers and ports.

For a server with a working HTTPS name and no router changes, follow these in order:

1. [Install the server](#install-the-server).
2. [Sign in](#first-sign-in) on your own network.
3. [Get an HTTPS name through a tunnel](#https-through-a-tunnel).
4. [Check it](#check-it).

## What has been tested

| Status | What |
| --- | --- |
| Done on a real NAS | Creating the folder and the Container Manager Project in the DSM interface, pulling `levelrail/levelrail` from Docker Hub and starting the container |
| Not yet tested on a NAS | First sign-in, deploying apps, public traffic through the router or a tunnel, the DSM reverse proxy, joining an agent, updating, restoring a backup, uninstalling, building from source |

Treat the untested steps with care, and keep a copy of anything you cannot afford to lose.

## Before you start

- A Synology NAS with DSM 7 and **Container Manager** installed from Package Center. The published image supports `amd64` and `arm64`. Your model must be one that Synology offers Container Manager for.
- An administrator account on DSM.
- The NAS LAN address. This guide writes it as `NAS_LAN_IP`. Give the NAS a fixed address (a DHCP reservation in your router), because the dashboard binds to it.
- For a public HTTPS name: a domain whose DNS is on Cloudflare and a Cloudflare account (for the tunnel), or router port forwarding.

## Read these warnings first

<Warning>
**The Docker socket is root-level access.** Levelrail mounts `/var/run/docker.sock`. Whoever controls Levelrail can start any container on the NAS, including privileged ones that reach your files. Use a strong password and do not expose the dashboard to the internet over plain HTTP.
</Warning>

<Warning>
**Cleanup acts on the NAS's whole Docker engine.** Levelrail's [cleanup](/janitor) removes stopped containers, unused images without a tag, unused unnamed volumes and build cache. The CLI help for `system prune` says it removes every stopped container. The server code limits container removal to containers carrying its own instance label, but the image, volume and build cache steps are not limited that way and can remove leftovers from your other projects. Assume any stopped container can be removed, preview with `levelrail-cli janitor run --dry-run` (`system-prune` itself asks before it removes anything), and keep nothing important only in a stopped container or an unnamed volume.
</Warning>

<Warning>
**One drive means no redundancy.** A single-drive NAS, or a volume without RAID, loses everything when the drive fails. Even with RAID, keep [backups](#backups) somewhere else.
</Warning>

## Ports

DSM already uses 80, 443, 5000 and 5001 for its web interface and web services, so Levelrail must not take them. On a detected Synology, the server address card under **Domains** shows the ports Levelrail listens on and a button to set up a tunnel.

| Listener | Port in this guide | Setting |
| --- | --- | --- |
| Dashboard, plain HTTP | `NAS_LAN_IP:18081` | `APP_HTTP_ADDR` |
| App traffic, HTTP | `18080` | `APP_INGRESS_HTTP_ADDR` |
| App traffic, HTTPS | `18443` | `APP_INGRESS_HTTPS_ADDR` |
| Agent connections | `127.0.0.1:19443` | `APP_AGENT_ADDR` |

With a tunnel, nothing is opened or forwarded on your router: the connector only dials out. On the NAS it reaches the dashboard at `http://NAS_LAN_IP:18081` and your apps at `https://host.docker.internal:18443`. Port `18080` is needed only for plain HTTP visitors on your network or a router forward.

The usual agent port is 9443. OpenVPN Access Server often uses 9443 on a NAS, so this guide uses 19443.

The container uses **host networking**. This is required: from a bridge network the ingress cannot reach your apps, and they return a gateway error. Because of this there are no port mappings, and each listener is set with an environment variable.

## Install the server

### 1. Create the folder

1. Open **File Station**.
2. Open the `docker` shared folder.
3. Create a folder named `levelrail`.

The result is `/docker/levelrail` (on disk, usually `/volume1/docker/levelrail`).

### 2. Create the Project

1. Open **Container Manager**, then **Project**.
2. Choose **Create**.
3. **Project name**: `levelrail`.
4. **Path**: `/docker/levelrail`.
5. **Source**: **Create docker-compose.yml**.
6. Paste the file below and replace `NAS_LAN_IP` with your NAS address.

```yaml
name: levelrail

services:
  levelrail:
    image: levelrail/levelrail:latest
    restart: unless-stopped
    network_mode: host
    # DSM owns the Docker socket as root:root, and the image user is not root.
    group_add:
      - "0"
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - data:/var/lib/levelrail-data
    environment:
      APP_DATA_DIR: /var/lib/levelrail-data
      APP_HTTP_ADDR: NAS_LAN_IP:18081
      APP_INGRESS_HTTP_ADDR: ":18080"
      APP_INGRESS_HTTPS_ADDR: ":18443"
      APP_AGENT_ADDR: 127.0.0.1:19443
      # Optional: create the first admin without a setup token.
      # Remove both lines after your first sign-in.
      # APP_ADMIN_USERNAME: admin
      # APP_ADMIN_PASSWORD: "choose-a-long-password"
    # CPU shares, not a CPU limit: many DSM kernels reject CPU limits.
    cpu_shares: 1024

volumes:
  data:
```

7. Choose **Next**.
8. On the Web Station portal page, do not set up a portal. Skip it.
9. Keep **start the project once it is created** ticked and choose **Done**.

DSM downloads the image and starts the container. The Project shows as running when it is up.

For a fixed version instead of `latest`, use a tag such as `levelrail/levelrail:1.8.2`. See [Docker images and tags](/docker).

## First sign-in

From a computer on the same network, open `http://NAS_LAN_IP:18081`.

You need the first admin account. Use one of these.

### Preset admin (no terminal)

Uncomment the two `APP_ADMIN_` lines before you build the Project. Sign in with them, then remove both lines and build the Project again, so the password is not left in the file.

If the Project is already running and no account exists yet, you can still do this: open **Container Manager**, **Project**, select the project, open **YAML Configurations**, uncomment the two lines, save, and build the Project again.

### Setup link from the container log (no terminal)

Open **Container Manager**, **Container**, select the Levelrail container, open **Details**, then **Log**. Open the link after `open:` to fill in the setup token.

The container log holds this one-time link until the first admin exists, so anyone who can read the log, or any log collector that ships it, could claim the admin account before you sign up. Set `APP_SETUP_LINK_LOG: "false"` under `environment` to turn it off.

### Setup token over SSH

DSM has no terminal window, so you run the command from your computer.

1. In DSM, open **Control Panel**, **Terminal & SNMP**, tick **Enable SSH service** and choose **Apply**.
2. On your computer, open **Terminal** (Mac) or **PowerShell** (Windows).
3. Connect with your DSM administrator account, then type its password. Nothing shows while you type, which is normal.

   ```bash
   ssh YOUR_DSM_USER@NAS_LAN_IP
   ```

4. Print the token. `sudo` asks for the same password.

   ```bash
   sudo docker exec levelrail-levelrail-1 /app/levelrail setup-token
   ```

   If you see `command not found`, use `/usr/local/bin/docker` in place of `docker`. If the container name differs, `sudo docker ps` shows it.

5. Paste the code after `token:` into **Setup token** on the sign-in page, or open the link after `open:`.

<Note>
The dashboard is plain HTTP here, so the password crosses your network unencrypted. Use it only on a network you trust, and never forward port 18081 from your router.
</Note>

## HTTPS through a tunnel

A Cloudflare tunnel gives the dashboard and your apps HTTPS names with no open port and no router change. It also works behind carrier-grade NAT. These steps follow the product code and have **not been tested on a NAS**.

1. **Turn on two-factor sign-in** for your admin account. The next steps put the sign-in page on the internet, and applying them asks for an authenticator code.
2. **Allow the connector through the DSM firewall**, only if the firewall is on (**Control Panel**, **Security**, **Firewall**). Allow TCP ports 18081 and 18443 from the connector network. It takes its subnet from `APP_NETWORK_POOL`, by default inside `10.88.0.0/14`.
3. **Connect Cloudflare.** Open the Cloudflare hub in the dashboard and save an API token for the account that holds your domain. The hub lists any permission the token lacks.
4. **Name the dashboard.** Open **Domains**, find **Dashboard through Cloudflare** and choose **Set up tunnel**. Pick a subdomain, choose **Preview changes**, then **Apply**. Levelrail creates the tunnel, route and DNS record and starts the connector container. From your computer, the same step is:

   ```bash
   levelrail-cli cloudflare-tunnel dashboard panel.example.com --dry-run
   levelrail-cli cloudflare-tunnel dashboard panel.example.com --otp 123456
   ```

5. **Open `https://panel.example.com`.** Once Levelrail reaches itself there, it saves that address as the dashboard URL and **refuses sign-in over plain HTTP**, including `http://NAS_LAN_IP:18081`. Use the HTTPS name from then on, for the CLI too. If the check does not pass, the old address stays: run the step again.
6. **Publish an app.** Open the app, then **Domains**, and use **Publish through Cloudflare tunnel**, or run:

   ```bash
   levelrail-cli domains publish app.example.com --app myapp --dry-run
   levelrail-cli domains publish app.example.com --app myapp --otp 123456
   ```

If a name times out or returns 502, the status on **Settings**, **Cloudflare Tunnel** names what is blocked. To paste a tunnel token by hand instead of connecting an account, see [Cloudflare Tunnel](/cloudflare-tunnel).

## Other ways to reach it

### Router port forwarding

Apps answer on 18080 and 18443, and visitors expect 80 and 443. This needs changes on your router.

1. Forward external port 80 to `NAS_LAN_IP:18080`.
2. Forward external port 443 to `NAS_LAN_IP:18443`.
3. Point your domain's DNS record at your public address.

Forward both, so automatic certificates and HTTPS visitors work. After forwarding, set the public HTTPS port to `443` in the ingress settings, so plain HTTP visitors are redirected to HTTPS on port 443. Leave it empty if you open apps directly on 18443: redirects then keep port 18443. Some internet providers block ports 80 or 443, or put you behind carrier-grade NAT, and then forwarding cannot work.

### DSM reverse proxy (LAN only)

For HTTPS to the dashboard on your own network only, without a domain on Cloudflare. This route is untested.

1. Set `APP_HTTP_ADDR` to `127.0.0.1:18081` in the Project and build it again.
2. Open **Control Panel**, **Login Portal**, **Advanced**, **Reverse Proxy**.
3. Create a rule with an HTTPS source and the destination `http://localhost:18081`.

Do not forward the source port from your router. A dashboard on `127.0.0.1` cannot be reached by the tunnel connector, so do not combine this with the dashboard tunnel above.

## Check it

With the [CLI](/install-the-cli) on your computer, signed in to the server:

```bash
levelrail-cli doctor
```

Then deploy a small test app before you move anything real onto the NAS.

## Updating

Open **Settings > Updates** in the dashboard and choose the upgrade, or run `levelrail-cli upgrade --apply`. The server replaces its own container and keeps its settings, see [Docker upgrades](/upgrade-and-uninstall#upgrading). `levelrail-cli upgrade status` shows how the server runs and, when it cannot upgrade itself, why and the fix. It needs a release that has this feature on both sides. A server that still says "the control plane does not run as root on this host" is older than that, so recreate it once by hand:

1. Read the [release notes](/changelog) and take a [backup](#backups).
2. If you pinned a version, edit the image tag in the Project's compose file.
3. In **Container Manager**, open **Project**, select `levelrail` and stop it.
4. Open **Image** and download the new tag of `levelrail/levelrail` from the registry, or delete the old image so the build pulls it again.
5. Back in **Project**, choose **Build**.

The data volume is kept. Database migrations only go forward, so going back to an older image needs an older snapshot. See [Upgrade and uninstall](/upgrade-and-uninstall#rolling-back).

## Backups

The server data is in a Docker volume (`levelrail_data`). Backing up the `docker` shared folder does not include it. You need three things:

1. **The control plane database.** Snapshots are taken automatically, but on the same drive. Download one, or send them off the NAS:

```bash
levelrail-cli control-plane-backups create
levelrail-cli control-plane-backups list
levelrail-cli control-plane-backups download <name> --out backup.db
```

2. **The master key.** It is never part of a snapshot, and without it stored secrets cannot be read. Copy it over SSH, store it away from the backups, then delete the copy left on the NAS:

```bash
sudo docker cp levelrail-levelrail-1:/var/lib/levelrail-data/master.key ./master.key
```

3. **Your apps' data.** Set up [database and volume backups](/backups-and-storage) to a target outside this NAS.

See [Control plane backup](/control-plane-backup) and [Disaster recovery](/disaster-recovery).

## Uninstall

1. Delete your apps and databases in the dashboard first, so their containers are removed.
2. In **Container Manager**, open **Project**, stop `levelrail`, then delete it.
3. Delete the image under **Image**.
4. To erase all Levelrail data, run over SSH:

```bash
sudo docker volume rm levelrail_data
```

This deletes the database, certificates and the master key. It cannot be undone.

5. Delete the `docker/levelrail` folder in File Station, and remove your router forwards.

Containers and volumes that Levelrail created for apps you did not delete stay on the NAS. Remove them in Container Manager.

## Join the NAS as an agent only

Use this when your control plane runs elsewhere. The agent dials out, so the NAS needs no open port and no forwarding.

You need a control plane the NAS can reach on its agent port (9443 by default), with `APP_AGENT_ADVERTISE_HOST` set to that address before you create the token. See [Add a node anywhere](/add-node-anywhere). Then create a join token, which also prints the CA fingerprint:

```bash
levelrail-cli nodes join-token --name synology
```

Create a folder such as `/docker/levelrail-agent`, then create a Project named `levelrail-agent` the same way as above with this file:

```yaml
name: levelrail-agent

services:
  agent:
    image: levelrail/levelrail-agent:latest
    restart: unless-stopped
    network_mode: host
    environment:
      APP_CONTROL_PLANE_ADDR: CONTROL_PLANE_HOST:9443
      APP_JOIN_TOKEN: "paste-the-token"
      APP_CA_FINGERPRINT: "paste-the-fingerprint"
      APP_NODE_NAME: synology
      APP_AGENT_IDENTITY_FILE: /var/lib/levelrail-agent/identity.json
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - identity:/var/lib/levelrail-agent
    cpu_shares: 512
    mem_limit: 512m

volumes:
  identity:
```

When the node shows as connected under **Nodes** (or in `levelrail-cli nodes list`), remove the `APP_JOIN_TOKEN` line and build the Project again. The token works once. The node identity stays in the `identity` volume.

The agent has the same root-level access through the Docker socket, so join only a control plane you trust. To reach apps on the NAS through the control plane, see the experimental [agent ingress tunnel](/experimental-features). Agent self-update does not apply to a container: update it like the server.

If your NAS runs the control plane and other machines should join it, set `APP_AGENT_ADDR: NAS_LAN_IP:19443` and `APP_AGENT_ADVERTISE_HOST: NAS_LAN_IP` in the server Project, and point those agents at port 19443.

## NAS health monitoring

<Note>
**New in 2.0.** The 1.x releases do not have these commands.
</Note>

Levelrail reads disk, volume and temperature health from a Synology over SNMPv3, with authentication and privacy. Enable SNMPv3 in DSM under **Control Panel**, **Terminal & SNMP**, **SNMP**, then add the NAS:

```bash
levelrail-cli nas set NAS_LAN_IP --username <snmp-user>
levelrail-cli nas health NAS_LAN_IP
```

Pass the two SNMP passwords in the environment variables that `levelrail-cli nas set -h` names, so they stay out of your shell history.

Levelrail then polls each added NAS, every 5 minutes by default. When its health changes, and two readings in a row confirm it by default, Levelrail sends an alert to your enabled notification channels that are not limited to one project. `levelrail-cli nas history NAS_LAN_IP` lists the saved readings. The interval, the number of readings and the on or off switch are [runtime settings](/runtime-settings) whose keys start with `nas.health_`.

The NAS page also charts the hottest disk and the fullest volume over time, and counts the times the NAS was unreachable.

## Troubleshooting

| Problem | What to do |
| --- | --- |
| The build fails to pull the image | Check the NAS has internet access and DNS, then download `levelrail/levelrail` under **Container Manager**, **Registry**. |
| The log says a port is already in use | Something else holds it. Change that port in the compose file and in your router forward. Never use 80, 443, 5000 or 5001. |
| The log says it cannot assign the requested address | `NAS_LAN_IP` is wrong or the NAS address changed. Fix the address and build again. |
| The dashboard does not load soon after the first start | The first start sets up the database and can take many minutes on a busy drive. Check **Storage Manager** for running data scrubbing and pause it or wait. |
| The dashboard does not load | Check the Project is running, that you use `http://` and port 18081 (or your HTTPS name, once set), that you are on the same network, and that the DSM firewall allows the port. |
| Permission error on `docker.sock` | Check the group of `/var/run/docker.sock` over SSH and put its number in `group_add`. |
| Apps return a gateway error | Check the Project uses `network_mode: host`. |
| Certificates are not issued | Check DNS points at your public address and that 80 and 443 reach 18080 and 18443 from outside your network. |
| An app fails with a `NanoCPUs` error | The DSM kernel has no CPU quota support. Clear the app's CPU limit and keep the memory limit. |
| The agent logs `APP_JOIN_TOKEN is not set` | Its identity volume is empty. Create a new token. |
| The agent never connects | Check the control plane's agent port is reachable from your network, and that `APP_AGENT_ADVERTISE_HOST` matches the address the agent dials. |

Logs are in **Container Manager**, **Container**, **Details**, **Log**.

## FAQ

**Can I use port 80 and 443 directly?** No. DSM uses them. Use a tunnel, or forward them from your router to 18080 and 18443.

**Does it need a privileged container?** No. It runs without `privileged` and without extra capabilities. It does need the Docker socket, which is powerful on its own.

**Can I keep using my other Container Manager projects?** Yes, but read the [cleanup warning](#read-these-warnings-first).

**Does a reboot bring it back?** The compose file sets `restart: unless-stopped`, so Docker starts it again unless you stopped it.

**Should the NAS be a server or an agent?** If you already run Levelrail on another machine, use the agent: one dashboard, and less for the NAS to do.

**How much memory does it need?** It has not been measured on a NAS. See the [server requirements](/installing) and leave room for your apps.
