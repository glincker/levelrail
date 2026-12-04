import { AGENT_TOKEN_ENV, AGENT_URL_ENV } from './agentConfig'

// Clients `mcp add` can write a config for (cmd/levelrail-cli/mcp_add.go).
const MCP_ADD_CLIENTS = new Set([
  'claude-code',
  'codex',
  'cursor',
  'vscode',
  'windsurf',
])

export function agentEnvCommand(token: string, apiURL: string): string {
  return `export ${AGENT_URL_ENV}=${apiURL}\nexport ${AGENT_TOKEN_ENV}=${token}`
}

export function agentConnectCommand(cli: string, clientKind: string): string {
  return MCP_ADD_CLIENTS.has(clientKind)
    ? `${cli} mcp add ${clientKind} && ${cli} mcp verify ${clientKind}`
    : `${cli} whoami`
}

// ref: 2472c66b939b
