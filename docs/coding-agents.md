---
title: "Set up your coding agent"
description: "MCP config and a paste-ready deploy prompt for Claude Code, Cursor, Codex, Gemini CLI, GitHub Copilot, Windsurf, Cline, Zed and Grok."
"og:url": "https://docs.levelrail.com/coding-agents"
---

If your agent can run shell commands, start with the [CLI guide for coding agents](/coding-agents-cli). MCP is the other way in: every agent here talks to Levelrail through the same MCP server, `levelrail-mcp`. Two steps: add the config, then paste the prompt.

## Before you start

Create a token that can read and deploy, and nothing else:

```sh
levelrail-cli tokens create --name coding-agent --abilities read,deploy
```

The configs below start in `read-only` mode, so the agent can look but not act. When you want it to deploy, change `read-only` to `standard`. [Connect an AI assistant safely](/mcp-safe-setup) explains what each scope allows. Keep config files that hold a token out of git.

## Deploy prompt

Paste this into any agent below once the server is connected:

```text
Use the levelrail MCP tools. First run whoami and list_apps and tell me what you can see.
Then deploy this repository to Levelrail: say which port it listens on and which environment
variables it needs, and show me the plan before you deploy. Ask me before any change that is
not a deploy. After the deploy, check the status and logs and report anything that fails.
Do not write any token or password to a file or into this chat.
```

No Levelrail server yet? [Install it with your agent](/install-with-ai-agent).

## Claude Code

<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/claude/default.svg" alt="Claude Code" width="32" height="32" noZoom />

Run this in your project. It writes the entry for you; use `--scope user` for every project.

```sh
claude mcp add --env APP_API_TOKEN='<your API token>' --env APP_API_URL=https://levelrail.example.com \
  --transport stdio levelrail -- npx -y levelrail-mcp --mode read-only
```

## Cursor

<img className="block dark:hidden" src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cursor/light.svg" alt="Cursor" width="32" height="32" noZoom />
<img className="hidden dark:block" src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cursor/dark.svg" alt="Cursor" width="32" height="32" noZoom />

`.cursor/mcp.json` in the project, or `~/.cursor/mcp.json` for every project.

```json
{
  "mcpServers": {
    "levelrail": {
      "command": "npx",
      "args": ["-y", "levelrail-mcp", "--mode", "read-only"],
      "env": {
        "APP_API_TOKEN": "<your API token>",
        "APP_API_URL": "https://levelrail.example.com"
      }
    }
  }
}
```

## Codex

<img className="block dark:hidden" src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/codex/light.svg" alt="Codex" width="32" height="32" noZoom />
<img className="hidden dark:block" src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/codex/dark.svg" alt="Codex" width="32" height="32" noZoom />

`~/.codex/config.toml`, or `.codex/config.toml` in a trusted project.

```toml
[mcp_servers.levelrail]
command = "npx"
args = ["-y", "levelrail-mcp", "--mode", "read-only"]

[mcp_servers.levelrail.env]
APP_API_TOKEN = "<your API token>"
APP_API_URL = "https://levelrail.example.com"
```

## Gemini CLI

<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/google-gemini/default.svg" alt="Gemini CLI" width="32" height="32" noZoom />

`~/.gemini/settings.json`, or `.gemini/settings.json` in the project.

```json
{
  "mcpServers": {
    "levelrail": {
      "command": "npx",
      "args": ["-y", "levelrail-mcp", "--mode", "read-only"],
      "env": {
        "APP_API_TOKEN": "<your API token>",
        "APP_API_URL": "https://levelrail.example.com"
      }
    }
  }
}
```

## GitHub Copilot

<img className="block dark:hidden" src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github-copilot/light.svg" alt="GitHub Copilot" width="32" height="32" noZoom />
<img className="hidden dark:block" src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/github-copilot/dark.svg" alt="GitHub Copilot" width="32" height="32" noZoom />

Copilot CLI reads `~/.copilot/mcp-config.json`, or `.mcp.json` in the repo. In VS Code, `levelrail-mcp --print-config vscode` prints the `.vscode/mcp.json` form.

```json
{
  "mcpServers": {
    "levelrail": {
      "type": "local",
      "command": "npx",
      "args": ["-y", "levelrail-mcp", "--mode", "read-only"],
      "env": {
        "APP_API_TOKEN": "<your API token>",
        "APP_API_URL": "https://levelrail.example.com"
      },
      "tools": ["*"]
    }
  }
}
```

## Windsurf

<img className="block dark:hidden" src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windsurf/light.svg" alt="Windsurf" width="32" height="32" noZoom />
<img className="hidden dark:block" src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/windsurf/dark.svg" alt="Windsurf" width="32" height="32" noZoom />

Windsurf is now Devin Desktop. Use `.devin/mcp_config.json` in the project, or `~/.config/devin/mcp_config.json`. Older Windsurf versions open their MCP file from the settings panel.

```json
{
  "mcpServers": {
    "levelrail": {
      "command": "npx",
      "args": ["-y", "levelrail-mcp", "--mode", "read-only"],
      "env": {
        "APP_API_TOKEN": "<your API token>",
        "APP_API_URL": "https://levelrail.example.com"
      }
    }
  }
}
```

## Cline

<img src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/cline/default.svg" alt="Cline" width="32" height="32" noZoom />

In the editor extension, open the MCP Servers panel, then Configure MCP Servers. The Cline CLI reads `~/.cline/data/settings/cline_mcp_settings.json`.

```json
{
  "mcpServers": {
    "levelrail": {
      "command": "npx",
      "args": ["-y", "levelrail-mcp", "--mode", "read-only"],
      "env": {
        "APP_API_TOKEN": "<your API token>",
        "APP_API_URL": "https://levelrail.example.com"
      }
    }
  }
}
```

## Zed

<img className="block dark:hidden" src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/zed/light.svg" alt="Zed" width="32" height="32" noZoom />
<img className="hidden dark:block" src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/zed/dark.svg" alt="Zed" width="32" height="32" noZoom />

Add to `settings.json` (command `zed: open settings file`).

```json
{
  "context_servers": {
    "levelrail": {
      "command": "npx",
      "args": ["-y", "levelrail-mcp", "--mode", "read-only"],
      "env": {
        "APP_API_TOKEN": "<your API token>",
        "APP_API_URL": "https://levelrail.example.com"
      }
    }
  }
}
```

## Grok

<img className="block dark:hidden" src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grok/light.svg" alt="Grok" width="32" height="32" noZoom />
<img className="hidden dark:block" src="https://cdn.jsdelivr.net/gh/glincker/thesvg@a7c5ddd3f529accdf86519cc8fb96cb76cef4efd/public/icons/grok/dark.svg" alt="Grok" width="32" height="32" noZoom />

`~/.grok/config.toml`, or `.grok/config.toml` in the project. `grok mcp doctor levelrail` checks it.

```toml
[mcp_servers.levelrail]
command = "npx"
args = ["-y", "levelrail-mcp", "--mode", "read-only"]

[mcp_servers.levelrail.env]
APP_API_TOKEN = "<your API token>"
APP_API_URL = "https://levelrail.example.com"
```
