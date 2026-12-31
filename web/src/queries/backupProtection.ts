// Query-key factory, fetchers and mutations for backup health, restore
// drills, bucket protection and volume backup policy
// (internal/api/backup_protection.go).

import {
  queryOptions,
  useMutation,
  useQueries,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import {
  resolveRow,
  type RestoreRecord,
  type RestoreRow,
} from '../components/backups/restoreProgress'
import { cloneRestoreKeys, fetchCloneRestores } from './cloneRestore'
import {
  fetchVolumeCloneRestores,
  volumeCloneRestoreKeys,
} from './volumeCloneRestore'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type {
  AppRestoreToNodeItem,
  AppRestoreToNodeRequest,
  AppRestoreToNodeResponse,
  BackupDrill,
  BackupHealth,
  TargetProtection,
  VolumeBackupPolicy,
  VolumeRestoreToRequest,
  VolumeRestoreToResponse,
} from '../types/backupProtection'
import { readSignal } from '../lib/apiRequest'
import { withKeyedInit } from '../lib/idempotencyKey'

export const backupProtectionKeys = {
  all: ['backup-protection'] as const,
  health: () => [...backupProtectionKeys.all, 'health'] as const,
  drills: (filter: string) =>
    [...backupProtectionKeys.all, 'drills', filter] as const,
  policy: (app: string, volume: string) =>
    [...backupProtectionKeys.all, 'policy', app, volume] as const,
}

const RUNNING_POLL_INTERVAL_MS = 3_000

async function failure(res: Response, what: string): Promise<never> {
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${res.status}`),
  )
}

export async function fetchBackupHealth(
  signal?: AbortSignal,
): Promise<BackupHealth> {
  const res = await fetch('/api/v1/backups/health', {
    signal: readSignal(signal),
  })
  if (!res.ok) return failure(res, 'fetch backup health')
  const body = (await res.json()) as BackupHealth
  return {
    ...body,
    resources: body.resources ?? [],
    targets: body.targets ?? [],
  }
}

export function backupHealthQueryOptions() {
  return queryOptions({
    queryKey: backupProtectionKeys.health(),
    queryFn: ({ signal }) => fetchBackupHealth(signal),
  })
}

export function useBackupHealth() {
  return useQuery(backupHealthQueryOptions())
}

export interface DrillFilter {
  service?: string
  volume?: string
  database?: string
  limit?: number
}

export async function fetchBackupDrills(
  filter: DrillFilter,
  signal?: AbortSignal,
): Promise<BackupDrill[]> {
  const params = new URLSearchParams()
  if (filter.service) params.set('service', filter.service)
  if (filter.volume) params.set('volume', filter.volume)
  if (filter.database) params.set('database', filter.database)
  if (filter.limit) params.set('limit', String(filter.limit))
  const query = params.toString()
  const res = await fetch(`/api/v1/backups/drills${query ? `?${query}` : ''}`, {
    signal,
  })
  if (!res.ok) return failure(res, 'fetch restore drills')
  return ((await res.json()) as BackupDrill[] | null) ?? []
}

export function useBackupDrills(filter: DrillFilter = {}) {
  return useQuery({
    queryKey: backupProtectionKeys.drills(JSON.stringify(filter)),
    queryFn: ({ signal }) => fetchBackupDrills(filter, signal),
    refetchInterval: (query) =>
      query.state.data?.some((d) => d.status === 'running')
        ? RUNNING_POLL_INTERVAL_MS
        : false,
  })
}

export async function startBackupDrill(
  backupId: string,
): Promise<{ id: string }> {
  const res = await fetch('/api/v1/backups/drills', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ backup_id: backupId }),
  })
  if (!res.ok) return failure(res, 'start restore drill')
  return (await res.json()) as { id: string }
}

export function useStartBackupDrill() {
  const queryClient = useQueryClient()
  return useMutation<{ id: string }, ApiError, string>({
    mutationFn: startBackupDrill,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: backupProtectionKeys.all })
    },
  })
}

export function useRefreshBackupProtection() {
  const queryClient = useQueryClient()
  return useMutation<TargetProtection[], ApiError, void>({
    mutationFn: async () => {
      const res = await fetch('/api/v1/backups/protection/refresh', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: '{}',
      })
      if (!res.ok) return failure(res, 'probe backup buckets')
      return ((await res.json()) as TargetProtection[] | null) ?? []
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: backupProtectionKeys.health(),
      })
    },
  })
}

function policyPath(app: string, volume: string): string {
  return `/api/v1/apps/${encodeURIComponent(app)}/volumes/${encodeURIComponent(volume)}/backup-policy`
}

export function volumeBackupPolicyQueryOptions(app: string, volume: string) {
  return queryOptions({
    queryKey: backupProtectionKeys.policy(app, volume),
    queryFn: async ({ signal }): Promise<VolumeBackupPolicy> => {
      const res = await fetch(policyPath(app, volume), {
        signal: readSignal(signal),
      })
      if (!res.ok) return failure(res, 'fetch volume backup policy')
      return (await res.json()) as VolumeBackupPolicy
    },
  })
}

export function useVolumeBackupPolicy(
  app: string,
  volume: string,
  enabled: boolean,
) {
  return useQuery({ ...volumeBackupPolicyQueryOptions(app, volume), enabled })
}

export function useSetVolumeBackupPolicy(app: string, volume: string) {
  const queryClient = useQueryClient()
  return useMutation<VolumeBackupPolicy, ApiError, VolumeBackupPolicy>({
    mutationFn: async (policy) => {
      const res = await fetch(policyPath(app, volume), {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(policy),
      })
      if (!res.ok) return failure(res, 'save volume backup policy')
      return (await res.json()) as VolumeBackupPolicy
    },
    onSuccess: (saved) => {
      queryClient.setQueryData(backupProtectionKeys.policy(app, volume), saved)
    },
  })
}

export function useRestoreVolumeTo(app: string, volume: string) {
  const queryClient = useQueryClient()
  return useMutation<VolumeRestoreToResponse, ApiError, VolumeRestoreToRequest>(
    {
      mutationFn: async (req) => {
        const path = `/api/v1/apps/${encodeURIComponent(app)}/volumes/${encodeURIComponent(volume)}/restore-to`
        return withKeyedInit(
          path,
          {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(req),
          },
          async (init) => {
            const res = await fetch(path, init)
            if (!res.ok) return failure(res, 'restore volume')
            return (await res.json()) as VolumeRestoreToResponse
          },
        )
      },
      onSuccess: () => {
        void queryClient.invalidateQueries({
          queryKey: ['apps', app, 'volumes', volume, 'clone-restores'],
        })
      },
    },
  )
}

// useRestoreAppToNode plans (dry_run) or starts the restore of an app's
// volumes and databases onto a node (POST /api/v1/apps/{name}/restore-to-node).
export function useRestoreAppToNode(app: string) {
  return useMutation<
    AppRestoreToNodeResponse,
    ApiError,
    AppRestoreToNodeRequest
  >({
    mutationFn: async (req) => {
      const path = `/api/v1/apps/${encodeURIComponent(app)}/restore-to-node`
      return withKeyedInit(
        path,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(req),
        },
        async (init) => {
          const res = await fetch(path, init)
          if (!res.ok) return failure(res, 'restore app to node')
          return (await res.json()) as AppRestoreToNodeResponse
        },
      )
    },
  })
}

// useRestoreAppProgress follows each started item in its restore history.
export function useRestoreAppProgress(
  app: string,
  items: AppRestoreToNodeItem[],
): RestoreRow[] {
  return useQueries({
    queries: items.map((item) => ({
      queryKey:
        item.kind === 'database'
          ? cloneRestoreKeys.list(item.source)
          : volumeCloneRestoreKeys.list(app, item.source),
      queryFn: ({ signal }): Promise<RestoreRecord[]> =>
        item.kind === 'database'
          ? fetchCloneRestores(item.source, signal)
          : fetchVolumeCloneRestores(app, item.source, signal),
      enabled: item.status === 'started',
      refetchInterval: (query: { state: { data?: RestoreRecord[] } }) =>
        resolveRow(item, query.state.data).status === 'started'
          ? RUNNING_POLL_INTERVAL_MS
          : false,
    })),
    combine: (results) =>
      items.map((item, i) => resolveRow(item, results[i]?.data)),
  })
}

export interface RetentionPreviewItem {
  id: string
  at: string
  size_bytes: number
  action: 'keep' | 'delete'
  reasons?: string[]
}

export interface RetentionPreview {
  active: boolean
  delete_count: number
  keep_count: number
  freed_bytes: number
  items: RetentionPreviewItem[]
}

export function useRetentionPreview(
  app: string,
  volume: string,
  counts: { daily: number; weekly: number; monthly: number },
) {
  return useQuery({
    queryKey: ['backup-retention-preview', app, volume, counts],
    queryFn: async (): Promise<RetentionPreview> => {
      const res = await fetch(`${policyPath(app, volume)}/preview`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          retain_daily: counts.daily,
          retain_weekly: counts.weekly,
          retain_monthly: counts.monthly,
        }),
      })
      if (!res.ok) return failure(res, 'preview backup retention')
      return (await res.json()) as RetentionPreview
    },
  })
}
