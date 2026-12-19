---
title: "Install on an internal network"
sidebarTitle: "Internal network install"
description: "Run Levelrail on hosts with no public internet access: internal DNS, your own root CA, a registry mirror, git servers on your LAN, and what works today for Kubernetes."
"og:url": "https://docs.levelrail.com/internal-network-install"
---

This page puts the pieces together for a network where the servers cannot reach the internet. Each step links to the page that holds the detail.

## 1. What you need

- Docker on each host. The control plane and every node need it.
- Internal DNS names for the dashboard and for each app you publish, for example `levelrail.corp.example.internal` and `*.apps.corp.example.internal`.
- Your root CA certificate (PEM) and, if you use one, a wildcard certificate signed by it.
- An internal registry mirror for base images, such as `registry.corp.example.internal:5000`. Pulls from Docker Hub will fail without it.

## 2. Create and carry the offline bundle

Build the bundle on a connected machine and carry it over a channel you trust. Full steps, the bundle sha256 and the signature checks are in [Offline install](/offline-install#create-the-bundle). Do not repeat that process here: follow the page.

## 3. Install and turn off outbound calls

Install from the bundle:

```bash
APP_PUBLIC_HOST=levelrail.corp.example.internal sh install.sh --bundle file.tar --bundle-sha256 HEX
```

Passing `--bundle` marks the host offline. The installer then writes a systemd drop-in that holds these settings, and upgrades read it back:

```ini
Environment=APP_DB_CATALOG_REMOTE=off
Environment=APP_ANNOUNCEMENTS=off
Environment=APP_PUBLIC_IP_DETECT=off
Environment=APP_UPDATE_CHECK_INTERVAL=8760h
```

Announcements and public IP detection are off, so the server does not call outside services for them. The update checker runs once a year by default. Set `LEVELRAIL_OFFLINE_UPDATE_CHECK_INTERVAL` before install to change it. The drop-in is `/etc/systemd/system/levelrail.service.d/10-install.conf`. Edit it there, then run `systemctl daemon-reload && systemctl restart levelrail`.

## 4. Name the dashboard in your DNS and leave ACME off

Point the dashboard name and your app names at the server in your internal DNS. Levelrail does not need public DNS for them.

Do not press **Enable HTTPS** for these names. That card turns on real ACME issuance for every host, and Let's Encrypt cannot validate a name that only resolves inside your network. Until you upload a certificate, Levelrail serves internal names with its own internal issuer.

## 5. Upload your certificate

Upload a wildcard or internal CA certificate once, and it serves the dashboard and every app it covers. Upload steps, the offline OpenSSL example and the coverage check are in [Your own certificates](/domain-certificates#your-own-certificates-wildcard-internal-ca).

## 6. Trust your root CA, on the server and agents

Add your root CA under **Domains, Trusted CAs** or with `levelrail-cli certs trust add`. The server and connected agents then trust it for:

- HTTPS git clones and the Gitea and GitLab API
- deploy preflight and health checks
- monitors
- ko and buildah builds

The steps and the two runtime settings that push the trust store are in [Trust your own root CA](/domain-certificates#trust-your-own-root-ca).

Trust is not the same as the Docker daemon. The daemon reads only its own store, so it needs step 7.

## 7. Docker registry trust on every node

Each node that pulls from your private registry needs the CA copied to the registry name exactly as the image reference writes it:

```bash
sudo mkdir -p /etc/docker/certs.d/registry.corp.example.internal:5000
sudo cp root-ca.pem /etc/docker/certs.d/registry.corp.example.internal:5000/ca.crt
```

Repeat this on every node, including nodes you add later. See [Private Docker registries](/domain-certificates#private-docker-registries).

## 8. Connect Gitea or GitLab

Connect a self-hosted instance with its address:

```bash
levelrail-cli git-providers add gitlab --instance-url https://git.corp.example.internal --client-id ID --client-secret SECRET
```

Gitea works the same way with `gitea`. Token connections are in [Connect with a token instead](/git-integrations#connect-with-a-token-instead), and `--instance-url` is described there too.

A git server on a private address also needs the private network opt-in on the control plane:

```bash
APP_GIT_ALLOW_PRIVATE_NETWORKS=1
```

Set it in the drop-in and restart Levelrail. The value is read at startup, so a restart is required. It lets git fetches reach private hosts and does not relax the notification guard.

SSH is the alternative. Use an SSH repository URL and a per-app deploy key, with no token on the server. See [SSH deploy key for private repositories](/git-integrations#ssh-deploy-key-for-private-repositories). The control plane never uses its own ssh-agent or `known_hosts` for this.

## 9. Webhooks from your git server

Push-triggered deploys need the git server to call the dashboard. Two things must be true:

- Your git server must trust the dashboard certificate. Add your root CA to the git server's trust store, or the webhook fails with a TLS error on its side.
- Your git server must be allowed to call a private address. Many self-hosted servers block webhooks to internal hosts by default. Turn that allowance on in the git server's own settings.

On the Levelrail side, the webhook target is built from the primary domain or dashboard URL. If that address is private, Levelrail flags it. To allow it on purpose, set `APP_GIT_WEBHOOK_ALLOW_PRIVATE=true` on the control plane. This widens what the server may call, so leave it off unless the receiver is internal.

## 10. Add more nodes

For each new server:

1. Set `APP_AGENT_ADVERTISE_HOST` on the control plane to an address the new server can reach. The agent dials it and its certificate covers only that host. Leaving the loopback default works only on one machine. See [Add a node anywhere](/add-node-anywhere).
2. Mirror the agent image into your registry with `levelrail-cli bundle push file.tar --to registry.corp.example.internal`, and set `registry.mirror_prefix` in runtime settings so nodes pull from the mirror.
3. Copy the CA to `/etc/docker/certs.d/<host:port>/ca.crt` on the new node (step 7).
4. If the node uses an HTTP proxy, add the control plane address to `NO_PROXY` on that node so agent traffic to the control plane skips the proxy. `levelrail-cli doctor` flags this case.

## 11. Kubernetes, what connects today (experimental)

Kubernetes clusters are experimental. The runtime setting `k8s.clusters_enabled` is on by default. Connect an existing cluster with a kubeconfig that holds a token or an embedded client certificate, or with a server and a token file:

```bash
levelrail-cli clusters connect prod --kubeconfig ./kubeconfig.yaml --context prod-admin
levelrail-cli clusters connect prod --server https://10.0.0.10:6443 --token-file ./sa.token --ca-file ./ca.pem
```

A cluster whose API address is private needs `--local`. Details are in [Kubernetes clusters](/kubernetes-clusters#can-i-connect-a-local-or-private-cluster).

What works today: deploy a public image to the cluster, read status and logs, list rollout history, undo a rollout, and remove the app. `levelrail-cli import k8s` only converts YAML into Levelrail apps and does not talk to a cluster.

Not supported yet:

- kubeconfig `exec` or `auth-provider` plugins, and files the kubeconfig points to
- `proxy-url`
- skipped TLS verification
- building from git straight to the cluster (deploy an image you built elsewhere)

## 12. Limits today

- **Dockerfile and Railpack builds run inside Docker.** They do not get your CA or your proxy settings. Use a mirror that serves a publicly trusted certificate, or bake the CA into the base image.
- **Air-gapped source builds need base images in your mirror.** Every `FROM` line must resolve there.
- **Outbound proxy support is partial.** Some outbound calls honour the proxy settings and some do not. Check each feature you use in a test first.

## 13. Troubleshooting

| Symptom | Cause and fix |
| --- | --- |
| `x509: certificate signed by unknown authority` on a git clone or API call | Add the root CA under Trusted CAs (step 6). |
| `x509` on an image pull | Copy the CA to `/etc/docker/certs.d/<host:port>/ca.crt` on that node (step 7). |
| A webhook fails with a certificate error | The git server does not trust the dashboard certificate. Fix it on the git server side (step 9). |
| A webhook is refused as a private address | Allow private webhook targets on the git server, and on Levelrail only if needed (step 9). |
| ACME errors for internal names | Leave ACME off (step 4), or cover the names with your own certificate (step 5). |

Run `levelrail-cli doctor` after each change to see what it still flags.
