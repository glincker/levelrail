// Fetchers and hooks for AI agent identities (internal/api/agents.go).
// Every change is session only, so no token can create or approve an agent.

import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { Ability } from '../types/token'
import { tokenKeys } from './tokens'
import { useApiMutation } from './useApiMutation'

export const AGENT_CLIENT_KINDS = [
  'claude-code',
  'codex',
  'cursor',
  'grok',
  'vscode',
  'windsurf',
  'other',
] as const

export type AgentClientKind = (typeof AGENT_CLIENT_KINDS)[number]

// Mirrors agentGrantableAbilities in internal/api/agents_binding.go.
export const AGENT_ABILITIES: readonly Ability[] = [
  'read',
  'read:sensitive',
  'write',
  'deploy',
]

export type AgentStatus = 'active' | 'suspended' | 'expired' | 'revoked'

export interface AgentIdentity {
  id: string
  owner_user_id: string
  name: string
  client_kind: string
  client_verified: boolean
  description?: string
  status: AgentStatus
  abilities: Ability[]
  effective_abilities: Ability[]
  production_requested: boolean
  production_approved_by?: string
  created_at: string
  expires_at: string
  last_active_at?: string
  revoked_at?: string
}

export interface UnenrolledAgentToken {
  id: string
  name: string
  agent_name: string
}

export interface AgentIdentityList {
  agents: AgentIdentity[]
  unenrolled_tokens: UnenrolledAgentToken[]
}

export interface CreateAgentIdentityRequest {
  name: string
  client_kind: AgentClientKind
  description?: string
  abilities: Ability[]
  expires_in_days?: number
  production?: boolean
}

export interface AgentTokenIssued {
  agent: AgentIdentity
  // Plaintext, present only in this response. Never written to the query cache.
  token: string
}

export const agentIdentityKeys = {
  all: ['agent-identities'] as const,
}

async function send<T>(path: string, body?: unknown): Promise<T> {
  const res = await fetch(`/api/v1/agents${path}`, {
    method: 'POST',
    ...(body === undefined
      ? {}
      : {
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        }),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `agent request failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export async function fetchAgentIdentities(): Promise<AgentIdentityList> {
  const res = await fetch('/api/v1/agents')
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch agents failed: ${res.status}`),
    )
  }
  return (await res.json()) as AgentIdentityList
}

export function agentIdentityListQueryOptions() {
  return queryOptions({
    queryKey: agentIdentityKeys.all,
    queryFn: fetchAgentIdentities,
  })
}

function useAgentMutation<V, R>(fn: (vars: V) => Promise<R>) {
  return useApiMutation({
    fn,
    meta: { errorToast: false },
    invalidate: [agentIdentityKeys.all, tokenKeys.all],
  })
}

export function useCreateAgentIdentity() {
  return useAgentMutation((req: CreateAgentIdentityRequest) =>
    send<AgentTokenIssued>('', req),
  )
}

export function useIssueAgentToken() {
  return useAgentMutation((id: string) =>
    send<AgentTokenIssued>(`/${encodeURIComponent(id)}/token`),
  )
}

export function useAgentStatusChange() {
  return useAgentMutation(
    (vars: { id: string; action: 'suspend' | 'resume' | 'revoke' }) =>
      send<AgentIdentity>(`/${encodeURIComponent(vars.id)}/${vars.action}`),
  )
}

export function useAgentProduction() {
  return useAgentMutation((vars: { id: string; approved: boolean }) =>
    send<AgentIdentity>(`/${encodeURIComponent(vars.id)}/production`, {
      approved: vars.approved,
    }),
  )
}

// ref: 905e0f03c696
