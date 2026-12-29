// Fetchers for /api/v1/system/janitor (internal/api/janitor.go).

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest, readSignal } from '../lib/apiRequest'

export type JanitorStageName =
  | 'containers'
  | 'images'
  | 'build_cache'
  | 'volumes'
  | 'deploy_attempts'
  | 'api_tokens'

export const JANITOR_STAGES: JanitorStageName[] = [
  'containers',
  'images',
  'build_cache',
  'volumes',
  'deploy_attempts',
  'api_tokens',
]

export interface JanitorPolicy {
  enabled: boolean
  dry_run: boolean
  interval_minutes: number
  disk_free_budget_percent: number
  build_cache_budget_mb: number
  build_cache_max_age_hours: number
  volume_quarantine_days: number
  delete_orphan_volumes: boolean
  attempt_retention_days: number
  attempt_keep_per_app: number
  disabled_stages: JanitorStageName[]
  /** Glob patterns a pass never removes. */
  keep_images?: string[]
  keep_volumes?: string[]
}

export interface JanitorItem {
  name: string
  detail?: string
  size_bytes: number
  /** Rows covered by the item, for stages that remove rows rather than bytes. */
  count?: number
  action:
    'removed' | 'would_remove' | 'quarantined' | 'would_quarantine' | 'kept'
}

export interface JanitorStage {
  stage: JanitorStageName
  status: 'ran' | 'skipped' | 'failed'
  reason?: string
  items: JanitorItem[]
  reclaimed_bytes: number
  error?: string
}

export interface JanitorReport {
  id: string
  started_at: string
  trigger:
    | 'scheduled'
    | 'manual'
    | 'disk_fix'
    | 'auto_reclaim'
    | 'autopilot'
    | 'node_guardrail'
  dry_run: boolean
  free_percent: number
  pressure: boolean
  stages: JanitorStage[]
  reclaimed_bytes: number
  error?: string
}

export interface JanitorQuarantined {
  name: string
  size_bytes: number
  first_seen: string
  deletable_at: string
  delete_enabled: boolean
  ready: boolean
}

export interface JanitorStatus {
  policy: JanitorPolicy
  free_percent: number
  free_bytes: number
  total_bytes: number
  pressure: boolean
  last_run?: JanitorReport
  quarantine: JanitorQuarantined[]
  total_reclaimed_bytes: number
  /** Set when disk.auto_reclaim is on but will do nothing. */
  auto_reclaim_inactive?: string
}

export const janitorKeys = {
  status: ['janitor', 'status'] as const,
  runs: ['janitor', 'runs'] as const,
}

async function failure(res: Response, what: string): Promise<ApiError> {
  return new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${res.status}`),
  )
}

async function fetchStatus(
  signal?: AbortSignal,
): Promise<JanitorStatus | null> {
  const res = await fetch('/api/v1/system/janitor', {
    signal: readSignal(signal),
  })
  if (res.status === 501) return null
  if (!res.ok) throw await failure(res, 'load cleanup status')
  return (await res.json()) as JanitorStatus
}

export function useJanitorStatus() {
  return useQuery({
    queryKey: janitorKeys.status,
    queryFn: ({ signal }) => fetchStatus(signal),
  })
}

async function fetchRuns(signal?: AbortSignal): Promise<JanitorReport[]> {
  return (
    (await apiRequest<JanitorReport[] | null>(
      '/api/v1/system/janitor/runs?limit=20',
      { fallbackMessage: 'load cleanup history failed', signal },
    )) ?? []
  )
}

export function useJanitorRuns() {
  return useQuery({
    queryKey: janitorKeys.runs,
    queryFn: ({ signal }) => fetchRuns(signal),
  })
}

export function useSaveJanitorPolicy() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: async (policy: JanitorPolicy): Promise<JanitorPolicy> => {
      return apiRequest<JanitorPolicy>('/api/v1/system/janitor/policy', {
        method: 'PUT',
        body: policy,
        fallbackMessage: 'save cleanup policy failed',
      })
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['janitor'] })
    },
  })
}

export function useRunJanitor() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: async (dryRun: boolean): Promise<JanitorReport> => {
      return apiRequest<JanitorReport>(
        `/api/v1/system/janitor/run?dry_run=${dryRun ? 'true' : 'false'}`,
        { method: 'POST', fallbackMessage: 'run cleanup failed' },
      )
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['janitor'] })
    },
  })
}
