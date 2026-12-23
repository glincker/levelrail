---
title: "Spend budget lock"
description: "Set a monthly limit on the cloud servers Levelrail creates, refuse creates that would pass it, and release the budget held by a failed create."
"og:url": "https://docs.levelrail.com/spend-budget-lock"
---

A spend budget limits what Levelrail may commit per month to cloud servers it creates. Before each create, the new server's monthly price is added to the price of the servers already held. If the total would pass the budget, the create is refused.

This is about cloud servers. To limit the egress and cost of an app, see [Spend caps](/spend-caps).

The count is the full monthly price of the servers Levelrail tracks, not the provider bill. Keep a spend limit at the provider too.

## Set a budget

```sh
levelrail-cli spend budget set --scope instance --amount 150.00 --currency USD
levelrail-cli spend budget set --scope instance --provider hetzner --amount 80 --currency EUR --max-per-server 20
levelrail-cli spend budget list
levelrail-cli spend budget summary
levelrail-cli spend budget delete <budget-id>
```

Creating, changing and deleting a budget needs a root token. The **Spend budget** card on a provider's hub page sets a budget for that provider.

To delete a budget in the dashboard, open the card on the provider's hub page with that budget showing, choose **Delete limit**, then confirm with **Delete budget**. Only the limit is removed. Existing servers keep running. The button is shown to root only. The CLI form is `levelrail-cli spend budget delete <budget-id>`.

| Option | Meaning |
| --- | --- |
| `--scope` | `instance` (the whole install), `team` or `user`. Team and user budgets need `--scope-id` |
| `--provider` | Limit the budget to one provider. Empty covers all providers |
| `--amount`, `--currency` | Monthly limit and its 3 letter currency code |
| `--mode` | `lock` (default) refuses creates. `warn` lets them through and marks them |
| `--warn-percent` | Level at which the budget shows as near its limit. 0 uses the default |
| `--max-per-server` | Highest monthly price of a single server |
| `--note` | Free text |
| `--version` | The version you last read. A stale version is refused |

There is one budget per scope and provider, so setting the same pair again updates it. When several budgets cover a create, all of them are checked. Servers that Levelrail creates on its own, such as elastic build runners, are checked against instance budgets.

Providers added by a plugin need an instance budget, for that provider or for all providers, before they can create a server. Built-in providers work without a budget.

## Currency and prices

A server must be priced in the budget's currency. There is no conversion, so match the provider's currency (Hetzner lists prices in EUR).

A `lock` budget refuses a size that has no listed monthly price, which includes AWS, Azure and GCP sizes. It also refuses new creates while a server it covers has no usable price. Saving the budget again asks the providers for missing prices, up to 20 servers each time.

## When a create is refused

The response names the scope that blocked it and one of these codes.

| Code | Meaning |
| --- | --- |
| `budget_exceeded` | The new server would pass the monthly amount |
| `budget_server_price_exceeded` | The server costs more than the per server limit |
| `budget_required` | A plugin provider has no instance budget |
| `budget_price_unknown` | The provider lists no usable price for this size |
| `budget_currency_mismatch` | The size and the budget use different currencies |
| `budget_unpriced_servers` | A held server has no usable price, so the total is unknown |
| `create_rate_limited` | Too many servers were created in the last hour |
| `team_required` | You belong to several teams with a budget. Send `team_id` with the request |
| `team_forbidden` | You do not belong to the team in `team_id` |

The hourly create limit applies when a budget covers the create. Refusals are recorded in the audit log.

## What releases budget

A server counts while it exists or may exist. Deleting it with `levelrail-cli nodes provisions destroy <id> --yes` releases its price. Removing only the node record does not delete the server.

### A create with an unknown outcome

Sometimes a create fails and Levelrail cannot tell whether the provider made the server, for example after a timeout or a control plane restart. The failure reason ends with "the outcome is unknown" and the server keeps counting.

```sh
levelrail-cli nodes provisions list
levelrail-cli nodes provisions confirm-gone <id>
```

`destroy` refuses such a provision while no server id is recorded, also with `--force`, because it has nothing to delete and cannot tell whether a server exists.

`confirm-gone` needs a root token. It asks the provider whether the server exists. Your word is used only when the provider cannot give an answer Levelrail can trust.

