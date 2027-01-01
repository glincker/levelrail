// Fetchers and hooks for internal/api/access_policy_handlers.go: per-team
// session policies (root only) and the caller's effective policy.

import {
  queryOptions,
  useMutation,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { ssoRequest } from './sso'

export type SessionOnLimit = 'evict_oldest' | 'reject'

export interface SessionPolicy {
  team_id: string
  team_name: string
  idle_timeout: string
  max_lifetime: string
  ip_allowlist: string[]
  require_mfa: boolean
  max_concurrent_sessions: number
  on_limit: SessionOnLimit
  updated_by: string
  updated_at: string
}

export interface SessionPolicyInput {
  idle_timeout: string
  max_lifetime: string
  ip_allowlist: string[]
  require_mfa: boolean
  max_concurrent_sessions: number
  on_limit: SessionOnLimit
}

export interface EffectiveSessionPolicy {
  idle_timeout: string
  max_lifetime: string
  require_mfa: boolean
  max_concurrent_sessions: number
  on_limit: SessionOnLimit
  allowlists: number
  your_address: string
  address_allowed: boolean
  /** True when this session was signed in with Keep me signed in. */
  remembered?: boolean
}

/** Instance wide limits; team policies can only tighten them. */
export interface InstanceSessionPolicy {
  max_lifetime: string
  /** Empty means no idle limit. */
  idle_timeout: string
  remember_days: number
  /** Idle limit of a kept session; empty means none. */
  remember_idle: string
  max_concurrent_sessions: number
  expiry_notice: string
  sources: Record<string, string>
  live_sessions: number
  live_people: number
}

export interface InstanceSessionPolicyInput {
  max_lifetime: string
  idle_timeout: string
  remember_days: number
  remember_idle?: string
  max_concurrent_sessions: number
  expiry_notice: string
  confirm?: boolean
}

export interface SessionLimitConflict {
  reasons: ('weakens' | 'ends_sessions' | 'ends_your_session')[]
  ends_sessions: number
}

export interface SessionPolicyImpact {
  members: number
  without_second_factor: number
  known: boolean
}

export const sessionPolicyKeys = {
  all: ['session-policy'] as const,
  list: () => [...sessionPolicyKeys.all, 'list'] as const,
  effective: () => [...sessionPolicyKeys.all, 'effective'] as const,
  instance: () => [...sessionPolicyKeys.all, 'instance'] as const,
  impact: (teamId: string) =>
    [...sessionPolicyKeys.all, 'impact', teamId] as const,
}

const BASE = '/api/v1/security/session-policies'
const INSTANCE = '/api/v1/security/session-policy/instance'

export function sessionPoliciesQueryOptions() {
  return queryOptions({
    queryKey: sessionPolicyKeys.list(),
    queryFn: ({ signal }) =>
      ssoRequest<SessionPolicy[]>(BASE, undefined, undefined, signal),
  })
}

export function effectiveSessionPolicyQueryOptions() {
  return queryOptions({
    queryKey: sessionPolicyKeys.effective(),
    queryFn: ({ signal }) =>
      ssoRequest<EffectiveSessionPolicy>(
        '/api/v1/security/session-policy/effective',
        undefined,
        undefined,
        signal,
      ),
  })
}

export function instanceSessionPolicyQueryOptions() {
  return queryOptions({
    queryKey: sessionPolicyKeys.instance(),
    queryFn: ({ signal }) =>
      ssoRequest<InstanceSessionPolicy>(INSTANCE, undefined, undefined, signal),
    retry: false,
  })
}

export function sessionPolicyImpactQueryOptions(teamId: string) {
  return queryOptions({
    queryKey: sessionPolicyKeys.impact(teamId),
    queryFn: ({ signal }) =>
      ssoRequest<SessionPolicyImpact>(
        `${BASE}/${encodeURIComponent(teamId)}/impact`,
        undefined,
        undefined,
        signal,
      ),
    retry: false,
  })
}

// A 409 is a question for the person, not a failure, so it comes back as data.
async function putInstance(
  input: InstanceSessionPolicyInput,
): Promise<{ conflict?: SessionLimitConflict }> {
  const res = await fetch(INSTANCE, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
  })
  if (res.status === 409) {
    return { conflict: (await res.json()) as SessionLimitConflict }
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `PUT ${INSTANCE} failed: ${res.status}`),
    )
  }
  return {}
}

function usePolicyMutation<TVars, TData>(fn: (vars: TVars) => Promise<TData>) {
  const queryClient = useQueryClient()
  return useMutation<TData, ApiError, TVars>({
    mutationFn: fn,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: sessionPolicyKeys.all })
    },
  })
}

export function useSaveSessionPolicy() {
  return usePolicyMutation(
    ({ teamId, input }: { teamId: string; input: SessionPolicyInput }) =>
      ssoRequest<SessionPolicy>(
        `${BASE}/${encodeURIComponent(teamId)}`,
        'PUT',
        input,
      ),
  )
}

export function useClearSessionPolicy() {
  return usePolicyMutation((teamId: string) =>
    ssoRequest<undefined>(`${BASE}/${encodeURIComponent(teamId)}`, 'DELETE'),
  )
}

export function useSaveInstanceSessionPolicy() {
  return usePolicyMutation(putInstance)
}

export function useRevokeAllSessions() {
  return usePolicyMutation((includeCurrent: boolean) =>
    ssoRequest<{ revoked: number; failed: number }>(
      '/api/v1/security/sessions/revoke-all',
      'POST',
      { confirm: true, include_current: includeCurrent },
    ),
  )
}
