---
title: "API authentication: tokens and abilities"
description: Create a scoped API token, send it as a bearer credential from curl, the CLI or the TypeScript SDK, choose its abilities, and set its expiry and revocation.
"og:url": "https://docs.levelrail.com/api-authentication"
---

Every `/api/v1` route except the public ones (such as `/healthz`) expects a bearer token. A token carries its own abilities, so a script or CI job gets only what it needs. This guide covers creating one, sending it, and managing its lifetime. For how roles, IAM policies and sessions fit together, see [Identity and access](/identity-and-access).

## Prerequisites

- **A signed-in operator account** on your control plane, with the rights to create tokens. Token creation is session only: a bearer token cannot mint or revoke another token.
- **The control plane URL**, exported as `LEVELRAIL_API_URL` (see [API getting started](/api-getting-started)).
- **The `levelrail-cli`** if you want the CLI path. It is optional for the other examples.

## Steps

<Steps>
  <Step title="Pick the abilities the client needs">
    Abilities are the flat vocabulary a token carries. Start narrow and add more only when a call is refused.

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
    Create it once in the dashboard, or from the CLI. The plaintext is shown exactly once, at creation. Later reads show only metadata.

    <Tabs>
      <Tab title="Dashboard">
        Open **Settings > API tokens**, choose **Create token**, name it, pick the abilities and an expiry, then copy the token before you leave the page.
      </Tab>
      <Tab title="CLI">
        ```sh
        levelrail-cli tokens create \
          --name "ci-web" \
          --abilities "read,deploy" \
          --expires-in-days 90
        ```

        The command asks for your username and password, because creating a token is a session-only action. `--abilities` defaults to `read` when you omit it.
      </Tab>
      <Tab title="TypeScript SDK">
        Creating a token is a session action, so do it in the dashboard or the CLI and store the result. The SDK only sends a token it is given.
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
      <Tab title="TypeScript SDK">
        ```ts
        import { Levelrail } from "./sdk/typescript/src/index.ts";

        const lr = new Levelrail({
          baseUrl: process.env.LEVELRAIL_API_URL,
          token: process.env.LEVELRAIL_TOKEN,
        });

        console.log(await lr.call("handleWhoami"));
        ```

        When `token` is omitted the SDK falls back to `LEVELRAIL_TOKEN`.
      </Tab>
    </Tabs>
  </Step>
  <Step title="Check what the token can do">
    List the tokens on your account to see their abilities and expiry. The list never shows a secret. Listing through the API with a bearer token needs a token that holds `root`, so use the CLI or the dashboard for a routine check.

    <Tabs>
      <Tab title="Dashboard">
        Open **Settings > API tokens** to see every token, its abilities and when it expires.
      </Tab>
      <Tab title="CLI">
        ```sh
        levelrail-cli tokens list
        ```
      </Tab>
      <Tab title="TypeScript SDK">
        ```ts
        console.log(await lr.tokens.listTokens());
        ```

        This call succeeds only with a `root` token. A narrower token gets an error.
      </Tab>
    </Tabs>
  </Step>
  <Step title="Plan expiry and revocation">
    Give automation a finite lifetime and mint a replacement before the old token lapses. The expiry field is `expires_in_days`, where `0` means no expiry. To retire a token now, revoke it. Revoking is a session action, so a bearer token cannot revoke itself or another token.

    <Tabs>
      <Tab title="Dashboard">
        Open **Settings > API tokens**, find the token and revoke it.
      </Tab>
      <Tab title="CLI">
        ```sh
        levelrail-cli tokens revoke <token-id>
        ```
      </Tab>
      <Tab title="TypeScript SDK">
        Revoke from the dashboard or the CLI. The SDK exposes the revoke operation as `lr.tokens.revokeToken`, but a bearer token is refused for it.
      </Tab>
    </Tabs>
  </Step>
</Steps>

<Note>
Narrowing a token does not need a new token. Attach an IAM policy to the token to allow or deny one resource, such as a single app. An explicit `Deny` always wins. See [Identity and access](/identity-and-access#iam-policies-allow-deny-over-a-resource).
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
