// Matches internal/api/agent_addresses.go.

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export type AgentAddressState =
  'current' | 'old' | 'other' | 'unknown_ip' | 'waiting' | 'offline'

export interface AgentAddressServer {
  id: string
  name: string
  state: AgentAddressState
  address?: string
  last_seen_at?: string
  command?: string
}

export interface AgentOldAddress {
  address: string
  since?: string
  by?: string
  added?: boolean
  using: string[]
  unclear: string[]
  confirm?: string
}

export interface AgentAddresses {
  current: string
  target?: string
  env_var: string
  old: AgentOldAddress[]
  servers: AgentAddressServer[]
}

const BASE = '/api/v1/mesh/agent-addresses'
const agentAddressesKey = ['agent-addresses'] as const

/** `agentAddr` is part of the key, so saving a new address loads the list again. */
export function useAgentAddresses(agentAddr: string) {
  return useQuery<AgentAddresses>({
    queryKey: [...agentAddressesKey, agentAddr],
    retry: false,
    // Servers reconnect on their own after a move or a restart.
    refetchInterval: (query) =>
      query.state.data?.servers.some((s) => s.state !== 'current')
        ? 30_000
        : false,
    queryFn: ({ signal }) =>
      apiRequest<AgentAddresses>(BASE, {
        signal,
        fallbackMessage: 'list agent addresses failed',
      }),
  })
}

export function useAddAgentAddress() {
  return useApiMutation<AgentAddresses, string>({
    meta: { errorToast: false },
    invalidate: [[...agentAddressesKey]],
    fn: (address) =>
      apiRequest<AgentAddresses>(BASE, {
        method: 'POST',
        body: { address },
        fallbackMessage: 'add agent address failed',
      }),
  })
}

export function useForgetAgentAddress() {
  return useApiMutation<AgentAddresses, AgentOldAddress>({
    meta: { errorToast: false },
    invalidate: [[...agentAddressesKey]],
    fn: ({ address, confirm }) =>
      apiRequest<AgentAddresses>(
        `${BASE}/${encodeURIComponent(address)}${
          confirm ? `?confirm=${encodeURIComponent(confirm)}` : ''
        }`,
        { method: 'DELETE', fallbackMessage: 'forget agent address failed' },
      ),
  })
}

// ref: da765afd1f88
