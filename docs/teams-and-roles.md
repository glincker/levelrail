---
title: "Teams and roles"
description: "Teams own projects, environments, apps and databases. Four roles (owner, admin, developer, viewer), invitations, team scoped API tokens, protected environments."
"og:url": "https://docs.levelrail.com/teams-and-roles"
---

A team owns projects. Each project owns its environments, and every app and database filed under a project belongs to that project's team. Two teams on one instance cannot see or change each other's apps, databases, domains, secrets, logs, deploys, tokens or team audit trail.
## The model

| Object | Belongs to |
| --- | --- |
| Team | the instance |
| Project | one team |
| Environment | one project (shared Dev, Test, UAT and Production environments belong to the instance) |
| App, database | one project, so one team |

An app or database with no project belongs to the default team. Upgrading an existing install creates the default team, files every existing project under it, and adds every existing user to it, so nothing changes until you create a second team.

The default team is the instance itself. Its members keep instance wide pages (nodes, settings, templates) under their own abilities, exactly as before. Instance admins (users with the `root` ability) see every team.

## Roles

There are four roles. Each maps onto the same abilities that API tokens and IAM policies use, so one engine decides every request.

| Role | Can |
| --- | --- |
| Owner | everything an admin can, plus rename or delete the team and transfer ownership |
| Admin | deploy anywhere, including protected environments; manage members and invitations |
| Developer | deploy, edit env vars and secrets, read logs; not in protected environments |
| Viewer | read apps, databases, logs and deploys; change nothing |