| Provider answer | Result |
| --- | --- |
| No such server | The provision is marked destroyed and its budget is released |
| The server exists | It keeps counting. Delete it with `nodes provisions destroy <id> --yes` |
| No answer | Nothing changes. Check the provider console |
| No such server, but the create may still finish | Nothing changes. Try again after the time in the message |
| No such server, but the credential or account changed | Nothing changes until you check the console yourself |

A slow create can finish after the failure was recorded, so Levelrail waits 3 minutes from the last change to the provision before it accepts that no server was found. The wait equals the create timeout, `APP_NODE_PROVISION_CREATE_TIMEOUT`.

If Levelrail never recorded a server id, it looks the server up by tag. This works with DigitalOcean, Linode, Oracle, Vultr and plugin providers.

AWS, Azure, GCP and Hetzner cannot be searched this way. The command then changes nothing and asks you to check the provider console for a server with the provision's name. If there is none, say so:

```sh
levelrail-cli nodes provisions confirm-gone <id> --force-console-checked
```

The same check is asked for when the provider credential or cloud account was replaced, edited, verified again or renewed after the server was requested. The provider's answer may then be about a different account, so look in the console of the account that was in use at the time.

The flag releases the budget on your word and records an audit entry with the outcome `forced`. If a server does exist, delete it in the console first. It never overrides a server the provider reports, a failed lookup or the wait after a slow create.

The same action is `POST /api/v1/node-provisions/{id}/confirm-gone`. The override is the body `{"force_console_checked": true}`.

### Confirm gone and destroy from the provider hub

Root sees two actions on a server row of a provider's hub page. They do the same as the CLI commands above.

- **Confirm gone** appears on a server whose create has an unknown outcome. The provider is asked, and the budget is released only if the server is gone. If it still exists, the row says so and shows **Destroy**. Where the provider needs a console check, the dialog first asks you to tick that you checked the provider console.
- **Destroy** appears on a failed server that counts toward the budget, and on a server that a check found still exists. Type the server's name to confirm. It deletes the server at the provider and releases its budget. This cannot be undone.
- If the destroy is refused because the node still runs workloads, the dialog offers to destroy anyway. Tick it only after you have checked what runs on the node.

### The cloud account was deleted

A provision made with a named cloud account keeps counting after that account is deleted. Levelrail no longer has a credential for it, so `destroy` cannot delete a recorded server and the provider cannot be asked.

Delete the server in the console of that account yourself, then release the budget:

```sh
levelrail-cli nodes provisions confirm-gone <id> --force-console-checked
```

This works for any held provision on a deleted account, not only a failed create. Without the flag nothing changes. A create that is still running is refused, and the wait after a slow create still applies.

The provision is marked destroyed, and its failure reason starts with "released without a provider check". That records your report, not proof that the server is gone. The audit entry has the outcome `forced_account_deleted`. A node record for the server is left in place, so remove it separately.

The same release applies to any held provision without a named account when there is nothing left to ask: the provider was disconnected, its plugin was removed, or an elastic runner has no recorded account. The audit outcome is `forced_provider_absent`. A read error, a disabled plugin or an unreachable provider is not enough.

Every release through `confirm-gone`, including one a provider answer backs, is refused while the server's node is online or was seen in the last 10 minutes (`APP_NODE_PROVISION_NODE_SEEN_WINDOW`). Delete the server and remove the node first.

## When Levelrail keeps a server

Automatic cleanup of leaked servers and elastic build runners never deletes a server whose node still reports in, or still runs apps, replicas or databases. The server stays and keeps billing. The reason starts with `kept:` in the API `failure_reason` field, in `levelrail-cli nodes provisions list` and `show`, and on the server's row in the dashboard. Move the workloads or remove the node, or destroy the server yourself.

## Settings

Change these live with `levelrail-cli settings runtime set <key> <value>`.

| Key | Default | Meaning |
| --- | --- | --- |
| `provision.budget_warn_percent` | 80 | Warning level for budgets with no level of their own |
| `provision.max_creates_per_hour` | 10 | Most server creates in an hour once a budget applies |
| `provision.budget_max_value` | 100000 | Highest amount a budget or per server limit may have |

## API

| Route | Does |
| --- | --- |
| `GET /api/v1/spend-budgets` | List the budgets you can see |
| `GET /api/v1/spend-budgets/summary` | Committed, remaining and state per budget |
| `PUT /api/v1/spend-budgets` | Create or update a budget (root) |
| `DELETE /api/v1/spend-budgets/{id}` | Delete a budget (root) |
