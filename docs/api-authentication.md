---
title: "API authentication: tokens and abilities"
description: Create a scoped API token, send it as a bearer credential from curl or the CLI, choose its abilities, and set its expiry and revocation.
"og:url": "https://docs.levelrail.com/api-authentication"
---

Every `/api/v1` route except the public ones (such as `/healthz`) expects a bearer token. A token carries its own abilities, so a script or CI job gets only what it needs. This guide covers creating one, sending it, and managing its lifetime. For how roles, IAM policies and sessions fit together, see [Identity and access](/identity-and-access).

## Prerequisites

- **A signed-in operator account** on your control plane, with the rights to create tokens. Token creation (`POST /api/v1/auth/tokens`) is session only: a bearer token cannot mint or revoke another token.
- **The control plane URL**, exported as `LEVELRAIL_API_URL` (see [API getting started](/api-getting-started)).
- **The `levelrail-cli`** if you want the CLI path. It is optional for the other examples.

## Steps

<Steps>
  <Step title="Pick the abilities the client needs">
    Abilities are the flat vocabulary a token carries. The CLI also accepts `signin:approve` for sign-in approval tokens, which this guide does not cover. Start narrow and add more only when a call is refused.

    | Ability | What it allows |
    | --- | --- |
    | `read` | Read resources. |
    | `read:sensitive` | Read sensitive fields. |
    | `write` | Change resources. |
    | `write:sensitive` | Change sensitive fields. |
    | `deploy` | Start deploys. |
    | `root` | Full access. Avoid it for automation. |

    The route table in the [API reference](/api-reference) lists the ability each route needs.
  </Step>
  <Step title="Create the token">
    Create it once in the dashboard, or from the CLI. The plaintext is shown once, at creation. Later reads show only metadata.

    <Tabs>
      <Tab title="Dashboard">
        Open **Settings > API tokens**, choose **Create token**, name it, pick the abilities and an expiry, then copy the token before you leave the page. The same dialog has ready-to-paste curl, CLI, Python and Go commands that list your apps, filled in with your server address. They read the token from `LEVELRAIL_TOKEN`.
      </Tab>
      <Tab title="CLI">
        ```sh
        levelrail-cli tokens create \
          --name "ci-web" \
          --abilities "read,deploy" \
          --expires-in-days 90
        ```

        The command asks for your username and password, because creating a token is a session-only action. `--abilities` defaults to `read` when you omit it. `--expires-in-days` defaults to 90 when you omit it.
      </Tab>
    </Tabs>
  </Step>
  <Step title="Send the token">
    Send it as `Authorization: Bearer <token>`. Each client has its own way to supply it.

    <Tabs>
      <Tab title="curl">
        ```sh
        curl -fsS \
          -H "Authorization: Bearer $LEVELRAIL_TOKEN" \
          "$LEVELRAIL_API_URL/api/v1/auth/whoami"
        ```
      </Tab>
      <Tab title="CLI">
        The CLI reads the token from the first of these that is set: `--token`, `LEVELRAIL_TOKEN`, `APP_API_TOKEN`, then the saved profile. For CI, export `LEVELRAIL_TOKEN` and skip the interactive login.

        ```sh
        export LEVELRAIL_TOKEN="<your token>"
        levelrail-cli auth whoami
        ```

        For a person at a terminal, `levelrail-cli auth login --device` approves the login in the dashboard and saves the credentials under `~/.config/levelrail-cli/credentials`.
      </Tab>
    </Tabs>
  </Step>
  <Step title="Check what the token can do">
    List the tokens on your account to see their abilities and expiry. The list never shows a secret. The route is `GET /api/v1/auth/tokens`. It answers a signed-in session, or a bearer token that holds `root`. A narrower token is refused, so use the CLI or the dashboard for a routine check.

    <Tabs>
      <Tab title="Dashboard">
        Open **Settings > API tokens** to see every token, its abilities and when it expires.
      </Tab>
      <Tab title="CLI">
        ```sh
        levelrail-cli tokens list
        ```
      </Tab>
    </Tabs>
  </Step>
  <Step title="Plan expiry and revocation">
    Give automation a finite lifetime and mint a replacement before the old token lapses. The API field is `expires_in_days`. Omitting it or sending `0` applies the instance default lifetime (90 days unless the security policy sets another). A token that never expires needs `no_expiry` set to true, which is for `root` only, cannot be combined with `expires_in_days`, and is refused when the security policy caps token lifetime. To retire a token now, revoke it. Revoking (`DELETE /api/v1/auth/tokens/{id}`) is a session action, so a bearer token cannot revoke itself or another token.

    <Tabs>
      <Tab title="Dashboard">
        Open **Settings > API tokens**, find the token and revoke it.
      </Tab>
      <Tab title="CLI">
        ```sh
        levelrail-cli tokens revoke <token-id>
        ```
      </Tab>
    </Tabs>
  </Step>
</Steps>

<Note>
Narrowing a token does not need a new token. Attach an IAM policy to the token to allow or deny one resource, such as a single app. An explicit `Deny` always wins. See [Identity and access](/identity-and-access).
</Note>

<Warning>
A `root` token can do anything your account can. Do not store one in CI. Mint a token with only the abilities the job uses.
</Warning>

<Warning>
Never put a token in a URL, a repository, a shell history or a log line. Keep it in an environment variable or your secret store. If it leaks, revoke it first, then mint a replacement.
</Warning>

## Next steps

- [Token expiry and rotation](/token-expiry-and-rotation): how Levelrail warns before a token expires and how to rotate it without breaking the caller.
- [Identity and access](/identity-and-access): roles, abilities, IAM policies and the audit log.
- [Access control](/access-control): roles, environment grants and policy templates.
- [API recipes](/api-recipes): list apps, deploy, read domains and DNS records, and check health.
- [Developers](/developers): the API, CLI and MCP server, with retries and paging.
