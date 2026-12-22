---
title: "Run the agent on a Synology NAS"
description: "Join a Synology NAS to your Levelrail control plane as a node with a Container Manager Project: outbound only, no privileged container, no inbound ports."
"og:url": "https://docs.levelrail.com/synology"
---

The node agent runs on a Synology NAS as a Container Manager Project and joins a control plane you already run. It dials out, so the NAS needs no open inbound port and no port forwarding.

## Before you start

- A NAS with Container Manager (amd64, DSM 7).
- A control plane the NAS can reach on TCP 9443, with `APP_AGENT_ADVERTISE_HOST` set to that address before you create the join token. See [Add a node anywhere](/add-node-anywhere).
- A join token and CA fingerprint:

```bash
levelrail-cli nodes join-token --name synology
```

## 1. Get the image onto the NAS

To use a released version, skip this step and set `LEVELRAIL_AGENT_IMAGE=ghcr.io/glincker/levelrail-agent:latest` and `LEVELRAIL_AGENT_PULL_POLICY=missing` in a `.env` file next to `compose.yaml`.

To run your own build without publishing it, run this in a checkout on a machine with Docker:

```bash
deploy/synology/build-image.sh levelrail-agent-nas.tar
```

It builds the current commit for `linux/amd64` as `levelrail-agent:nas`. Copy the tar to the NAS, then in Container Manager open **Image**, choose **Action**, **Import**, **Add from file**, and pick it.

## 2. Create the Project

1. In File Station, create a folder such as `/volume1/docker/levelrail-agent`.
2. Upload [`compose.yaml`](https://github.com/glincker/levelrail/blob/main/deploy/synology/compose.yaml) into it.
3. Upload [`agent.env.example`](https://github.com/glincker/levelrail/blob/main/deploy/synology/agent.env.example) as `agent.env` and fill in the address, token and fingerprint.
4. In Container Manager open **Project**, choose **Create**, select that folder and use the existing `compose.yaml`. Skip the web portal step.

The node appears as connected under **Nodes**, or check with:

```bash
levelrail-cli nodes list
```

## 3. Remove the token

The token works once. After the node connects, clear `APP_JOIN_TOKEN` in `agent.env` and rebuild the Project. The node identity is kept in the `identity` volume, so restarts and image updates do not need a new token. Deleting that volume means enrolling again.

## What the Project does and does not do

- Runs without `privileged`, without extra capabilities and without a TUN device.
- Mounts the Docker socket, which gives the agent full control of Docker on the NAS. Join only a control plane you trust with that.
- Mounts `/etc.defaults/VERSION` read only, to report the DSM version.
- Uses CPU shares instead of a CPU limit, because many DSM kernels reject CPU limits.
- Binds nothing on ports 80, 443, 5000 or 5001, which DSM uses.

## Public traffic

The [node mesh](/node-mesh) is off by default. To reach an app on the NAS through the control plane without it, enable the experimental [agent ingress tunnel](/experimental-features) with `APP_EXPERIMENTAL=agent-ingress-tunnel` on both the control plane and the agent (`agent.env`).

## Update

Import the new tar (or pull the new tag), then stop the Project and build it again. Agent self-update does not apply to a container.

## Troubleshooting

| Problem | What to do |
| --- | --- |
| The container restarts and logs `APP_JOIN_TOKEN is not set` | The identity volume is empty. Create a new token. |
| The node never connects | From another machine on the same network, check that TCP 9443 on the control plane is reachable, and that `APP_AGENT_ADVERTISE_HOST` matches the address in `agent.env`. |
| An app fails to start with a `NanoCPUs` error | The DSM kernel has no CPU quota support. Clear the app's CPU limit and keep the memory limit. |
| Docker reports the image is missing | Import the tar first, or set the image and pull policy as in step 1. |
