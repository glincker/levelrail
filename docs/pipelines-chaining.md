---
title: "Pipelines: start from another pipeline or an alert"
sidebarTitle: "Chaining and alerts"
description: "Start a pipeline run when another pipeline finishes or when an alert rule starts firing."
"og:url": "https://docs.levelrail.com/pipelines-chaining"
---

Besides the other [triggers](/pipelines#triggers), a pipeline can start when another pipeline finishes or when an alert fires.

## Start after another pipeline

```yaml
on:
  pipeline:
    pipelines: [build, test]
    status: [succeeded]
```

A run starts each time one of the named pipelines finishes with a listed result. `status` takes `succeeded` (the default) and `failed`; a cancelled run starts nothing. Only pipelines with the same owner count: the same app, the same project, or the instance.

- The new run uses the same ref and commit as the run that started it, and keeps its restrictions, so a run of an untrusted pull request stays without secrets further down the chain.
- The run page, the run list and `pipelines runs` show which pipeline started it.
- A pipeline cannot name itself. Loops through several pipelines stop at the `pipelines.max_chain_depth` setting (5 by default), and the trigger log records the refusal.
- Naming a pipeline that does not exist yet is a warning, not an error. `pipelines lint <file> --app <name>` (or `--project <id>`, or `--instance`) reports it from your machine.

## Start when an alert fires

```yaml
on:
  alert:
    rules: [disk-full, web-down]
    severity: [warning, critical]
```

A run starts when a listed alert rule changes to firing. It does not start again while the rule keeps firing, or when it resolves. `severity` is optional and takes `info`, `warning` and `critical`.

- An instance pipeline reacts only to rules with no app target: platform rules, default rules and node rules. A rule on an app never starts it, whatever the rule is called.
- A project pipeline reacts only to rules whose target app is in that project when the rule fires, and an app pipeline only to rules that target that app.
- One rule starts one pipeline at most once per `pipelines.alert_trigger_cooldown` (10 minutes by default). The cooldown still applies after the control plane restarts.
- The run page, the run list and `pipelines runs` show which alert started the run.
- Parameters take their defaults, so a pipeline with `on.alert` cannot declare a required parameter with no default. Validation reports it.
- Runs start in the background, so a slow start never delays alerting. `pipelines.alert_trigger_timeout` (30 seconds by default) bounds it. Up to 64 fired alerts may wait to start runs; more are dropped with a warning in the server log.

## Use the alert in a step

A run started by an alert can read it in `env`, `run`, `with` and `if`:

```yaml
steps:
  - run: ./remediate.sh
    env:
      RULE: ${{ trigger.alert.name }}
      SEVERITY: ${{ trigger.alert.severity }}
```

The fields are `trigger.alert.name`, `.severity`, `.app`, `.value` (the reading that fired, when the rule has one) and `.fired_at` (RFC3339, UTC). They are empty on runs that no alert started, and any other field name fails validation.
