---
title: "Concepts"
description: "The words Levelrail uses, in one screen: control plane, node, app, deploy, template, domain, secret, environment and project, with how they fit together."
"og:url": "https://docs.levelrail.com/concepts"
---

Levelrail has a small vocabulary. Read this page once and the rest of the docs use the same words.

## In a nutshell

One **control plane** runs on your server. It manages one or more **nodes**. Each node runs **apps** as Docker containers. You create an app from a Git repository, an image or a **template**, and every change to it is a **deploy** that can be rolled back. A **domain** points traffic at an app, and **secrets** hold the values the app needs.

```mermaid
graph TD
  CP["Control plane (one Go binary)"] -->|manages| N["Node (this server or a remote one)"]
  N -->|runs| A["App (container)"]
  A -->|created from| S["Git repo, image or template"]
  A -->|reached by| D["Domain + HTTPS"]
  A -->|reads| K["Env vars and secrets"]
  A -->|each change is| P["Deploy (can roll back)"]
```

## The words

| Term | What it means |
| --- | --- |
| Control plane | The Levelrail process: dashboard, API, CLI backend, ingress and the engine that keeps containers matching what you asked for. See [Architecture](/architecture). |
| Node | A server Levelrail runs apps on. The first node is the control plane host. You can add more, see [Multi-node quickstart](/multi-node-quickstart). |
| App | A running service with its own container, logs, metrics, domains and settings. |
| Deploy | One build and release of an app. It starts the new version, waits for the health check, then switches traffic. See [Deploying apps](/deploying-apps). |
| Rollback | Going back to an earlier deploy. See [Rollback](/rollback). |
| Template | A ready-made app or stack from the catalog, such as a database or a tool. See [Templates](/templates). |
| Database | A managed database next to your apps, with backups. See [Managed databases](/managed-databases). |
| Domain | A hostname attached to an app. Levelrail gets and renews the certificate. See [Domains and ingress](/domains-and-ingress). |
| Environment variable and secret | Values passed to an app. Secrets are stored encrypted with `master.key`. See [Environment and secrets](/environment-and-secrets). |
| Environment | A label such as development, test or production. Protected ones need approval for deploys. See [Environments](/environments). |
| Project and organization | Optional folders for grouping apps. They are not an access boundary. See [Projects and organizations](/projects-and-organizations). |
| Backup | A copy of a volume or database you can restore. See [Backups and storage](/backups-and-storage). |

## What next

- [Getting started](/getting-started): install and deploy your first app.
- [First week checklist](/first-week): what to set up before you rely on it.
- [Architecture](/architecture): what runs on your server, for operators and contributors.
