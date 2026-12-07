---
title: "Coolify alternative: a self-hosted deploy platform"
description: "Levelrail is an open source Coolify alternative: Docker Engine API instead of SSH, built-in metrics and logs, one-click rollback, read-only importer."
"og:image": "https://docs.levelrail.com/public/og/coolify-alternative.png"
"twitter:image": "https://docs.levelrail.com/public/og/coolify-alternative.png"
"og:url": "https://docs.levelrail.com/coolify-alternative"
---

How Levelrail compares with Coolify, and how to move your apps over while Coolify keeps serving. Statements about Coolify come from its public documentation as of 2026-12-06 and can change.

**A self-hosted deploy platform for Coolify users**

Levelrail is an open source deployment platform for your own servers. Its agent talks to Docker's Engine API directly instead of SSHing in and shelling out, so the platform stays out of your apps' way.

[Get started](/getting-started) | [View on GitHub](https://github.com/glincker/levelrail)

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -  # macOS: shasum -a 256 -c -
sudo sh install.sh
```

<img src="/assets/screenshots/apps-list-light.png" alt="Levelrail apps list showing every service, its status and its node" className="block dark:hidden" />
<img src="/assets/screenshots/apps-list.png" alt="Levelrail apps list showing every service, its status and its node" className="hidden dark:block" />

<span id="cut-dns-when-you-are-ready" /><span id="dry-run-the-importer" /><span id="footprint" /><span id="import-and-deploy" /><span id="install-on-a-linux-box" /><span id="move-over-in-four-steps" /><span id="moving-over-from-coolify" /><span id="the-short-version" /><span id="use-coolify-if-use-levelrail-if" /><span id="what-levelrail-does-not-do-yet" /><span id="when-coolify-is-the-better-choice" /><span id="when-levelrail-may-fit-better" />

## Why people look for a Coolify alternative

<CardGroup cols={3}>
  <Card title="No SSH, no CLI parsing">
    A node agent dials out to the control plane over mutual TLS and uses the Docker Engine API. Nothing shells out to the docker CLI, and managed servers need no inbound port.
  </Card>
  <Card title="Built-in metrics and logs">
    Node-local metrics at 15 second resolution and full-text log search ship in the core. Deploy markers sit on the charts, so which deploy caused a spike is a visual answer.
  </Card>
  <Card title="Rollback that survives cleanup">
    Previous images stay pinned so garbage collection can never remove your rollback target. Traffic only cuts over once the new container passes a real readiness probe.
  </Card>
</CardGroup>

## Bring your apps with you

The importer reads your Coolify instance through its API and changes nothing there. Start with a plan, which creates nothing.

```bash title="plan, nothing is created"
export APP_IMPORT_SOURCE_TOKEN=...   # your Coolify API token
levelrail-cli import apps --from coolify --url https://coolify.example.com --plan
```

Apps are then staged stopped and unrouted. Databases are created and copied separately. The [Coolify migration guide](/migrate-from-coolify) has every step, including the AI agent path.

## Coolify and Levelrail, side by side

Architecture and design choices, side by side.

| | Coolify | Levelrail |
| --- | --- | --- |
| Server management | SSH from the control plane to each server | Agent dials out over gRPC with mTLS, talks to the Docker Engine API |
| Orchestration | Docker and Docker Compose per resource | Level-triggered reconciler: desired state in the database, converged continuously |
| Ingress | Traefik (Caddy also offered) | Caddy embedded in the control plane |
| Runs as | A web application with its own database | One control plane binary, SQLite in WAL mode, one agent binary per extra node |
| License | Open source | Apache 2.0, one edition, no paid tier |

[Read the full comparison](/comparison)

## What you get on Levelrail

Levelrail is stable on a single server and ready to run your apps. You get:

- Nodes that dial out, so a managed server needs no inbound port and works behind NAT.
- A deploy that counts as healthy only after the new container passes its readiness probe, with the old release serving until then. See [zero-downtime deploys](/guides/zero-downtime-deploys-without-kubernetes).
- Metrics, log search and alerts without installing a separate stack. See [observability](/observability).
- OAuth and OpenID Connect sign-in, passkeys, IAM policies and an audit log in one free edition. See [identity and access](/identity-and-access).

To move, plan the import, stage and verify your apps, then switch one domain at a time. Back up first, pause writes for the last database copy, and keep the rollback command at hand. The [Coolify migration guide](/migrate-from-coolify) has each step, and [feature status](/feature-status) labels each area.

## Frequently asked questions

<AccordionGroup>
  <Accordion title="Is Levelrail a drop-in replacement for Coolify?">
    It covers the same job, deploying apps and databases to your own servers from a connected git provider, but it is a different design, not a fork. A read-only importer brings apps and databases across, and the [migration guide](/migrate-from-coolify) lists what maps and what does not.
  </Accordion>
  <Accordion title="Does Levelrail have Coolify's one-click service catalog?">
    Levelrail ships a catalog of one-click templates, a sample of which is deployed by its end-to-end tests. Coolify's catalog is in the same range. Check that the services you need are covered, in either catalog, before moving.
  </Accordion>
  <Accordion title="Can I run Levelrail on more than one server?">
    Yes. Extra servers join with a one-time token and run a small agent that dials out to the control plane, so managed servers never open an inbound port. Enrollment, cordon and drain are verified against real Docker daemons.
  </Accordion>
  <Accordion title="What does it cost?">
    Nothing. Levelrail is Apache 2.0 with one edition: OAuth and OIDC sign-in, audit logging, IAM and scheduled backups all ship in the same free binary. SAML SSO and SCIM provisioning are beta and off until you turn them on.
  </Accordion>
  <Accordion title="Is it production ready?">
    Yes for a single server: single-server is stable in [feature status](/feature-status), and multi-node is beta. You can run it next to your current setup first, which the importer's read-only design makes safe.
  </Accordion>
  <Accordion title="Does Levelrail support SSO, SAML and SCIM?">
    Levelrail has password, passkey and TOTP sign-in, OAuth sign-in with 20 providers and generic OpenID Connect, IAM policies, teams and a hash-chained audit log, all in the one free edition. SAML single sign-on and SCIM provisioning exist but are beta: they sit behind the `saml-scim` feature toggle, are off by default, and are tested against a test identity provider rather than a live Okta or Entra ID tenant. See [SAML and SCIM](/sso-saml). For what Coolify supports, see its own documentation.
  </Accordion>
</AccordionGroup>

<span id="next-steps" />

## Try it next to your current setup

Import read-only, compare for a week, and keep what works. Open source, so you can read every line.

[Get started](/getting-started) | [View on GitHub](https://github.com/glincker/levelrail)
