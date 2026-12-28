---
title: "AI control"
description: Set what AI agents and agent tokens may do on your instance, from off to admin, with a server-side limit by environment kind, plus pause and revoke controls.
"og:url": "https://docs.levelrail.com/ai-control"
---

Use AI control to decide what agents may do on this instance, and to pause or revoke them in one step. The control plane enforces it on every request, so it does not depend on the agent, the MCP client or the token's own abilities. The page is always visible because it is the guardrail.

<CardGroup cols={3}>
<Card title="Use it when" icon="shield">

An AI client, MCP server or automation holds an API token.

</Card>
<Card title="Default" icon="power">

A fresh instance starts in `off`. Upgraded instances with live agent tokens start in `operate`.

</Card>
<Card title="Where" icon="gear">

Settings, AI control, or `levelrail-cli ai-control`.

</Card>
</CardGroup>

## What counts as an agent?

An agent is an API token that has an agent name, including the short-lived token the in-app assistant mints for each chat turn (agent name `ai-assistant`). That turn token is owned by the person who sent the message and carries only their abilities and IAM policies, so the mode below narrows what the assistant may do on their behalf, never widens it. Agent tokens can only be created by a signed-in person, never by another token.

AI control does not govern:

- people signed in with a session,
- API tokens that have no agent name (they are limited only by their abilities and IAM policies).

<Warning>
Give every automation or AI client token an agent name when you create it. Otherwise this switch cannot see it.
</Warning>

## Which mode should I pick?

| Mode | What an agent may do |
| --- | --- |
| `off` | Nothing. Every request answers 403 "agent access is disabled by an administrator". |
| `observe` | The `read` ability only, in any environment. No secrets, no changes. |
| `operate` | `read`, `read:sensitive`, `write` and `deploy`. Never `root`, never `write:sensitive` (secrets, backups, instance settings). On an app or database, only if its environment kind is allowed. |
| `admin` | Any ability the token holds, with the same environment limit. Needs `APP_EXPERIMENTAL=ai-control`. Without the flag it behaves as `operate`. |

Rules that hold in `operate` and `admin`:

- An agent can never approve a deploy approval, a pipeline approval or a preview approval. A person must.
- An agent can never change AI control settings or revoke tokens.
- Moving or deploying into a protected environment still creates an approval that a person decides.

The environment limit is a list of kinds: `dev`, `test`, `uat`, `production`, `preview`, `custom`. The default allowed list is `dev`, `test`, `uat` and `preview`. A resource with no environment counts as kind `custom`, which is not allowed by default.

## How do I set the mode?

<Tabs>
<Tab title="Dashboard">

Go to Settings, AI control. Pick a mode and the allowed kinds. **Pause all agents** sets the mode to `off` in one click.

</Tab>
<Tab title="CLI">

```bash
levelrail-cli ai-control status
levelrail-cli ai-control set --mode operate --env-kinds dev,test,uat,preview
```

`--env-kinds` is optional: leave it out and the current list is kept. `--mode` is required.

To let agents act on resources with no environment, add `custom`:

```bash
levelrail-cli ai-control set --mode operate --env-kinds dev,test,uat,preview,custom
```

</Tab>
</Tabs>

## How does an AI agent sign in as itself?

An agent can ask for its own identity instead of borrowing a person's login. A person approves it and chooses what it may do. It is off until an administrator turns on `agent.sign_in_enabled` (Settings > Runtime settings).

1. The agent runs:

   ```bash
   levelrail-cli agents login --name coder --client codex --json
   ```

   The first output line is JSON with a link and an 8 character code. The agent shows both to its person and waits.
2. A signed-in person opens the link (or Settings > Agents, then **Enter a code**), checks the code, the self-declared client, the address the request came from and a warning when it is another network, then picks abilities and a lifetime and approves or denies.
3. On approval the agent receives its own agent identity and token, saved under the CLI profile `agent-<name>`. The person who approved is its sponsor.

What keeps it safe:

- Only a person with a real browser session can review or approve. API tokens, agents and sessions opened from a token are refused, so an agent can never approve another agent.
- The grant can never exceed what the approver holds, and `root`, `write:sensitive` and secret reveal are never granted. The agent's abilities shrink with its sponsor and are checked again on every request. It has no production reach until a second admin approves it.
- Codes are stored as keyed hashes and never listed. Unknown codes count against the approver (`agent.sign_in_approver_misses_per_hour`), starts are limited per address and in total.
- `agent.sign_in_approvers` set to `admins` limits approval to administrators.
- Requests, approvals, denials and pickups are written to the audit log as `agent.sign_in.requested`, `agent.sign_in.approved`, `agent.sign_in.denied` and `agent.sign_in.redeemed`, without codes or tokens.

