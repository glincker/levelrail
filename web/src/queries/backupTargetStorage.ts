import { useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export type StorageClass = 'upload' | 'failed_delete' | 'unknown'

export type StorageItem = {
  id: string
  class: StorageClass
  key: string
  bytes: number
  modified: string
  kind: string
  resource?: string
  removable: boolean
  reason?: string
  error?: string
  newer_than_records?: boolean
}

export type StorageUsage = {
  kind: string
  resource: string
  objects: number
  bytes: number
}

export type StorageMissing = {
  history_id: string
  key: string
  kind: string
  resource: string
  bytes: number
  started_at: string
}

export type StorageReport = {
  checked_at: string
  partial: boolean
  objects: number
  bytes: number
  usage: StorageUsage[] | null
  items: StorageItem[] | null
  items_truncated: boolean
  old_versions: number
  old_version_bytes: number
  versioning: string
  versioning_known: boolean
  object_lock: boolean
  unsupported: string[] | null
  missing_checked: boolean
  missing: StorageMissing[] | null
  missing_truncated: boolean
}

export type StorageCheck = {
  target_id: string
  target_name: string
  state: 'none' | 'running' | 'done' | 'failed'
  error?: string
  report?: StorageReport
}

export type StorageCleanResult = {
  dry_run: boolean
  plan_hash: string
  items: StorageItem[] | null
  outcomes:
    { id: string; key: string; status: string; reason?: string }[] | null
  freed_bytes: number
}

export type StorageRetentionPlan = {
  delete_count: number
  freed_bytes: number
  versioning: string
  resources:
    | {
        kind: string
        resource: string
        delete_count: number
        keep_count: number
        freed_bytes: number
        stays: Record<string, number> | null
      }[]
    | null
}

// The translation that says what a delete does while a bucket keeps versions.
export function versioningNoteKey(
  versioning: string,
): 'versionedNote' | 'suspendedNote' | null {
  if (!versioning) return null
  return versioning === 'Suspended' ? 'suspendedNote' : 'versionedNote'
}

const POLL_MS = 2000

const base = (id: string) => `/api/v1/backup-targets/${encodeURIComponent(id)}`
const storageKey = (id: string) => ['backup-targets', 'storage', id] as const

export function useStorageCheck(id: string) {
  return useQuery({
    queryKey: storageKey(id),
    queryFn: ({ signal }) =>
      apiRequest<StorageCheck>(`${base(id)}/storage-check`, {
        method: 'GET',
        fallbackMessage: 'read storage check failed',
        signal,
      }),
    refetchInterval: (q) =>
      q.state.data?.state === 'running' ? POLL_MS : false,
  })
}

export function useStartStorageCheck(id: string) {
  const client = useQueryClient()
  return useApiMutation({
    fn: () =>
      apiRequest<StorageCheck>(`${base(id)}/storage-check`, {
        method: 'POST',
        fallbackMessage: 'storage check failed',
      }),
    invalidate: [],
    onSuccess: (data) => {
      client.setQueryData(storageKey(id), data)
    },
  })
}

export function useCleanStorage(id: string) {
  return useApiMutation({
    fn: (body: {
      items: string[]
      dry_run: boolean
      plan_hash?: string
      confirm?: string
    }) =>
      apiRequest<StorageCleanResult>(`${base(id)}/storage-check/clean`, {
        method: 'POST',
        body,
        fallbackMessage: 'cleanup failed',
      }),
    invalidate: (_body, data) => (data.dry_run ? [] : [storageKey(id)]),
  })
}

export function useStorageRetentionPlan(id: string) {
  return useApiMutation({
    fn: (body: { keep: number; days: number }) =>
      apiRequest<StorageRetentionPlan>(`${base(id)}/retention-plan`, {
        method: 'POST',
        body,
        fallbackMessage: 'retention plan failed',
      }),
    invalidate: [],
  })
}

// ref: c90326d6f896
