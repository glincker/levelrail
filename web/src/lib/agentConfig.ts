import type { Ability } from '../types/token'
import modeCounts from './agentModes.gen.json'

export const AGENT_TOKEN_ENV = 'APP_API_TOKEN'
export const AGENT_URL_ENV = 'APP_API_URL'

// Tool profiles are allowlists, passed as --tool-profile instead of --mode.
const PROFILE_MODES = ['agent-core', 'coding', 'incident', 'review'] as const
const CLASS_MODES = ['read-only', 'standard', 'full'] as const

export type AgentModeId =
  (typeof PROFILE_MODES)[number] | (typeof CLASS_MODES)[number]

export interface AgentMode {
  id: AgentModeId
  tools: number
  allTools: number
  tokens: number
  allTokens: number
}

// Counts are generated from the MCP server (internal/mcptools/agent_modes_test.go).
// Labels and hints are in locales under agentIdentities:modes.
export const AGENT_MODES: readonly AgentMode[] = [
  ...PROFILE_MODES,
  ...CLASS_MODES,
].map((id) => ({ id, ...modeCounts[id] }))

export interface AgentPreset {
  id: 'observer' | 'deployer' | 'operator'
  abilities: Ability[]
}

// Keep in sync with agentPresets in cmd/levelrail-cli/tokens_create.go.
export const AGENT_PRESETS: readonly AgentPreset[] = [
  { id: 'observer', abilities: ['read'] },
  { id: 'deployer', abilities: ['read', 'deploy'] },
  {
    id: 'operator',
    abilities: ['read', 'read:sensitive', 'write', 'write:sensitive', 'deploy'],
  },
]

export interface McpConfigInput {
  serverKey: string
  binary: string
  mode: AgentModeId
  apiURL: string
}

// Mirrors internal/agentinit.MCPJSON: the token is an env var reference,
// never a value.
export function buildMcpConfig(input: McpConfigInput): string {
  const isProfile = (PROFILE_MODES as readonly string[]).includes(input.mode)
  const args = [isProfile ? '--tool-profile' : '--mode', input.mode]
  const env: Record<string, string> = {
    [AGENT_TOKEN_ENV]: `\${${AGENT_TOKEN_ENV}}`,
  }
  if (input.apiURL) {
    env[AGENT_URL_ENV] = `\${${AGENT_URL_ENV}:-${input.apiURL}}`
  }
  const doc = {
    mcpServers: {
      [input.serverKey]: { command: input.binary, args, env },
    },
  }
  return JSON.stringify(doc, null, 2) + '\n'
}
