---
title: "Feature flags"
description: Toggle behavior in a running app without a redeploy, with per-app flags, percentage rollouts and a simple evaluate endpoint.
"og:url": "https://docs.levelrail.com/feature-flags"
---

A feature flag lets you change behavior in a running app with no redeploy or restart. You create a flag, your app asks the control plane whether it is on, and you flip it from the dashboard or CLI when you want.

## Why not an env var

Env vars are fixed when a container is created, so changing one needs a redeploy or restart. A feature flag is read at runtime: your app calls the control plane's HTTP API for the current value. It authenticates with an ordinary API token, so there is no separate auth system to set up.

## How flags behave

- Scope: a flag belongs to one app, and the dashboard and CLI manage it per app. Its `key`, the string your app looks up, is unique across the whole control plane, not just within the app. The evaluate endpoint is flat (`/api/v1/flags/evaluate/{key}`, no app in the path) because API tokens are not scoped to an app.
- Main switch: `enabled: false` turns the flag off, except for callers naming an environment whose own value is on. The dashboard and `flags set` list those environments.
- Rollout: when `enabled` is true, `rollout_percentage` (0 to 100) decides which callers get it. Callers are bucketed by a consistent hash (FNV-1a) of the `identifier` query parameter, so the same identifier always lands on the same side of a partial rollout. Pass a stable per-user or per-device value. Callers that send no identifier all share one outcome.

## Environments and attribute rules

A flag can carry an on or off value for named environments (up to 20), and up to ten attribute rules. A caller names the environment with the `environment` query parameter and sends attributes in the `X-Flag-Attributes` header, written as `name=value` pairs joined by `&` (URL encode values that contain `&`, `+`, `%` or non-ASCII text).

```bash
curl -s \
  -H "Authorization: Bearer $FLAGS_TOKEN" \
  -H "X-Flag-Attributes: plan=pro&country=DE" \
  "https://your-control-plane/api/v1/flags/evaluate/new-checkout?environment=staging&identifier=user-123"
```

The answer is decided in this order:

1. If the flag has a value for the requested environment, it replaces `enabled`. Otherwise `enabled` applies.
2. If that is off, the answer is off.
3. If any rule matches, the answer is on, whatever the rollout percentage.
4. Otherwise the rollout percentage decides.

So to turn a feature on in staging only, create it disabled with `staging` set to on. To turn it on for one plan only, set the rollout to 0 and add a rule `plan` equals `pro`. Turning `enabled` off does not override an environment that is set to on.

An environment name the flag has no value for, including one that differs only in case, falls back to `enabled`.

A rule is `equals` (one value) or `in` (up to 50 values). Matching is exact and case sensitive, and numbers compare as text (`1.0` does not match `1`). Attribute names use letters, digits, dots, hyphens and underscores. A request may carry at most 20 attributes in 4 KB. Attribute values are used for that one answer only: they are not stored, logged or audited. They travel in a header so that they stay out of URLs. Rule values are part of the flag's settings and are saved.

A call with no environment and no attributes is answered as before.

## Set up a flag

<Steps>
<Step title="Create the flag">

In the dashboard, open an app's **Feature flags** tab. From the CLI:

```bash
levelrail-cli flags create my-app --key new-checkout --name "New checkout" --rollout 25
```

`--rollout` defaults to 100 and the flag starts enabled unless you pass `--disabled`.

</Step>
<Step title="Create a read-only token for your app">

```bash
levelrail-cli tokens create --name app-flags --abilities read
```

