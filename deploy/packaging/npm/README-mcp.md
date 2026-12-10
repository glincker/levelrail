# levelrail-mcp

<p align="center"><img src="https://raw.githubusercontent.com/glincker/levelrail/main/docs/assets/brand/social/github-social-1280x640-light.jpg" alt="Levelrail: a lightweight, self-hosted deployment platform" width="720"></p>

Levelrail MCP server: let Claude Code, Cursor and other AI coding agents deploy and manage apps on [Levelrail](https://levelrail.com), an open source self-hosted PaaS. It wraps the REST API of your own Levelrail instance so an MCP client can list, inspect and manage your deployments. There is no hosted endpoint: you run it yourself with an API token from your instance.

```
APP_API_URL=https://levelrail.example.com APP_API_TOKEN=<token> npx -y levelrail-mcp
```

Claude Code, starting in read-only mode:

```sh
claude mcp add --env APP_API_TOKEN='<your API token>' --env APP_API_URL=https://levelrail.example.com \
  --transport stdio levelrail -- npx -y levelrail-mcp --mode read-only
```

Create the token with `levelrail-cli tokens create --name coding-agent --abilities read,deploy`. Configs for other agents: [coding agent setup](https://docs.levelrail.com/coding-agents).

It speaks MCP over stdio by default. `APP_API_URL` is your control plane URL and `APP_API_TOKEN` an API token you created there. Read-only and write modes, toolsets and the optional HTTP transport are described in the [AI assistant docs](https://docs.levelrail.com/ai-assistant).

[Docs](https://docs.levelrail.com) &middot; [GitHub](https://github.com/glincker/levelrail) &middot; [Live demo](https://demo.levelrail.com)

Apache 2.0.
