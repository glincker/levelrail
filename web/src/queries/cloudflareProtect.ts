// Matches /api/v1/cloudflare/protect/* (root only; 404 or 501 means the feature is absent).

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { ApiError } from '../lib/apiError'
import { pollMs } from '../lib/pollTier'
import { useApiMutation } from './useApiMutation'
import { cfCache } from './cloudflareQueryOptions'

export type RolloutState =
  | 'pending_verify'
  | 'confirmed'
  | 'closing'
  | 'closed'
  | 'reverting'
  | 'reverted'
  | 'failed'

export interface RolloutStep {
  id: string
  status: 'pending' | 'applied' | 'skipped' | 'failed' | 'reverted'
  error?: string
  manual?: boolean
  commands?: string[]
}

export interface Rollout {
  id: string
  state: RolloutState
  plan_id: string
  hostname: string
  expires_at: string | null
  steps: RolloutStep[]
  confirm_host: string
}

// The secret exists only in the apply response; callers keep it in state, never in a cache.
export interface ApplyResult extends Rollout {
  service_token_secret?: string
}

export interface CloseResult extends Rollout {
  manual?: boolean
  commands?: string[]
}

export interface ProtectFinding {
  id: string
  severity: 'info' | 'warn' | 'critical'
  title: string
  detail: string
  suggestion: 'protect' | null
}

export interface ProtectStatus {
  target: 'dashboard' | 'app'
  hostname: string | null
  exposure: {
    public_ports: number[]
    behind_tunnel: boolean
    behind_access: boolean
    tls: 'none' | 'self' | 'valid'
  }
  findings: ProtectFinding[]
  score: number
  rollout: Rollout | null
}

export interface PlanStep {
  id: string
  kind:
    | 'tunnel'
    | 'dns'
    | 'access_app'
    | 'access_policy'
    | 'service_token'
    | 'bypass'
    | 'verify'
    | 'close_ports'
  title: string
  detail: string
  critical: boolean
  before?: string
  after?: string
}

export interface ProtectPlan {
  plan_id: string
  steps: PlanStep[]
  bypass_paths: string[]
  service_token: { name: string }
  revert_minutes: number
}

export interface PlanRequest {
  target: 'dashboard' | 'app'
  app?: string
  hostname: string
  zone: string
  access: { emails?: string[]; email_domains?: string[]; idp_ids?: string[] }
}

const BASE = '/api/v1/cloudflare/protect'

export const protectKeys = {
  all: ['cloudflare', 'protect'] as const,
  status: (app?: string) => [...protectKeys.all, 'status', app ?? ''] as const,
  rollouts: () => [...protectKeys.all, 'rollouts'] as const,
}

const ACTIVE: readonly RolloutState[] = [
  'pending_verify',
  'confirmed',
  'closing',
  'reverting',
]

export const isActiveRollout = (r: Rollout | null | undefined): r is Rollout =>
  r != null && ACTIVE.includes(r.state)

export const isProtectAbsent = (e: unknown) =>
  e instanceof ApiError && (e.status === 404 || e.status === 501)

// Polls only while a rollout is live, so an idle dashboard adds no requests.
export function useProtectStatus(enabled: boolean, app?: string) {
  return useQuery<ProtectStatus, Error>({
    queryKey: protectKeys.status(app),
    enabled,
    retry: (n, e) => !isProtectAbsent(e) && n < 1,
    refetchInterval: (q) =>
      isActiveRollout(q.state.data?.rollout) ? pollMs('live') : false,
    queryFn: ({ signal }) =>
      apiRequest<ProtectStatus>(
        app
          ? `${BASE}/status?app=${encodeURIComponent(app)}`
          : `${BASE}/status`,
        { signal, fallbackMessage: 'Could not load the protection status' },
      ),
  })
}

export function useProtectPlan() {
  return useApiMutation<ProtectPlan, PlanRequest>({
    meta: { errorToast: false },
    invalidate: [],
    fn: (body) =>
      apiRequest<ProtectPlan>(`${BASE}/plan`, {
        method: 'POST',
        body,
        fallbackMessage: 'Could not build the protection plan',
      }),
  })
}

export function useProtectApply() {
  return useApiMutation<ApplyResult, { plan_id: string; dry_run?: boolean }>({
    meta: { errorToast: false },
    gcTime: 0,
    invalidate: (v) => (v.dry_run ? [] : [protectKeys.all]),
    fn: (body) =>
      apiRequest<ApplyResult>(`${BASE}/apply`, {
        method: 'POST',
        body,
        fallbackMessage: 'Could not apply the protection plan',
      }),
  })
}

export function useProtectClosePorts() {
  return useApiMutation<CloseResult, { rollout_id: string; dry_run?: boolean }>(
    {
      meta: { errorToast: false },
      invalidate: (v) => (v.dry_run ? [] : [protectKeys.all]),
      fn: (body) =>
        apiRequest<CloseResult>(`${BASE}/close-ports`, {
          method: 'POST',
          body,
          fallbackMessage: 'Could not close the public ports',
        }),
    },
  )
}

export function useProtectRollback() {
  return useApiMutation<Rollout, { rollout_id?: string }>({
    meta: { errorToast: false },
    invalidate: [protectKeys.all],
    fn: (body) =>
      apiRequest<Rollout>(`${BASE}/rollback`, {
        method: 'POST',
        body,
        fallbackMessage: 'Could not roll back',
      }),
  })
}

export function useProtectConfirm() {
  return useApiMutation<Rollout, { rollout_id: string }>({
    meta: { errorToast: false },
    invalidate: [protectKeys.all],
    fn: (body) =>
      apiRequest<Rollout>(`${BASE}/confirm`, {
        method: 'POST',
        body,
        fallbackMessage: 'Could not confirm the rollout',
      }),
  })
}

export function useProtectRollouts(enabled: boolean) {
  return useQuery<{ items: Rollout[] }, Error>({
    ...cfCache('short'),
    queryKey: protectKeys.rollouts(),
    enabled,
    queryFn: ({ signal }) =>
      apiRequest<{ items: Rollout[] }>(`${BASE}/rollouts`, {
        signal,
        fallbackMessage: 'Could not load the rollouts',
      }),
  })
}

// ref: a235e8549117
