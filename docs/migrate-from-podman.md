---
title: "Migrate from Podman Quadlet or Docker Swarm"
description: "Import Podman Quadlet units and Docker Swarm stack files offline into reviewable Levelrail documents, with secret names listed and no secret values read."
---

Both imports are offline. They read the file, print reviewable Levelrail documents and
write nothing unless you pass `--write DIR`. Secret values are never read: every
environment name becomes a secret name listed in `SECRETS.md`.

## Podman Quadlet and systemd units

```sh
levelrail-cli import quadlet ~/.config/containers/systemd/ --write ./stack
levelrail-cli import quadlet web.container
```

A `.container` file maps `Image`, `ContainerName`, `PublishPort` (the container side),
`Environment`, `Secret`, `Exec`, `HealthCmd` and `Memory`. A `.service` unit is read
through its `ExecStart` when it runs `podman run` or `docker run`. Volumes, networks,
capabilities and pods have no App field and are listed as notes. A unit whose image is a
`.build` or `.image` reference is skipped with a note.

## Docker Swarm stack files

```sh
levelrail-cli import swarm stack.yml
```

Image, the first published port, `deploy.replicas`, memory and cpu limits map. Placement
constraints, `update_config`, `rollback_config`, `restart_policy`, global mode, secrets and
configs are Swarm only and appear in the migration notes so you can review each one.
