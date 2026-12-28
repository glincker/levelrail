import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

// Matches internal/api's volumeSnapshotsResource.
export interface VolumeSnapshots {
  supported: boolean
  reason?: string
  snapshots: { name: string; at: string }[]
}

export interface RollbackPreview {
  destroys: string[]
  used_by: string[]
}

const path = (volume: string) =>
  `/api/v1/system/volumes/${encodeURIComponent(volume)}/fs-snapshots`

const key = (volume: string) => ['volume-snapshots', volume] as const

export function useVolumeSnapshots(volume: string) {
  return useQuery({
    queryKey: key(volume),
    queryFn: ({ signal }) =>
      apiRequest<VolumeSnapshots>(path(volume), {
        signal,
        fallbackMessage: 'list snapshots failed',
      }),
    enabled: volume !== '',
    retry: false,
  })
}

export function useRollbackPreview(volume: string, snapshot: string) {
  return useQuery({
    queryKey: [...key(volume), snapshot, 'preview'],
    queryFn: ({ signal }) =>
      apiRequest<RollbackPreview>(
        `${path(volume)}/${encodeURIComponent(snapshot)}/rollback`,
        { signal, fallbackMessage: 'preview rollback failed' },
      ),
    retry: false,
    gcTime: 0,
  })
}

export function useCreateSnapshot(volume: string) {
  return useApiMutation({
    fn: () =>
      apiRequest(path(volume), {
        method: 'POST',
        fallbackMessage: 'snapshot failed',
      }),
    invalidate: [key(volume)],
  })
}

export interface PrunePlan {
  snapshots: string[]
  replaced: string[]
}

export function usePrunePreview(volume: string, keep: number) {
  return useQuery({
    queryKey: [...key(volume), 'prune', keep],
    queryFn: ({ signal }) =>
      apiRequest<PrunePlan>(`${path(volume)}/prune?keep=${keep}`, {
        signal,
        fallbackMessage: 'preview cleanup failed',
      }),
    enabled: keep > 0,
    retry: false,
    gcTime: 0,
  })
}

export function usePrune(volume: string) {
  return useApiMutation({
    fn: ({ keep, plan }: { keep: number; plan: PrunePlan }) =>
      apiRequest(`${path(volume)}/prune`, {
        method: 'POST',
        body: { confirm: volume, keep, ...plan },
        fallbackMessage: 'cleanup failed',
      }),
    invalidate: [key(volume)],
  })
}

export function useRollback(volume: string) {
  return useApiMutation({
    fn: ({ snapshot, destroys }: { snapshot: string; destroys: string[] }) =>
      apiRequest(`${path(volume)}/${encodeURIComponent(snapshot)}/rollback`, {
        method: 'POST',
        body: { confirm: volume, destroys },
        fallbackMessage: 'rollback failed',
      }),
    invalidate: [key(volume)],
  })
}

// ref: a9ea07e36ed5
