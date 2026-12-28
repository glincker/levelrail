---
title: "Dokploy alternative: self-hosted deploys without Docker Swarm"
description: "Levelrail is an open source Dokploy alternative that skips Docker Swarm: an agent on each node and a reconciler over the Docker Engine API."
"og:url": "https://docs.levelrail.com/dokploy-alternative"
---

**Self-hosted deploys on plain Docker, without Swarm**

Levelrail runs apps on plain Docker with its own reconciler and a small agent per node. No Swarm and no overlay network to debug.

[Get started](/getting-started) | [View on GitHub](https://github.com/glincker/levelrail)

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -  # macOS: shasum -a 256 -c -
sudo sh install.sh
```

<img src="/assets/screenshots/apps-list-light.png" alt="Levelrail apps list showing every service, its status and its node" className="block dark:hidden" />
<img src="/assets/screenshots/apps-list.png" alt="Levelrail apps list showing every service, its status and its node" className="hidden dark:block" />

<span id="how-mature-is-it" />

## What is different in how it works

<CardGroup cols={3}>
  <Card title="A reconciler, not Swarm services">
    Desired state lives in the database and a level-triggered loop converges each node toward it, recording a status condition with a reason after every pass.
  </Card>
  <Card title="Agent per node, nothing inbound">
    Each extra server runs a small agent that dials out to the control plane with mutual TLS. Cordon and drain relocate containers between real Docker daemons.
  </Card>
  <Card title="Observability is core">
    Metrics, full-text logs, crashloop detection with the last log lines, and alerts to 20 notification channel kinds all ship in the box, with no extra stack to install.
  </Card>
</CardGroup>

## Bring your apps with you

The importer reads your existing instance through its own HTTP API and never changes anything there. Run it with --plan first to see what would be created.

```bash title="install, import, verify"
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -  # macOS: shasum -a 256 -c -
sudo sh install.sh
# control plane running as a systemd service
levelrail-cli import apps --from dokploy --url https://dokploy.example.com --plan
# plan only: nothing is written here or changed there
levelrail-cli import apps --from dokploy --url https://dokploy.example.com --apply --only web,api
# apps staged, stopped and not routed; databases move separately
```

## Dokploy and Levelrail, side by side

These are the design differences.

| | Dokploy | Levelrail |
| --- | --- | --- |
| Multi-node | Docker Swarm | Agent per node over gRPC with mTLS |
| Orchestration | Swarm services and Docker Compose | Level-triggered reconciler over the Docker Engine API |
| Ingress | Traefik | Caddy embedded in the control plane |
| Runs as | A web application with its own database | One Go binary with embedded SQLite |
| Observability | Monitoring features in the dashboard | Node-local metrics and log search with deploy markers, federated across agents |

[Read the full comparison](/comparison)

<span id="evaluate-it-safely" />

## Move over safely

<Steps>
  <Step title="Install on a spare box">
    Run the install script on any Linux server with outbound access.
  </Step>
  <Step title="Import read-only">
    The importer only reads from Dokploy through its API. Use --plan to see the report first.
  </Step>
  <Step title="Deploy and compare">
    Deploy, check the app here, then switch DNS. Point DNS back to roll back.
  </Step>
</Steps>

## Frequently asked questions

<AccordionGroup>
  <Accordion title="Does Levelrail use Docker Swarm?">
    No. It runs plain Docker containers on each node, driven through the Docker Engine API by a reconciler. Placement across nodes is explicit, and cordon and drain are supported.
  </Accordion>
  <Accordion title="How do I migrate from Dokploy?">
    Use levelrail-cli import apps --from dokploy with your Dokploy URL, first with --plan, then with --apply. It is read-only against the source. Read [Migrate from Dokploy](/migrate-from-dokploy) for what maps and the downtime window.
  </Accordion>
  <Accordion title="Is Levelrail free?">
    Yes, Apache 2.0 with a single edition and no feature gated behind a plan.
  </Accordion>
  <Accordion title="Is it ready to run my apps?">
    Yes. Single-server is stable in v2.x. Multi-node is beta: enrollment, cordon and drain are verified against real Docker daemons.
  </Accordion>
  <Accordion title="Does Levelrail support SSO, SAML and SCIM?">
    Levelrail has password, passkey and TOTP sign-in, OAuth sign-in with 20 providers and generic OpenID Connect, IAM policies, teams and a hash-chained audit log, all in the one free edition. SAML single sign-on and SCIM provisioning exist but are beta: they sit behind the `saml-scim` feature toggle, are off by default, and are tested against a test identity provider rather than a live Okta or Entra ID tenant. See [SAML and SCIM](/sso-saml). Dokploy also has SSO support; see its own documentation for which protocols and plans.
  </Accordion>
</AccordionGroup>

## See how a Swarm-free setup feels

Install it on a spare server and import read-only. The import is read-only, so your current setup is untouched.

[Get started](/getting-started) | [View on GitHub](https://github.com/glincker/levelrail)
