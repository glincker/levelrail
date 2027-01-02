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

function base64(text: string): string {
  return btoa(String.fromCharCode(...new TextEncoder().encode(text)))
}

/** buildInstallURL returns a one click install link, or null when the client has none. The token stays an env reference. */
export function buildInstallURL(
  client: AgentClientId,
  input: McpConfigInput,
): string | null {
  if (client !== 'cursor' && client !== 'vscode') return null
  const parsed = JSON.parse(buildClientConfig(client, input)) as {
    mcpServers?: Record<string, ServerEntry>
    servers?: Record<string, ServerEntry>
  }
  const entry = (parsed.mcpServers ?? parsed.servers)?.[input.serverKey]
  if (!entry) return null
  if (client === 'vscode') {
    const server = { name: input.serverKey, ...entry }
    return `vscode:mcp/install?${encodeURIComponent(JSON.stringify(server))}`
  }
  const config = encodeURIComponent(base64(JSON.stringify(entry)))
  return `cursor://anysphere.cursor-deeplink/mcp/install?name=${encodeURIComponent(input.serverKey)}&config=${config}`
}

/** buildRemoteClientConfig renders the streamable HTTP entry; keep in sync with remoteMCPJSON in cmd/levelrail-cli/mcp_printconfig.go. */
export function buildRemoteClientConfig(
  client: AgentClientId,
  serverKey: string,
  apiURL: string,
): string {
  const url = `${apiURL.replace(/\/+$/, '')}/mcp`
  if (client === 'codex') {
    return [
      `[mcp_servers.${serverKey}]`,
      `url = ${JSON.stringify(url)}`,
      `bearer_token_env_var = ${JSON.stringify(AGENT_TOKEN_ENV)}`,
      '',
    ].join('\n')
  }
  const ref = client === 'claude-code' ? '${' : '${env:'
  const entry: Record<string, unknown> = {
    headers: { Authorization: `Bearer ${ref}${AGENT_TOKEN_ENV}}` },
    ...(client === 'claude-code' || client === 'vscode'
      ? { type: 'http' }
      : {}),
    url,
  }
  const key = client === 'vscode' ? 'servers' : 'mcpServers'
  return JSON.stringify({ [key]: { [serverKey]: entry } }, null, 2) + '\n'
}

// ref: 68461bc89aaf
