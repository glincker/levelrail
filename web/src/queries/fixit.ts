import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

export type FixKind = 'auto' | 'guided' | 'manual'
export type FixRisk = 'safe' | 'restarts' | 'exposes' | 'deletes'

/** Fixes that remove data, so the dashboard confirms before asking the server. */
export const DATA_DELETING_FIX_IDS: ReadonlySet<string> = new Set([
  'disk.reclaim',
  'docker.orphans.prune',
])
export type FixState = 'healthy' | 'offer' | 'demoted' | 'rate_limited'
export type FixOutcome =
  'fixed' | 'still_failing' | 'cannot_fix_here' | 'skipped'

export interface FixChange {
  label: string
  detail?: string
  bytes?: number
}

export interface FixParamOption {
  value: string
  label: string
}

export interface FixParam {
  name: string
  options: FixParamOption[]
  default?: string
  free: boolean
}

export interface FixAttempt {
  fix_id: string
  at: string
  actor: string
  outcome: FixOutcome
  detail: string
}

// Matches internal/fixit's View.
export interface Fix {
  id: string
  check_id: string
  subject: string
  title: string
  why: string
  risk: FixRisk
  reversible: boolean
  state: FixState
  base_kind: FixKind
  kind: FixKind
  failing: boolean
  detail: string
  reason?: string
  changes: FixChange[]
  command?: string
  param?: FixParam
  last_attempt?: FixAttempt
  attempts: FixAttempt[]
  blocked?: string
}

export interface FixResult {
  fix_id: string
  outcome: FixOutcome
  detail: string
  view: Fix
}

export const fixKeys = {
  all: ['fixes'] as const,
}

async function fetchFixes(signal?: AbortSignal): Promise<Fix[]> {
  const body = await apiRequest<{ fixes: Fix[] }>('/api/v1/fixes', {
    fallbackMessage: 'fetch fixes failed',
    signal,
  })
  return body.fixes
}

export function fixesQueryOptions() {
  return queryOptions({
    queryKey: fixKeys.all,
    queryFn: ({ signal }) => fetchFixes(signal),
    staleTime: 10_000,
  })
}

export function settingsFixesQueryOptions() {
  return queryOptions({
    queryKey: [...fixKeys.all, 'settings'] as const,
    queryFn: async ({ signal }): Promise<Fix[]> => {
      return (
        await apiRequest<{ fixes: Fix[] }>(
          '/api/v1/fixes?subject=settings&all=1',
          { fallbackMessage: 'fetch fixes failed', signal },
        )
      ).fixes
    },
    staleTime: 10_000,
  })
}

export function useSettingsFixes() {
  return useQuery(settingsFixesQueryOptions())
}

export function useFixes() {
  return useQuery(fixesQueryOptions())
}

// Doctor check codes that share a fix registered under another check id.
const FIX_CHECK_ALIASES: Record<string, string> = {
  agent_advertise_reachability: 'public_address',
  mesh_hub_endpoint: 'public_address',
  master_key_rotation: 'master_key_age',
  docker_root_disk: 'disk_space',
}

export function useFixForCheck(checkId: string): Fix | undefined {
  const { data } = useFixes()
  const target = FIX_CHECK_ALIASES[checkId] ?? checkId
  return data?.find((f) => f.check_id === target && f.failing)
}

export interface StandingFix {
  fix_id: string
  title: string
  enabled: boolean
  status?: 'applying' | 'applied' | 'refused' | 'stopped'
  message?: string
  applied_at?: string
}

const standingKey = [...fixKeys.all, 'standing'] as const

export function useStandingFixes() {
  return useQuery({
    queryKey: standingKey,
    queryFn: async ({ signal }): Promise<StandingFix[]> => {
      return (
        (
          await apiRequest<{ fixes?: StandingFix[] }>(
            '/api/v1/fixes/standing',
            { fallbackMessage: 'fetch fixes failed', signal },
          )
        ).fixes ?? []
      )
    },
    staleTime: 10_000,
    retry: false,
  })
}

export function useSetStandingFix() {
  const qc = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: async (vars: { fixId: string; enabled: boolean }) => {
      const res = await fetch('/api/v1/fixes/standing', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ fix_id: vars.fixId, enabled: vars.enabled }),
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `save failed: ${res.status}`),
        )
      }
    },
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: standingKey })
    },
  })
}

export function useApplyFix() {
  const qc = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: async (vars: {
      id: string
      params?: Record<string, string>
      /** The user confirmed a dialog for a fix that deletes data. */
      confirm?: boolean
    }): Promise<FixResult> => {
      return apiRequest<FixResult>(
        `/api/v1/fixes/${encodeURIComponent(vars.id)}/apply`,
        {
          method: 'POST',
          body: { params: vars.params ?? {}, confirm: vars.confirm },
          fallbackMessage: 'apply fix failed',
        },
      )
    },
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: fixKeys.all })
      void qc.invalidateQueries({ queryKey: ['mesh-settings'] })
      void qc.invalidateQueries({ queryKey: ['system-doctor'] })
    },
  })
}
