// Data sources for the Settings > Updates release history and rollback
// preview (internal/api/updates_releases.go), and the one-click rollback start.

import {
  queryOptions,
  useMutation,
  useQueryClient,
} from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { updatesKeys, type UpgradeCheck } from './updates'

export type HistoryView = 'stable' | 'beta' | 'all'

export type SchemaVerdict =
  'binary_only' | 'forward' | 'restore_required' | 'unknown'

export interface ReleaseHistoryItem {
  version: string
  url: string
  published_at: string
  channel: 'stable' | 'beta'
  running: boolean
  retained: boolean
  asset_name: string
  asset_available: boolean
  asset_size: number
  signed: boolean
  schema_version: number | null
  schema_source: 'retained' | 'manifest' | 'unknown'
  verdict: SchemaVerdict
  state?: string
  notes: string
}

export interface ReleaseHistory {
  current_version: string
  current_schema_version: number | null
  channel: string
  view: HistoryView
  github_reachable: boolean
  releases: ReleaseHistoryItem[]
  retained_only: ReleaseHistoryItem[]
}

export interface RollbackBackup {
  name: string
  created_at: string
  schema_version: number
  compatible: boolean
}

export interface RollbackChange {
  version: string
  notes: string
}

export interface RollbackPlan {
  current_version: string
  current_schema_version: number
  target: {
    version: string
    schema_version: number
    schema_source: string
    retained: boolean
  }
  verdict: SchemaVerdict
  steps: string[]
  warnings: string[]
  downtime_seconds: number
  restore_required: boolean
  backups: RollbackBackup[]
  data_loss_since?: string
  command: string
  restore_command?: string
  fetch_command?: string
  checks: UpgradeCheck[]
  blocked: boolean
  changes: RollbackChange[]
  notes: string
  one_click: boolean
  one_click_reason?: string
}

async function getJSON<T>(
  url: string,
  what: string,
  signal?: AbortSignal,
): Promise<T> {
  return apiRequest<T>(url, { fallbackMessage: `${what} failed`, signal })
}

export function releaseHistoryQueryOptions(view: HistoryView | null) {
  return queryOptions({
    queryKey: [...updatesKeys.all, 'releases', view ?? 'default'] as const,
    queryFn: ({ signal }) =>
      getJSON<ReleaseHistory>(
        view
          ? `/api/v1/updates/releases?channel=${view}`
          : '/api/v1/updates/releases',
        'fetch release history',
        signal,
      ),
    staleTime: 60_000,
  })
}

export function rollbackPlanQueryOptions(version: string | null) {
  return queryOptions({
    queryKey: [...updatesKeys.all, 'rollback-plan', version] as const,
    queryFn: ({ signal }) =>
      getJSON<RollbackPlan>(
        `/api/v1/updates/rollback-plan?version=${encodeURIComponent(version ?? '')}`,
        'fetch rollback plan',
        signal,
      ),
    enabled: version !== null,
  })
}

export interface DoctorCheck {
  code: string
  name: string
  status: 'ok' | 'warn' | 'fail'
  message: string
}

export interface DoctorReport {
  ok: boolean
  checks: DoctorCheck[]
}

export function doctorQueryOptions() {
  return queryOptions({
    queryKey: ['system', 'doctor', 'post-upgrade'] as const,
    queryFn: ({ signal }) =>
      getJSON<DoctorReport>(
        '/api/v1/system/doctor',
        'run health verification',
        signal,
      ),
    enabled: false,
    staleTime: 0,
  })
}

export type SmokeStatus = 'pass' | 'warn' | 'fail' | 'skipped'

export interface SmokeItem {
  id: 'apps' | 'domains' | 'certificates' | 'backups'
  status: SmokeStatus
  message: string
}

export interface SmokeReport {
  ok: boolean
  checked_at: string
  items: SmokeItem[]
}

// The fixed post-upgrade tour: apps, domains, certificates, backups.
export function smokeQueryOptions() {
  return queryOptions({
    queryKey: ['updates', 'self-upgrade', 'smoke'] as const,
    queryFn: ({ signal }) =>
      getJSON<SmokeReport>(
        '/api/v1/updates/self-upgrade/smoke',
        'run post-upgrade smoke check',
        signal,
      ),
    enabled: false,
    staleTime: 0,
  })
}

export function useStartRollback() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: async (
      version: string,
    ): Promise<{ status: string; target_version: string }> => {
      return apiRequest<{ status: string; target_version: string }>(
        '/api/v1/updates/rollback',
        {
          method: 'POST',
          body: { version, confirm: version },
          fallbackMessage: 'start rollback failed',
        },
      )
    },
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: updatesKeys.all }),
  })
}