Admins can invite and manage developers and viewers. Only owners assign or remove admins and owners. A team always keeps at least one owner: removing, demoting or leaving as the last owner is refused until ownership is transferred. To remove someone from every team and end all their access at once, [offboard them](/identity-and-access#offboard-a-person).

In the default team, a member's abilities are still set on the Users page; changing their team role there also sets their abilities to that role's.

## Protected environments

Mark an environment protected (Settings, Environments, or `levelrail-cli apps environments update <id> --protected=true`). In a protected environment a developer cannot deploy, restart, roll back or change env vars; an admin or owner can. Deploys into a protected environment can also wait for approval: an admin or owner approves them from **Approvals**.

## Invitations

Invite by email or by link. A link invite has no email and works once, for whoever opens it first. Every invite expires: the default is 7 days, the `teams.invite_ttl` setting (seeded by `APP_TEAM_INVITE_TTL`, a duration such as `168h`) sets the instance maximum, and a shorter expiry can be set per invite. A pending invite stops working when the person who sent it could no longer send it.

An invite with an email address is also mailed when email is set up and a signed-in person creates it. API tokens never send mail. An address that already has a pending invite to the same team is not mailed again. The runtime settings `teams.invite_mail_per_recipient_day` (default 3) and `teams.invite_mail_per_team_day` (default 50) cap the emails per day. When no email goes out, the invite still exists: copy its link instead.

Someone who is signed in joins with their account. Anyone else creates an account that belongs to the invite's team only. An invite is spent before the account is created, so a replayed or raced link can never add a second person.

## Invite several people to the platform

On **Settings, Users**, **Invite member** also takes a list: paste addresses separated by commas, spaces or lines and pick one role for all of them. Invalid lines are named and not sent, duplicates are sent once, and people who are already members or have a waiting invite are skipped. The button shows how many invites will be created.

Invites are sent one at a time, so keep the page open. If an address gets no answer, **Check and retry** reads the pending list before sending again. Each link is shown only once: use **Copy all links** before closing. Creating an invite does not confirm that its email arrived, and without email setup you share the links yourself.

## Dashboard

- Settings, Teams lists your teams, members, roles, invitations and the team audit trail.
- The header switcher narrows every list to one team and, optionally, one project. It only ever narrows: you never see more than your roles allow.
- Your role in the selected team shows as a badge next to the switcher.
- A page you cannot open tells you why and links to Teams and back to the dashboard.

### Finding members and invites

The team members list has a search and a role filter, and pending invitations show when they expire. On the platform users list, **Export CSV** downloads email, name, role, abilities, sign-in methods, last sign-in and status.

## CLI

```bash
levelrail-cli teams list
levelrail-cli teams create "Payments"                 # instance admins
levelrail-cli teams invites create org_xxx --role developer --email dev@example.com
levelrail-cli teams invites create org_xxx --role viewer        # link invite
levelrail-cli teams invites accept <token>
levelrail-cli members list org_xxx
levelrail-cli members set-role org_xxx user_xxx admin
levelrail-cli members remove org_xxx user_xxx
levelrail-cli members leave org_xxx
levelrail-cli teams transfer org_xxx user_xxx
levelrail-cli teams roles
levelrail-cli teams events org_xxx
```

Scope any command to a team or project:

```bash
levelrail-cli --team org_xxx apps list
levelrail-cli --project proj_xxx --team org_xxx apps list
levelrail-cli teams use org_xxx --project proj_xxx   # saved per profile
levelrail-cli teams use                              # clear
```

`APP_TEAM` and `APP_PROJECT` do the same from the environment. Precedence is flag, then environment, then the saved context. `--project` before the command name scopes the request; after it, a command's own `--project` flag keeps its meaning.

## Team scoped tokens

A token can be limited to one team, optionally one project, and a role no higher than yours:

```bash
levelrail-cli tokens create --name ci --abilities read,deploy \
  --scope-team org_xxx --scope-project proj_xxx --scope-role developer
```

A scoped token sees only that team (or project), cannot reach instance wide routes, and its abilities cannot exceed the role. The same fields are on `POST /api/v1/auth/tokens` as `team_id`, `project_id` and `team_role`.

## API

| Route | Who |
| --- | --- |
| `GET /api/v1/teams` | any member; lists the caller's teams |
| `POST /api/v1/teams` | instance admins |
| `GET, PATCH, DELETE /api/v1/teams/{id}` | members; rename and delete need owner |
| `GET /api/v1/teams/{id}/members` | members |
| `PUT, DELETE /api/v1/teams/{id}/members/{user}` | admins and owners |
| `DELETE /api/v1/teams/{id}/members/me` | the member leaving |
| `POST /api/v1/teams/{id}/transfer` | owners |
| `GET, POST /api/v1/teams/{id}/invites`, `DELETE .../invites/{invite}` | admins and owners |
| `POST /api/v1/team-invites/accept` | the invite token holder |
| `GET /api/v1/teams/{id}/events` | admins and owners |

The `X-Scope-Team` and `X-Scope-Project` headers (or the dashboard's `scope_team` and `scope_project` cookies) narrow any list.

## How isolation is enforced

- Every `/apps/{name}` and `/databases/{name}` route resolves the resource's team before its handler runs. Another team's resource answers 404, so its existence does not leak.
- Every `/projects/{id}`, `/environments/{id}`, `/organizations/{id}`, `/teams/{id}` and `/deploy-approvals/{id}` route checks the owning team the same way.
- Lists (apps, databases, deploys, approvals, domains, usage, traffic, attention, projects, environments and their counts) filter by the same rule.
- A member of only non-default teams gets 403 on every instance wide route not reviewed for teams. New routes start closed.
- Creating or moving an app or database into a project checks your role in that project's team; a non-default team member must name a project.
- A generated test drives every route as every role against another team and fails on anything but 403 or 404.

## What teams do not cover yet

- Template deploys, imports and other instance wide create flows stay with instance members; team members create apps and databases directly.
- Instance notification channels and web push stay instance wide; team members cannot enroll in web push.

## Organization profile and home

An organization has a display name, an optional slug (3 to 40 characters: lowercase letters, digits and single hyphens; the default organization has none), a description and an avatar. Org admins change them with `PATCH /api/v1/organizations/{id}` (also `PATCH /api/v1/teams/{id}`) or the CLI:

```
levelrail-cli orgs rename <org> <name>
levelrail-cli orgs set-slug <org> <slug>
levelrail-cli orgs set-description <org> <text>
levelrail-cli orgs avatar set <org> <file.png>
levelrail-cli orgs avatar rm <org> --yes
levelrail-cli orgs show <org> [--json]
```

Avatars are PNG or JPEG, checked from the header, decoded and stored as PNG. The size limit is the runtime setting `orgs.avatar_max_bytes` and the largest side is `orgs.avatar_max_dimension`. `GET /api/v1/organizations/{id}/summary` returns counts, failing apps and the latest activity; `GET .../activity?cursor=` pages the rest. Members only; others get 404.

## Related pages

- [Projects, organizations, and environments](/projects-and-organizations) covers how apps are grouped.
- [Audit log](/audit-log) records role and membership changes.
- [OAuth and OIDC single sign-on](/sso-oidc) covers external login.

## Time-boxed role grants

`PUT /api/v1/users/{id}/role` accepts `expires_in` (a duration such as `8h`) and a `step_up` password proof. In the CLI use `levelrail-cli users role set <user> <role> --expires 8h` (or an RFC3339 time); in the dashboard pick a duration in **Change role**. The user list and each [access review](/compliance-evidence) show when a temporary role ends. The user holds the role until the time is up, then returns to the role they had before. The longest grant is the runtime setting `security.role_grant_max_duration` (default 720h). Expiry is checked on every authenticated request, so a signed-in session loses the access at once, not at the next sweep. Granting, expiring and ending a grant early each write an audit row (`role.grant_timed`, `role.grant_expired`, `role.grant_revoked`). A later permanent assignment cancels the grant. A user with no current role cannot receive one (`role_grant_no_prior_role`).

## Passkey required roles and signed commits

Two settings tighten access beyond roles. Both are live settings (Settings, Runtime settings, or `levelrail-cli settings runtime set`).

```bash
levelrail-cli settings runtime set security.passkey_required_roles admin:operator
levelrail-cli settings runtime set security.webhook_require_signed_commits true
```

- `security.passkey_required_roles` is a colon separated list of role names (admin, operator, viewer). A user in a listed role who has no registered passkey can only reach passkey enrollment and sign out until one is registered. Empty turns the rule off. Roots follow a separate root passkey rule, and SAML sign-ins are exempt.
- `security.webhook_require_signed_commits` (off by default) makes a git push webhook deploy only a commit the git host reports as signature verified. Only Gitea and Forgejo send that flag today. With the setting on, GitHub and GitLab pushes are ignored, so leave it off for those hosts.

**Status and limits.** The role grant expiry, the passkey rule and the signed commit check are covered by unit tests, including the denial paths. They have not been run end to end on a real host. Tracked in [issue 1851](https://github.com/glincker/levelrail/issues/1851).
