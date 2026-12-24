---
title: "Existing containers and external apps"
description: "List the containers on this server that Levelrail does not manage, and show a stack as an external app without copying or restarting it."
sidebarTitle: "Existing Docker host"
og:url: "https://docs.levelrail.com/adopt-docker-host"
---

If you install Levelrail on a server that already runs containers, discovery shows what is there before you move anything. It only lists and inspects containers. It never stops, changes or runs a command in one. To see a stack next to your other apps, [keep it as an external app](#external-apps).

## Run it

In the dashboard, open **Migrate**, then **Adopt this host**. From the CLI:

```bash
levelrail-cli import adopt discover
levelrail-cli import adopt discover my-container
levelrail-cli import adopt discover --json
```

The API route is `GET /api/v1/migration/adopt/discovery`.

## Who can run it

Discovery reads the whole host, so it needs the root ability. Agent tokens are refused. It covers the Docker daemon of the control plane's own node, not remote nodes.

## What is returned

For each container: name, image, state, ports, volumes and bind mounts, networks, restart policy, and Compose project and service labels.

Environment variable values are never returned, only names. Names that look secret, judged by the name or the value, are marked. Commands and other label values are not returned either. Host paths of bind mounts and Compose files are shown.

Containers carrying Levelrail labels, from this instance or another one, are counted and left out.

## External apps

An external app is a Compose stack or a single container that another tool runs, for example a project in a NAS container manager. Claiming it shows the same containers in **Apps**, with status, logs, start, stop and restart. Nothing is copied, restarted or recreated, and a stopped stack can be claimed too.

In the dashboard, choose **Keep it as it is** under **Migrate**, **Adopt this host**, or **Claim as app** on a container. Either way the running container and its data are used as they are. From the CLI:

```bash
levelrail-cli external-apps claim blog
levelrail-cli external-apps list
levelrail-cli external-apps logs blog --container blog-web-1 --lines 100
levelrail-cli external-apps stop blog
levelrail-cli external-apps start blog
levelrail-cli external-apps restart blog --yes
levelrail-cli domains standalone add blog.example.com --target container:blog-web-1:80
levelrail-cli external-apps volumes blog
levelrail-cli external-apps backup blog --volume blog_data --target <target id>
levelrail-cli external-apps download blog --volume blog_data --backup <backup id> --out blog_data.tar.zst.age
levelrail-cli external-apps set-project blog --project <project id>
levelrail-cli external-apps release blog
```

`claim` takes a stack name or a container name. If the name fits more than one stack, the error lists the IDs to use instead, such as `compose:blog`.

- **The other tool stays in charge.** Levelrail never creates, recreates or removes these containers. Deploys and settings stay where they are today.
- **Cleanup leaves them alone.** Prune, app deletion and automatic repair skip the containers of an external app, running or stopped.
- **Recreating is fine.** A Compose stack is followed by its project name, so containers that the other tool recreates show up again. If none are left, the app is shown as gone.
- **Start, stop and restart cover the whole stack.** Databases start first and stop last. Start also runs one-time containers of the stack again. Restart only touches what is running. Stop and restart are refused for a container started with `--rm`, because stopping would delete it.
- **Domain and HTTPS.** **Add domain** on the app page proxies a domain to one of its ports, as a [standalone domain](/standalone-domains). The container is not changed. Releasing the app keeps the domain.
- **Backups.** Each named volume can be copied to a backup target and downloaded. The copy is taken while the app runs, so stop it first for a database. There is no schedule or one-click restore yet.
- **Levelrail never claims itself.** Its own stack is left out of the list and cannot be claimed or stopped here. If Levelrail runs in a container and cannot tell which one, it refuses every stack that has the Docker socket mounted.
- **Releasing or deleting it removes only the entry in Levelrail.** The containers keep running. Deleting its project keeps the external app.

External apps need the root ability and an instance admin. Agent tokens are refused. Logs are masked for values that look like secrets. The log length is set with `APP_EXTERNAL_APP_LOG_LINES` (default 200) and `APP_EXTERNAL_APP_LOG_MAX_LINES` (default 2000).

The API is under `/api/v1/external-apps`. A stack is claimed with `POST /api/v1/migration/adopt/in-place`.

## How containers are classified

| Kind | Meaning |
| --- | --- |
| Compose project | Containers sharing a Compose project label |
| Database | The image name matches a known database engine. This is a guess from the name only |
| App | A named image with at least one exposed or published port, and none of the signs below |
| Unknown | No port, an image without a name, a container removed on stop, or one that controls the host |

An unknown container gets no proposed resource, and the preview says why.

## What the preview tells you

- What would be created: apps, databases or a Compose app.
- What cannot be carried over: environment values, database and volume data, bind mounts, the Compose file, Docker socket access, privileged settings, devices, host networking and health checks.
- Risks: host ports that stay taken, shared volumes, moving image tags, stopped containers, missing restart policies and signs of another deploy tool.

The preview does not discover domains, TLS certificates or what a container depends on at run time. An empty list of risks does not mean a move is safe.

To bring a workload over today, create it yourself with [importing apps](/importing-apps), and see [moving on the same server](/migrate-same-server).
