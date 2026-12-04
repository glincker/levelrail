import type { BrandIconName } from '@/components/BrandIcon'
import {
  AGENT_TOKEN_ENV,
  AGENT_URL_ENV,
  buildMcpConfig,
  type McpConfigInput,
} from './agentConfig'

export type AgentClientId =
  'claude-code' | 'cursor' | 'vscode' | 'windsurf' | 'codex'

export interface AgentClient {
  id: AgentClientId
  label: string
  icon: BrandIconName
  mono?: boolean
  file: string
  language: 'json' | 'toml'
}

// Keep in sync with mcpClients in cmd/levelrail-cli/mcp_add.go.
export const AGENT_CLIENTS: readonly AgentClient[] = [
  {
    id: 'claude-code',
    label: 'Claude Code',
    icon: 'claude-code',
    file: '.mcp.json',
    language: 'json',
  },
  {
    id: 'cursor',
    label: 'Cursor',
    icon: 'cursor',
    mono: true,
    file: '.cursor/mcp.json',
    language: 'json',
  },
  {
    id: 'codex',
    label: 'Codex',
    icon: 'codex',
    mono: true,
    file: '~/.codex/config.toml',
    language: 'toml',
  },
  {
    id: 'vscode',
    label: 'VS Code',
    icon: 'vscode',
    file: '.vscode/mcp.json',
    language: 'json',
  },
  {
    id: 'windsurf',
    label: 'Windsurf',
    icon: 'windsurf',
    mono: true,
    file: '~/.codeium/windsurf/mcp_config.json',
    language: 'json',
  },
]

interface ServerEntry {
  command: string
  args: string[]
  env: Record<string, string>
}

/** buildClientConfig renders one client's config; the token is only ever referenced by name. */
export function buildClientConfig(
  client: AgentClientId,
  input: McpConfigInput,
): string {
  const base = buildMcpConfig(input)
  if (client === 'claude-code') return base
  const parsed = JSON.parse(base) as { mcpServers: Record<string, ServerEntry> }
  const args = parsed.mcpServers[input.serverKey]?.args ?? []
  if (client === 'codex') {
    return [
      `[mcp_servers.${input.serverKey}]`,
      `command = ${JSON.stringify(input.binary)}`,
      `args = [${args.map((a) => JSON.stringify(a)).join(', ')}]`,
      `env_vars = [${JSON.stringify(AGENT_TOKEN_ENV)}]`,
      '',
    ].join('\n')
  }
  const env: Record<string, string> = {
    [AGENT_TOKEN_ENV]: `\${env:${AGENT_TOKEN_ENV}}`,
  }
  if (input.apiURL) env[AGENT_URL_ENV] = input.apiURL
  const entry = { command: input.binary, args, env }
  const doc =
    client === 'vscode'
      ? { servers: { [input.serverKey]: { type: 'stdio', ...entry } } }
      : { mcpServers: { [input.serverKey]: entry } }
  return JSON.stringify(doc, null, 2) + '\n'
}

// ref: 68461bc89aaf