| Method | Path | Who |
| --- | --- | --- |
| `POST` | `/api/v1/agents/sign-in/start` | anyone, rate limited |
| `POST` | `/api/v1/agents/sign-in/token` | the agent, with its device code |
| `GET` | `/api/v1/agents/sign-in/requests` | signed-in session |
| `GET` | `/api/v1/agents/sign-in/requests/{user_code}` | signed-in session |
| `POST` | `/api/v1/agents/sign-in/requests/{user_code}/approve` | signed-in session, `{"abilities": [...], "expires_in_days": N}` |
| `POST` | `/api/v1/agents/sign-in/requests/{user_code}/deny` | signed-in session |

## How do I revoke every agent token?

```bash
levelrail-cli ai-control revoke-agents --yes
```

This revokes every token that has an agent name and reports how many. The in-app assistant's per-turn tokens are skipped: each one is already revoked when its turn ends. Set the mode to `off` to stop the assistant instead.

## Defaults and upgrades

- A fresh instance starts in `off`. The in-app assistant needs a mode set before it works.
- An instance that already had live agent tokens when it was upgraded starts in `operate`, so existing agents keep working.

## How do I see what an agent did?

Every request an agent makes that this switch refuses is written to the audit log with the agent name and the reason. Changes to the setting and token revocations are audited too. Requests from the in-app assistant also record `on_behalf_of`, the person whose chat turn made them. To see one agent:

```bash
levelrail-cli audit-log --agent my-agent
```

The AI control page also links to the audit log filtered by agent.

## What did each agent do this week?

The report sums, per agent, what was changed, held for approval, refused, failed and undone, and what it touched. The default window is 7 days, at most 90.

```bash
levelrail-cli agent-activity report --days 7
```

The same table is at the top of **Agent activity** on the audit log page, and at `GET /api/v1/agent-report?days=7` (root ability). Undone means a deploy that was later rolled back, or a delete that was later restored.

## How does MCP react to the mode?

The MCP server reads the mode each time a client asks for its tool list, and hides what the mode would refuse, but only when its own token is an agent: `off` shows only `ai_control_status`, `observe` shows read tools, `operate` and `admin` show everything. A token with no agent name is not governed by this switch, so its tool list is never trimmed. This only tidies the list. The control plane enforces the mode whatever the client does.

## What do the agent error messages mean?

| Message | Meaning |
| --- | --- |
| `agent access is disabled by an administrator` | The mode is `off`. |
| `agent access is limited by the current AI control mode` | The mode does not allow this ability, for example a write in `observe` or `root` in `operate`. |
| `agent access is not allowed in this environment` | The resource's environment kind is not in the allowed list. |
| `agents cannot decide approvals, a human must` | Approvals always need a person. |
| `agents cannot change AI control settings` | Only a person with `root` can change the switch. |

## Can I narrow what agents change?

Three runtime settings, all off by default, all enforced by the server. Agents cannot change them. For read only access use the `observe` mode above.

| Setting | Effect |
| --- | --- |
| `agent.write_scope` | `all` (default) or `projects`. With `projects`, a change passes only for an app, database or project route inside a listed project. Creating apps and instance wide changes are refused. |
| `agent.write_projects` | Project ids for that scope. Empty means no writes. |
| `agent.destructive_approval` | Deletes, rollbacks, stops, restores, prunes and similar requests wait for the agent's owner or an admin. One approval runs the same request once. Unanswered requests expire and never run. |

```bash
levelrail-cli settings runtime set agent.destructive_approval true
```

A held request answers `202` with an `approval_id`. The CLI and MCP server report it as not executed: approve it, then send the same request again.

### Does an approval still count if the app changed?

No. A held request about an app records the app's state: image, variables, secrets, domains, replicas, placement, stopped state, settings, Git source and Compose file. Only keyed digests are kept, not values.

- If the app changes before a person decides, approving is refused with `409 plan_stale`. The message names what moved, and the agent must send the request again.
- If it changes after the approval and before the retry, the retry is not run. It answers `409 plan_stale` with the moved parts and a new `approval_id`.
- If the app's secrets or variables cannot be read, the request is refused instead of held.
- A request that is not about an app has no state check, and the approval says so. A held promote checks the source app only, not the target.

## API

| Method | Path | Ability |
| --- | --- | --- |
| `GET` | `/api/v1/settings/ai-control` | `read` |
| `PUT` | `/api/v1/settings/ai-control` | `root` |
| `POST` | `/api/v1/settings/ai-control/revoke-agent-tokens` | `root` |

`GET` also reports `caller_is_agent`, whether the token making the request is an agent. `PUT` takes `{"mode": "...", "allowed_env_kinds": [...]}` and answers 400 for `admin` unless the `ai-control` flag is on.

## Next steps

<CardGroup cols={2}>
<Card title="AI assistant integration" href="/ai-assistant">

Scope an API token for an MCP client or an AI agent.

</Card>
<Card title="Working with AI agents" href="/agents">

Build an agent that deploys and monitors your apps.

</Card>
</CardGroup>
