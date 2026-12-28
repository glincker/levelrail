---
title: "Migrate to Levelrail"
sidebarTitle: "Overview"
description: "Pick your starting platform, see what stays online during the move, and follow a plan, stage, verify, cut over order with a way back."
"og:url": "https://docs.levelrail.com/migrate-to-levelrail"
---

Pick your platform below. In every guide the old setup keeps running while you plan, copy and test, and you decide when to switch.

<CardGroup cols={3}>
  <Card title="Coolify" href="/migrate-from-coolify">Guided import</Card>
  <Card title="Dokploy" href="/migrate-from-dokploy">Guided import</Card>
  <Card title="CapRover" href="/migrate-from-caprover">Guided import, bring a repo or image</Card>
  <Card title="Dokku" href="/migrate-from-dokku">Over SSH or an env dump</Card>
  <Card title="Docker Compose" href="/migrate-from-docker-compose">From the compose file</Card>
  <Card title="Portainer" href="/migrate-from-portainer">From the stack file</Card>
  <Card title="Heroku" href="/migrate-from-heroku">API import and Postgres copy</Card>
  <Card title="Render" href="/migrate-from-render">API import</Card>
  <Card title="Railway" href="/migrate-from-railway">Config file and repo deploy</Card>
  <Card title="Fly.io" href="/migrate-from-fly">Read the organization through the API</Card>
  <Card title="DigitalOcean" href="/migrate-from-digitalocean">API or connected cloud account</Card>
  <Card title="AWS ECS" href="/migrate-from-ecs">Task definition file</Card>
  <Card title="Easypanel" href="/migrate-from-easypanel">Project export file</Card>
  <Card title="Nomad" href="/migrate-from-nomad">Job JSON file</Card>
  <Card title="Vercel" href="/migrate-from-vercel">One project at a time</Card>
  <Card title="Netlify" href="/migrate-from-netlify">Static sites</Card>
  <Card title="Cloud Run" href="/migrate-from-cloud-run">Same container image</Card>
  <Card title="Kubernetes" href="/import-kubernetes">Convert manifests</Card>
  <Card title="Same server" href="/migrate-same-server">Replace the old platform in place</Card>
  <Card title="SSH only" href="/migrate-over-ssh">Any Docker host</Card>
</CardGroup>

Moving something else? [Import a repository](/import-a-repo), [any image or docker run command](/importing-apps), or use the [file importers](/iac/importers) for Fly.io and DigitalOcean.

<span id="can-i-migrate-one-app-at-a-time" /><span id="how-long-does-it-take" /><span id="if-something-fails" /><span id="install-and-connect" /><span id="inventory" /><span id="pick-your-starting-point" /><span id="see-also" /><span id="stage-and-verify" /><span id="the-generic-flow" /><span id="what-happens-to-my-environment-secrets" />

## What order to follow

<span id="does-it-run-commands-on-my-old-server" /><span id="plan-with-a-dry-run" />

<Steps>
<Step title="Back up">

Back up every database and volume on the old side, store it somewhere else, and test one restore.

</Step>
<Step title="Plan">

Run the dry run or `--plan` for your platform. Fix every blocker it names.

</Step>
<Step title="Stage and copy">

Create apps here, copy databases and volumes, and set any secret the source did not return.

</Step>
<Step title="Verify">

Start each app here and let it pass its health check.

</Step>
<Step title="Cut over one domain">

Lower the DNS TTL to 300 seconds a day ahead. Pause writes, copy the last changes, switch, check. Start with the least important domain.

</Step>
<Step title="Retire the old server">

Wait a full traffic cycle, including weekly jobs, before you delete anything.

</Step>
</Steps>

<span id="what-about-volumes" />

## What stays online during the move

Levelrail never stops the old server. Users can only notice the final data copy and the DNS switch.

| What you move | Expected downtime | How to keep it small |
| --- | --- | --- |
| Stateless app | None you should notice, with the old copy up and a low TTL | Switch a low traffic domain first |
| App with volumes | The last file sync, with the old app paused | Sync once live, then again right before the switch |
| Database | A write pause from the final copy until the new app is live | Time your first copy. There is no live replication |

A first HTTPS request to a newly pointed domain can be slow or show a certificate warning while the certificate is issued. See [domains and ingress](/domains-and-ingress).

<span id="cutover-one-domain-at-a-time" /><span id="pre-flight-checklist" />

## Cutover checklist

- [ ] Every item you are moving is ready, or has a note you have read.
- [ ] Each app is healthy here.
- [ ] Each database copy is verified, and each volume copy is done.
- [ ] TTLs are low and the old TTL has expired.
- [ ] Writes are paused on the old side and the final copy is done.
- [ ] DNS is switched and the post-switch check passes.

<span id="can-i-undo-it" />

## Rollback

Until you delete the old server, rollback means pointing DNS back and restarting anything you paused. Data written on Levelrail after the switch is not copied back, so decide early.

<span id="does-the-old-server-need-to-stay-up" />

## FAQ

<AccordionGroup>
<Accordion title="Can I move one app at a time?">
Yes. Use `--only NAME`, and move apps that share a database in the same window.
</Accordion>
<Accordion title="What happens to my source token?">
It is sent to your own control plane, held in memory, and never stored or logged. Export it in your shell instead of passing it as a flag.
</Accordion>
<Accordion title="Can an AI agent do this?">
Yes, each guide has a prompt. The MCP migration tools are read-only, changes run through `levelrail-cli`, and the prompt makes the agent ask before each one.
</Accordion>
</AccordionGroup>

## More

[Migration wizard](/migration-wizard), [migration reference](/migration-reference), [migration agent](/migration-agent), [feature status](/feature-status).
