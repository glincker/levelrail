// Fetchers for AI agent sign-in requests (internal/api/agent_sign_in_decide.go).
// Review and decisions are session only; codes are never listed, the agent shows its own.

import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { liveMs } from '../lib/pollTier'
import type { Ability } from '../types/token'
import { agentIdentityKeys } from './agentIdentities'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface AgentSignInRequest {
  id: string
  name: string
  client_kind: string
  description?: string
  requested_abilities: Ability[]
  requester_ip: string
  user_agent: string
  ip_mismatch: boolean
  created_at: string
  expires_at: string
}

export interface AgentSignInReview {
  request: AgentSignInRequest
  grantable_abilities: Ability[]
  default_days: number
  max_days: number
}

export interface AgentSignInDecision {
  code: string
  approve: boolean
  abilities?: Ability[]
  expires_in_days?: number
}

export const agentSignInKeys = {
  all: ['agent-sign-in'] as const,
  list: () => [...agentSignInKeys.all, 'list'] as const,
  review: (code: string) => [...agentSignInKeys.all, 'review', code] as const,
}

const base = '/api/v1/agents/sign-in/requests'

async function getJSON<T>(path: string, signal?: AbortSignal): Promise<T> {
  const res = await fetch(path, { signal: readSignal(signal) })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `agent sign-in request failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as T
}

/** Folds what a person types into the code the server hashes. */
export function normalizeAgentCode(code: string): string {
  return code.replace(/[\s-]/g, '').toUpperCase()
}

export function agentSignInListQueryOptions() {
  return queryOptions({
    queryKey: agentSignInKeys.list(),
    queryFn: async ({ signal }) => {
      const body = await getJSON<unknown>(base, signal)
      return Array.isArray(body) ? (body as AgentSignInRequest[]) : []
    },
  })
}

const LIST_POLL_MS = 5_000

export function useAgentSignInRequests() {
  return useQuery({
    ...agentSignInListQueryOptions(),
    retry: false,
    // Off or not an approver answers 403; polling that would only add noise.
    refetchInterval: (query) =>
      query.state.status === 'error' ? false : liveMs(LIST_POLL_MS, 'inbox'),
    refetchIntervalInBackground: false,
  })
}

export function useAgentSignInReview(code: string) {
  const normalized = normalizeAgentCode(code)
  return useQuery({
    queryKey: agentSignInKeys.review(normalized),
    queryFn: ({ signal }) =>
      getJSON<AgentSignInReview>(
        `${base}/${encodeURIComponent(normalized)}`,
        signal,
      ),
    enabled: normalized.length === 8,
    retry: false,
    staleTime: Infinity,
  })
}

export function useDecideAgentSignIn() {
  return useApiMutation({
    fn: async (d: AgentSignInDecision): Promise<void> => {
      const action = d.approve ? 'approve' : 'deny'
      const body = d.approve
        ? {
            abilities: d.abilities,
            ...(d.expires_in_days
              ? { expires_in_days: d.expires_in_days }
              : {}),
          }
        : undefined
      const res = await fetch(
        `${base}/${encodeURIComponent(normalizeAgentCode(d.code))}/${action}`,
        {
          method: 'POST',
          ...(body
            ? {
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify(body),
              }
            : {}),
        },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `${action} agent failed: ${res.status}`),
        )
      }
    },
    meta: { errorToast: false },
    invalidate: [agentSignInKeys.list(), agentIdentityKeys.all],
  })
}

// ref: d190579b8e59
