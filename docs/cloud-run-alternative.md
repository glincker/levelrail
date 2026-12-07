---
title: "Self-hosted alternative to Cloud Run for steady workloads"
description: "Run the same Cloud Run container on a server you own with Levelrail: TLS, rollback, logs and metrics, with a dated cost model."
"og:url": "https://docs.levelrail.com/cloud-run-alternative"
---

**Run the same container on a server you own**

Cloud Run is a good fit for bursty traffic. For a service that is up all day, a fixed-price server can cost less. Levelrail deploys the same image with TLS, rollback, logs and metrics. You operate the server.

[Migration guide](/migrate-from-cloud-run) | [Get started](/getting-started)

```bash
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install.sh
curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
grep ' install.sh$' checksums.txt | sha256sum -c -  # macOS: shasum -a 256 -c -
sudo sh install.sh
```

<span id="what-to-know-before-you-try-it" /><span id="when-to-stay-on-cloud-run" />

## What carries over from Cloud Run

<CardGroup cols={3}>
  <Card title="The same container image">
    A Cloud Run service is an image that listens on a port. Deploy that image from a registry, with a registry credential for private ones. No rebuild is needed.
  </Card>
  <Card title="Revisions become deploys">
    Every deploy is recorded with its image and status. Prior images stay pinned, so rolling back switches to an image that is still there.
  </Card>
  <Card title="Logs and metrics included">
    Logs with search, request rate, error rate and latency percentiles are stored on your node. Nothing is billed by volume.
  </Card>
</CardGroup>

## When moving makes sense

The service is up all day with steady traffic, so you pay for compute around the clock on Cloud Run anyway.

You run several services and could put them on one server, which spreads a fixed price across them.

You want logs, metrics and data on machines you control, or you are tired of a bill that moves with traffic.

You are comfortable patching a Linux host, watching disk space and testing restores, or you have someone who is.

## What you run on your own server

Levelrail is stable on a single server and ready to run your service. The same image gets TLS, health-gated rollouts, rollback, logs, metrics, alerts and scheduled database backups from one binary. Replica [autoscaling](/autoscaling) (beta) and [sleep when idle](/sleep-when-idle) are there when load changes.

You own the host, so schedule OS updates, watch disk space and test restores. Levelrail runs on Linux machines you provide, including VMs rented from any provider.

To move, export the service YAML, deploy the image, copy data and switch DNS. The [Cloud Run migration guide](/migrate-from-cloud-run) has each command and the rollback.

## A cost model, with the assumptions written down

Estimates for one service with 1 vCPU and 0.5 GiB of memory for a 30 day month, using Cloud Run prices for Tier 1 regions such as us-central1, read from Google's public pricing page on 2026-10-11. Prices change, and your region may be in another tier. Check the page for current numbers. Egress, load balancers, Artifact Registry, Cloud SQL and your own time are excluded on both sides.

| | Cloud Run (estimate, 2026-10-11) | Server you run (assumption) |
| --- | --- | --- |
| Always on, instance-based billing: 1 vCPU at $0.000018 per second, 0.5 GiB at $0.000002 per GiB-second | About $49 per month, about $44 after the monthly free tier | A small VPS with 2 vCPU and 4 GB at roughly $5 to $12 per month. This is an assumed range, not a quote. It can also host other services. |
| Request-based billing, one minimum instance, busy 5 percent of the time | About $12.50 per month before the free tier, plus requests above 2 million at $0.40 per million | Same fixed server price, whatever the traffic |
| Request-based billing, one minimum instance, busy 20 percent of the time | About $21 per month before the free tier | Same fixed server price |
| Request-based billing, busy all the time ($0.000024 per vCPU-second, $0.0000025 per GiB-second) | About $65 per month before the free tier. Instance-based billing is the cheaper choice here. | Same fixed server price |
| Zero minimum instances and traffic in short bursts | Can be a few dollars or free, because you pay only while a request is being handled | The server bill does not shrink with traffic. Sleep when idle stops a container, but the machine is still rented. |

[Read the Cloud Run migration guide](/migrate-from-cloud-run)

## From Cloud Run to your own server

<Steps>
  <Step title="Export the service definition">
    gcloud run services describe with the export format gives one YAML with the image, port, env, resources and probes.
  </Step>
  <Step title="Deploy the image to Levelrail">
    Create a registry credential if the image is private, set env and secrets, and check readiness on a temporary address.
  </Step>
  <Step title="Move data and DNS">
    Dump Cloud SQL, restore into a managed database, lower TTLs, switch. Restoring the old DNS records rolls you back.
  </Step>
</Steps>

## Frequently asked questions

<AccordionGroup>
  <Accordion title="Can I deploy my existing Cloud Run image unchanged?">
    Usually yes. Point Levelrail at the image and the port your container listens on, and set PORT as an env var if your app reads it. A private Artifact Registry image needs a registry credential.
  </Accordion>
  <Accordion title="Does it scale to zero or autoscale?">
    Replica autoscaling on CPU, memory or request load is built in (beta). An app can also sleep after a quiet period and wake on the next request, with a cold start of a container start.
  </Accordion>
  <Accordion title="Is there an importer for Cloud Run?">
    Yes, for the service definition: `levelrail-cli import cloud-run service.yaml` reads the exported YAML. The migration guide covers data and DNS.
  </Accordion>
  <Accordion title="What does it cost?">
    The software is free under Apache 2.0. Your cost is the servers you run it on, plus your time operating them.
  </Accordion>
</AccordionGroup>

## Related

- [Migrate from Cloud Run](/migrate-from-cloud-run)
- [Vercel alternative](/vercel-alternative)
- [Cost estimate](/cost-estimate)
- [Feature status](/feature-status)

<span id="check-the-numbers-on-one-service" />

## Move your first service

Start with one steady service, then bring the rest.

[Migration guide](/migrate-from-cloud-run) | [Get started](/getting-started)
