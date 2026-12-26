// Named volumes of this instance: GET /api/v1/system/volumes (internal/api/system_volumes.go).
import { queryOptions, useQuery } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { ApiError, readErrorMessage } from '../lib/apiError'

export const systemVolumeKeys = {
  all: ['system-volumes'] as const,
}

export interface SystemVolume {
  name: string
  size_bytes?: number
  created_at?: string
  owner?: string
  mounted: boolean
  used_by?: string[]
  protected?: boolean
}

export async function fetchSystemVolumes(): Promise<SystemVolume[]> {
  const res = await fetch('/api/v1/system/volumes')
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `list volumes failed: ${res.status}`),
    )
  }
  return ((await res.json()) as SystemVolume[] | null) ?? []
}

export function systemVolumesQueryOptions() {
  return queryOptions({
    queryKey: systemVolumeKeys.all,
    queryFn: fetchSystemVolumes,
    staleTime: 15_000,
  })
}

export function useSystemVolumes() {
  return useQuery({ ...systemVolumesQueryOptions(), retry: false })
}

export interface DeleteVolumeInput {
  name: string
  // An owned volume needs force plus the typed name; the server rejects it otherwise.
  force: boolean
  // Set for the copy a move left behind, so the server verifies it before removing.
  moveId?: string
}

export function deleteSystemVolumeUrl({
  name,
  force,
  moveId,
}: DeleteVolumeInput) {
  const base = `/api/v1/system/volumes/${encodeURIComponent(name)}`
  const q = new URLSearchParams()
  if (force) {
    q.set('force', 'true')
    q.set('confirm', name)
  }
  if (moveId) q.set('move_id', moveId)
  return q.size > 0 ? `${base}?${q.toString()}` : base
}

export async function deleteSystemVolume(
  input: DeleteVolumeInput,
): Promise<void> {
  const res = await fetch(deleteSystemVolumeUrl(input), { method: 'DELETE' })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `remove volume failed: ${res.status}`),
    )
  }
}

export function useDeleteSystemVolume() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: deleteSystemVolume,
    invalidate: [systemVolumeKeys.all],
  })
}

// Owned means an app or database claims it, so the server wants force plus the typed name.
export function isOwnedVolume(v: SystemVolume): boolean {
  return Boolean(v.owner) || (v.used_by?.length ?? 0) > 0
}

// ref: 5702e49c9870
