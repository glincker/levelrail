---
title: "Microservices as one project"
description: "A project that holds several apps and databases behaves as one unit: one service graph, one ordered deploy, one ordered rollback and one health view."
---

A project that holds several apps and databases behaves as one unit: one service graph, one ordered deploy, one ordered rollback and one health view.

## Service graph

`GET /api/v1/projects/{id}/services` returns every app and database in the project with its health, replicas and internal DNS names. Edges come from two sources:

- `start_after`: the app's declared start order (see [stacks](stacks.md)).
- `env`: a `*_URL`, `*_HOST` or `*_ADDR` value that points at another service of the project by name.

The CLI prints the same data with `levelrail-cli projects services <id>`. For the diagram form see [service topology graph](service-topology-graph.md).

## Discovery names

Every service answers on its own name inside the mesh, plus any extra internal names set on the app. See [mesh DNS](mesh-dns.md). Point `*_URL` values at those names so the graph picks the edge up.

## Shared env and network policy

Shared env set on the project is inherited by every app (see the shared env docs). Which services may talk to each other is controlled by [private networks](private-networks.md) and their security group rules.

## Ordered deploy and rollback

`POST /api/v1/projects/{id}/deploy` and `POST /api/v1/projects/{id}/rollback` walk the start-after graph.

- Without `apply`, the call returns the ordered plan and changes nothing. A cycle returns 409 with the path.
- With `{"apply": true}` each app is deployed in order and the next service starts only after the previous one is healthy.
- The first failure stops the run. A failed deploy rolls back the services it already moved, newest first. A rollback walks the order backwards, so dependents move before what they use.
- Databases are only waited on, never deployed.
- Each step goes through the app's own deploy and rollback handlers, so freezes, approvals and gates still apply. The run needs deploy access to every app in the plan and is audited as `project.deploy` or `project.rollback`.

```
levelrail-cli projects deploy <id>            # print the plan
levelrail-cli projects deploy <id> --apply    # run it
levelrail-cli projects rollback <id> --apply
```

How long to wait for a service is a runtime setting: `projects.deploy.health_timeout_seconds` (default 120, seeded from `APP_PROJECT_DEPLOY_HEALTH_TIMEOUT_SECONDS`) and `projects.deploy.health_poll_seconds`. Change them in Settings without a restart.

## Stack templates

Starter stacks create a whole set of services at once, see [stacks](stacks.md). After creating one, the project page shows the Services panel with the plan for a first ordered deploy.
