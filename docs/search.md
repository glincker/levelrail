---
title: "Unified search"
tag: "Beta"
description: One search over apps, databases, nodes, domains, templates, settings and actions, filtered by what you are allowed to see.
"og:url": "https://docs.levelrail.com/search"
---

Search finds apps, static sites, scheduled tasks, databases, nodes, domains, deployments, templates, projects, environments, tags, settings pages and actions in one box. It works from the API, the CLI and the MCP server, and the dashboard command palette reads the same endpoint.

Search also finds pipelines, uptime monitors, alert rules and incidents by name, within what you are allowed to see. In a project's search, app and database names match too.

## Query syntax

Scopes narrow the result, everything else is free text. Free text matches any part of a name, so `rapd` still finds `rapid-worker`.

| Scope | Meaning |
| --- | --- |
| `app:NAME` | Only things that belong to an app whose name contains NAME |
| `env:NAME` | Only things in an environment |
| `tag:NAME` | Only apps with a tag |
| `node:NAME` | Only things on a node |
| `kind:KIND` | One kind: app, database, node, domain, template, project, environment, tag, deployment, setting, doc, action, external-app, volume, certificate, backup-target, tailscale, env-var, static-site, scheduled-task |

Example: `env:prod kind:app api` lists production apps with `api` in the name.

A static site is found by its name or domain, and its domains are listed under `kind:domain`. You see exactly the sites you see in the static site list. A scheduled task is found by its name only: its command, URL and output are never indexed, and unnamed and one-off tasks are left out.

## Actions

An action is something you can do to an app or database: deploy, restart, open logs, rollback, stop, start, diagnose, add a domain, restart, stop, start or back up a database, back up an app's data, open a terminal, protect everything, invite a teammate, connect a Git provider. `search kind:action restart api` returns the Restart action for every app whose name matches `api` and that you may deploy, and nothing else. Each action hit carries the ability it needs, whether it asks to confirm, and the matching `cli` command where one exists. Search lists actions and never runs them.

## Natural queries

A sentence such as `restart api`, `failed deploys yesterday` or `add shop.example.com to web` is read into a verb, kind, state, time range and names. It works in the dashboard languages: pass `locale` (the CLI reads it from your shell) and `tz` (an IANA zone, UTC when empty or unknown) so that `today` means your day. A plain name is searched as typed, and so is anything over 500 bytes.

The response then has `interpretation`: `verb`, `object_kind`, `object`, `state`, `since`, `until`, `intent_ref` and `parts`. Each part has `type`, `value` and `without`, the query to run when you remove it. A query with an action verb such as start or stop returns no resource actions for other verbs.

When the sentence points at one thing you may use, `intent_ref` names it and it is the first hit. Apart from actions this can be `page:deployments` (with status, app and environment filters), `page:add-domain` or `page:database-logs:NAME`. Page refs are built per query, so do not send them to the usage route. Two equally good targets give no intent, and the ranked hits list both.

On an app or database page the dashboard sends the optional `context` parameter (`app:NAME` or `database:NAME`). It is used only when the query has a verb and names nothing, so `restart`, `logs` or `add domain` mean that resource. It is checked like any hit: a resource you cannot see behaves exactly like one that does not exist. When it supplied the target, `interpretation.context` repeats it and the palette shows a chip you can remove.

## What you can see

Every hit is checked against your own access before it is ranked, with the same rules the rest of the API uses: IAM policies and denies, environment visibility, team scoping and the ability a route needs. A token that cannot see an app gets no hit for it, no action on it, and no domain, deployment or tag that would reveal it. Nodes appear only to callers who may list nodes. Members of a non-default team can search too: they see their own team's apps, databases, projects and environments, plus templates and help pages. Tags and settings pages are instance wide, so tenants never get those hits.

## Ranking

The intent hit, if any, comes first. The rest rank by how well the text matches (exact, prefix, words, anywhere, typo), weighted by kind (apps and databases lead), with a boost for hits you opened often and lately. Usage is per person, and the weights and boost are `search.*` runtime settings.

## Saved searches

Save a query under a name and find it again by searching for the name. Saved searches are private to you. Saving needs write access, so a read-only token can search but cannot save.

```
levelrail-cli search saved add prod-apis env:prod kind:app
levelrail-cli search saved list
```

## When nothing matches

An empty result carries `alternatives`, each with `type` and `query`: `closest` swaps a mistyped word for the nearest name, `fewer_words` drops the word that stopped the match, and `logs` offers log search when the text looks like an error. They follow the same access rules as hits, so a name you cannot see is never suggested. The CLI prints them under "did you mean" as commands to run, and error text as `levelrail-cli logs find --q`. The palette lists them first and keeps the docs, settings and assistant rows last. The assistant row shows only while the assistant is switched on.

## Command palette

`Cmd+K` (or `Ctrl+K`) opens the palette, which searches through this service instead of downloading lists. Opening it sends no search request; typing sends one, 100 ms after you pause.

- The intent hit is shown first and selected. The parts of a sentence show as chips; removing one searches again without it. Nothing runs on its own.
- Results are grouped by kind in relevance order, four per group (six for actions) with a "Show all" row to expand.
- Type `app:web ` or `env:prod ` and the finished scope becomes a chip. Backspace on empty text removes the last chip, and typing `ap` or `app:we` offers completions.
- Actions are only the ones the API returned for you. Enter runs one, and those that change something (deploy, restart, rollback, stop, start, back up) ask to confirm first, in the palette or on the page it opens. Tab or `Cmd+Enter` is the secondary action: logs for an app, a new tab for anything else.
- Recent searches and saved searches show when the box is empty. "Save search" stores the current query, and the cross on a saved row deletes it.
- If search is down the palette says so, offers Retry and keeps the built-in navigation commands working.
- The settings page search box uses `kind:setting` through the same endpoint, so it also finds settings by their search keywords.

## API

| Route | Purpose |
| --- | --- |
| `GET /api/v1/search?q=&kind=&limit=&cursor=&locale=&tz=&context=` | Ranked, paged hits |
| `GET /api/v1/search/suggest?q=` | Scope completions and top titles |
| `GET /api/v1/search/saved` | Your saved searches |
| `POST /api/v1/search/saved` | Save one (`name`, `query`) |
| `DELETE /api/v1/search/saved/{id}` | Remove one |
| `POST /api/v1/search/usage` | Record that you opened a hit (`ref`) |

The index refreshes within a couple of seconds of any change made through the API and fully every minute, so a hit can lag a change made outside the API by up to a minute. Measured latency at 1000 apps is in [benchmarks](/benchmarks).

Each hit carries `title_spans`, the character ranges of the title that matched (counted in Unicode code points), so clients highlight exactly what the server matched, including typo matches.

`GET /api/v1/apps?q=` uses the same ranking: exact and prefix names first, typos tolerated, and apps the caller cannot read are never counted. Until the index has been built, or when nothing ranks, the list falls back to a plain substring match on name and image. `limit`, `offset` and `X-Total-Count` behave as before.

The MCP tools `search` and `search_actions` run the same search and only list what the token may see. An action hit tells an agent what to run: `mcp_tool` is the exact tool name, `mcp_args` the arguments already filled in (the target `name`), and `mcp_needs` the inputs it must still supply, for example `image` for `deploy_app`. An empty `mcp_tool` means no tool exists for that action, so use the hit's `href`.
