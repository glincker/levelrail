import { describe, expect, it } from 'vitest'
import { buildRemoteClientConfig } from './agentClients'

// Goldens mirror cmd/levelrail-cli/mcp_printconfig_test.go so the card and the CLI print the same text.
describe('buildRemoteClientConfig', () => {
  const url = 'https://lr.example.org/'

  it('matches the CLI snippet for claude-code', () => {
    expect(buildRemoteClientConfig('claude-code', 'levelrail', url)).toBe(
      '{\n  "mcpServers": {\n    "levelrail": {\n      "headers": {\n        "Authorization": "Bearer ${APP_API_TOKEN}"\n      },\n      "type": "http",\n      "url": "https://lr.example.org/mcp"\n    }\n  }\n}\n',
    )
  })

  it('matches the CLI snippet for vscode and codex', () => {
    expect(buildRemoteClientConfig('vscode', 'levelrail', url)).toContain(
      '"Authorization": "Bearer ${env:APP_API_TOKEN}"',
    )
    expect(buildRemoteClientConfig('codex', 'levelrail', url)).toBe(
      '[mcp_servers.levelrail]\nurl = "https://lr.example.org/mcp"\nbearer_token_env_var = "APP_API_TOKEN"\n',
    )
  })

  it('never writes a token value', () => {
    for (const c of ['claude-code', 'cursor', 'vscode', 'codex'] as const) {
      expect(buildRemoteClientConfig(c, 'levelrail', url)).toContain(
        'APP_API_TOKEN',
      )
    }
  })
})
