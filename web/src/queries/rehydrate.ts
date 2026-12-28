import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'

// Poll cadence while a run is in flight; settled state stops polling.
const POLL_2000_MS = 2000

export type RehydrateItemStatus =
  'planned' | 'running' | 'succeeded' | 'failed' | 'skipped' | 'blocked'

export type RehydrateState =
  'planned' | 'running' | 'succeeded' | 'partial' | 'failed'

export interface RehydrateBackup {
  id: string
  finished_at: string
  size_bytes: number
  age_seconds: number
}

export interface RehydrateItem {
  id: string
  kind: 'database' | 'volume'
  app?: string
  volume?: string
  database?: string
  engine?: string
  status: RehydrateItemStatus
  reason?: string
  backup?: RehydrateBackup
  restore_id?: string
  error?: string
}

export interface RehydrateSummary {
  total: number
  restorable: number
  succeeded: number
  failed: number
  skipped: number
  blocked: number
  worst_backup_age_seconds: number
  estimate_seconds?: number
}

export type RecoveryResult =
  'recovered' | 'not_recovered' | 'no_backup' | 'unknown' | 'nothing_to_recover'

export type RecoveryReason =
  | 'no_backup'
  | 'backup_too_old'
  | 'backup_empty'
  | 'newest_backup_empty'
  | 'engine_keeps_no_data'
  | 'not_retried'
  | 'skipped_by_user'
  | 'volume_has_data'
  | 'low_disk'
  | 'canceled'
  | 'not_covered'
  | 'restore_failed'
  | 'interrupted'
  | 'in_progress'
  | 'report_predates_restore'

export interface RecoveryOutcomeItem {
  id: string
  result: RecoveryResult
  reason?: RecoveryReason
  data_as_of?: string
}

export interface RecoveryOutcomeData {
  final: boolean
  recovered: number
  not_recovered: number
  no_backup: number
  unknown: number
  nothing_to_recover: number
  oldest_data_as_of?: string
  items: RecoveryOutcomeItem[]
}

export interface RehydrateReport {
  id: string
  mode: 'plan' | 'run'
  state: RehydrateState
  generated_at: string
  finished_at?: string
  max_backup_age_seconds: number
  concurrency: number
  allow_stale: boolean
  items: RehydrateItem[]
  summary: RehydrateSummary
  held_apps?: { app: string; released: boolean; reason?: string }[]
  // Set on reports of a run only.
  outcome?: RecoveryOutcomeData
}

const BASE = '/api/v1/control-plane/rehydrate'

export const rehydrateKeys = {
  report: () => ['control-plane-rehydrate', 'report'] as const,
}

async function request<T>(
  path: string,
  init: RequestInit | undefined,
  what: string,
): Promise<T> {
  const res = await fetch(BASE + path, init)
  if (!res.ok) {
    const body = (await res
      .clone()
      .json()
      .catch(() => null)) as { code?: string } | null
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
      body?.code ? { code: body.code } : undefined,
    )
  }
  return (await res.json()) as T
}

export interface RehydrateRunInput {
  allowStale: boolean
  onlyFailed?: boolean
  items?: string[]
  skip?: string[]
  overwrite?: string[]
}

function post(input: RehydrateRunInput): RequestInit {
  return {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      allow_stale: input.allowStale,
      only_failed: input.onlyFailed || undefined,
      items: input.items,
      skip: input.skip,
      overwrite: input.overwrite,
    }),
  }
}

export const rehydrateStepUp = {
  action: 'manage',
  app: 'data-recovery',
} as const

// A 404 means no run has happened yet, which is a normal empty state.
export function useRehydrateReport(enabled = true) {
  return useQuery({
    enabled,
    queryKey: rehydrateKeys.report(),
    queryFn: async ({ signal }): Promise<RehydrateReport | null> => {
      try {
        return await request<RehydrateReport>(
          '/report',
          { signal: readSignal(signal) },
          'load report',
        )
      } catch (err) {
        if (err instanceof ApiError && err.status === 404) return null
        throw err
      }
    },
    retry: false,
    refetchInterval: (query) =>
      query.state.data?.state === 'running' ? POLL_2000_MS : false,
  })
}

export function useRehydratePlan() {
  return useMutation<RehydrateReport, Error, boolean>({
    mutationFn: (allowStale) =>
      request<RehydrateReport>('/plan', post({ allowStale }), 'plan'),
  })
}

export function useRehydrateRun() {
  const qc = useQueryClient()
  return useMutation<RehydrateReport, Error, RehydrateRunInput>({
    mutationFn: (input) =>
      request<RehydrateReport>('/run', post(input), 'start recovery'),
    onSuccess: () => qc.invalidateQueries({ queryKey: rehydrateKeys.report() }),
  })
}

export function useRehydrateCancel() {
  const qc = useQueryClient()
  return useMutation<RehydrateReport, Error, void>({
    mutationFn: () =>
      request<RehydrateReport>(
        '/cancel',
        { method: 'POST' },
        'cancel recovery',
      ),
    onSuccess: () => qc.invalidateQueries({ queryKey: rehydrateKeys.report() }),
  })
}
