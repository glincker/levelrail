---
title: "Agent runtimes"
description: How the OpenClaw and Hermes Agent templates run private by default, what guardrails they carry, and how an agent gets a scoped Docker socket for its own sandbox containers.
---

An agent runtime holds model provider keys, talks to chat platforms and can run tools. The two agent runtime templates keep it off the open internet unless you decide otherwise.

## Private by default

- Neither template publishes a port on the host. The gateway or API port is container only, so it is reachable through the Levelrail address (ingress) or the private network, never straight on the host interface.
- OpenClaw signs visitors in with a generated gateway token. Hermes Agent requires a generated API key on every request to its API server. Both are shown in the deployment variables.
- The Hermes image is `nousresearch/hermes-agent`, pinned to a version tag. Its own documentation advises against exposing its API and dashboard ports on an internet facing host, which is why the template does not publish them.
- To put a sign-in in front of the address as well, turn on the app access settings and [SSO](/sso-oidc) for the app.

Earlier OpenClaw installs published port 18789 on the host. Redeploy the app to drop the published port.

## Guardrails in the template

Each template carries an `agent_runtime` block that the install form and the catalog show:

| Field | Meaning |
| --- | --- |
| `egress_mode` | `allowlist`, so outbound traffic is limited to named hosts |
| `egress_allow` | Starting hosts (model providers), edit to what you use |
| `secrets_note` | Keep provider keys as Levelrail secrets and reference them |
| `memory_limit_bytes` | The hard memory ceiling the compose file sets |

Apply the egress hosts with the [egress policy](/egress-dry-run) of the app. The block is advice and a test target. Egress mode is not enforced at install: a fresh app has open egress until you apply the allowlist yourself. To keep provider keys away from the agent, store them as secrets or use the [credential broker](/credential-broker).

## Sandbox containers

Some agent runtimes start short lived containers to run tools. Do not mount the host Docker socket for that. Declare the `docker_api` capability with the `project` scope (see [template capabilities](/template-capabilities)): the app gets its own filtered socket that can only:

- create containers named `<service>-dapi-*` on the app network, with the app label forced on;
- start, stop, restart, read logs of and exec in the app's containers;
- remove containers that carry that name prefix and label, nothing else.

Privileged containers, host mounts, host network, other apps' containers, image pulls and volume or network changes are refused, and the response names the rule. Root has to switch `templates.cap_docker_api` on and grant it at install.

Not yet proven: whether OpenClaw's Docker sandbox works with the required container name prefix, so no sandbox variant of the template ships yet.