Inject the token into your app as a secret env var such as `FLAGS_TOKEN` (`{ secret: true }` in [app.yaml](/app-spec-reference#envvar-an-entry-under-env)).

</Step>
<Step title="Call the evaluate endpoint from your app">

```bash
curl -s \
  -H "Authorization: Bearer $FLAGS_TOKEN" \
  "https://your-control-plane/api/v1/flags/evaluate/new-checkout?identifier=user-123"
```

```json
{ "key": "new-checkout", "enabled": true }
```

That is the whole contract. No SDK exists, so any language can call it with a plain HTTP client.

</Step>
<Step title="Change it live">

Flip the switch or move the rollout slider in the dashboard, or use `flags set`. The next evaluate call reflects it.

</Step>
</Steps>

## CLI

```bash
levelrail-cli flags create <app> --key KEY --name NAME [--description DESC] [--disabled] [--rollout PERCENT] [--env NAME=on|off] [--rule RULE]
levelrail-cli flags list <app>
levelrail-cli flags get <app> <id>
levelrail-cli flags set <app> <id> --name NAME [--description DESC] [--disabled] [--rollout PERCENT]
levelrail-cli flags set <app> <id> [--env NAME=on|off|inherit] [--rule RULE] [--clear-rules]
levelrail-cli flags delete <app> <id>
levelrail-cli flags evaluate [key] --targeting-key user-42 --attr plan=pro
```

`flags set` replaces the name, description, enabled state and rollout. It requires `--name`, and any of those options you leave out returns to its default (enabled, rollout 100, empty description). Environment values and rules are kept unless you name them. To change only the rollout, repeat the others:

```bash
levelrail-cli flags set my-app <id> --name "New checkout" --rollout 50
```

With `--env`, `--rule` or `--clear-rules`, every other option you leave out keeps its saved value, so `--name` is not needed:

```bash
levelrail-cli flags set my-app <id> --env staging=on --env production=off
levelrail-cli flags set my-app <id> --rule "plan=pro" --rule "country in DE,AT"
levelrail-cli flags set my-app <id> --env staging=inherit --clear-rules
```

`--env` changes only the environments you name (`inherit` removes one). `--rule` replaces the whole rule list.

In the dashboard, the flag dialog edits both, and **Try it** asks the evaluate endpoint about the saved flag.

## API reference

| Method | Path | Ability |
| --- | --- | --- |
| `POST` | `/api/v1/apps/{name}/flags` | `write` |
| `GET` | `/api/v1/apps/{name}/flags` | `read` |
| `GET` | `/api/v1/apps/{name}/flags/{id}` | `read` |
| `PUT` | `/api/v1/apps/{name}/flags/{id}` | `write` |
| `DELETE` | `/api/v1/apps/{name}/flags/{id}` | `write` |
| `GET` | `/api/v1/flags/evaluate/{key}?identifier=...&environment=...` | `read` |

`POST` and `PUT` accept `environments` (an object of name to boolean) and `rules` (a list of `attribute`, `operator`, `values`). On `PUT`, leaving one out keeps the saved value and sending an empty one clears it.

The evaluate response is only `key` and `enabled`, because apps may call it on every request.

## OpenFeature (OFREP)

Server-side OpenFeature SDKs can read flags with their OFREP provider. Give the provider your Levelrail base URL (for example `https://levelrail.example.com`, no path) and send an API token as `Authorization: Bearer <token>`. The token needs the `read` ability and access to the flag's app. A flag the token cannot read answers `FLAG_NOT_FOUND`.

```bash
curl -X POST https://levelrail.example.com/ofrep/v1/evaluate/flags/new-checkout \
  -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"context":{"targetingKey":"user-42","environment":"production","plan":"pro"}}'
```

`targetingKey` is the rollout identifier, `environment` picks the environment value, and every other string, number or boolean is an attribute for rules. Objects, lists and nulls are ignored. The answer has `key`, `value`, `variant` (`on` or `off`) and `reason` (`STATIC`, `TARGETING_MATCH`, `SPLIT` or `DISABLED`). Only boolean flags are served.

Client-side providers load every flag at once with `POST /ofrep/v1/evaluate/flags` and the same body. The answer lists the flags of the apps the token can read and carries an `ETag`: send it back as `If-None-Match` to get `304` while nothing changed. A token with `read` can read much more than flags, so never ship one to a browser or a mobile app.

## Not supported

Rules only turn a flag on: there is no "off for this attribute" rule, no combining conditions with "and", and no percentage per rule. There is also no flag-specific history view: create, update and delete show up in the generic audit log (`GET /api/v1/audit-log`).

## Next steps

<CardGroup cols={2}>
<Card title="Identity and access" href="/identity-and-access">

Creating read-only tokens.

</Card>
<Card title="Deploying apps" href="/deploying-apps">

Injecting a token as a secret env var.

</Card>
</CardGroup>
