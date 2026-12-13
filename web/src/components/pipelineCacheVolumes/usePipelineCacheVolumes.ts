import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../../lib/apiError'
import { useApiMutation } from '../../queries/useApiMutation'

// Matches pipeline.CacheVolume and the prune result in internal/pipeline/cache_volumes.go.
export interface CacheVolume {
  name: string
  pr: boolean
  size_bytes: number
  created_at: string
  in_use: boolean
}

export interface CacheVolumeList {
  volumes: CacheVolume[]
  total_bytes: number
}

export interface CacheVolumePrune {
  dry_run: boolean
  limit_bytes: number
  total_bytes: number
  removed: CacheVolume[]
  freed_bytes: number
  over_bytes: number
}

export const cacheVolumeKeys = { all: ['pipeline-cache-volumes'] as const }

async function fail(res: Response, what: string): Promise<never> {
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${String(res.status)}`),
  )
}

export function usePipelineCacheVolumes() {
  return useQuery({
    queryKey: cacheVolumeKeys.all,
    retry: false,
    queryFn: async (): Promise<CacheVolumeList> => {
      const res = await fetch('/api/v1/pipelines/cache-volumes')
      if (!res.ok) return fail(res, 'fetch cache volumes')
      return (await res.json()) as CacheVolumeList
    },
  })
}

export function usePruneCacheVolumes() {
  return useApiMutation<CacheVolumePrune, void>({
    meta: { errorToast: false },
    invalidate: [cacheVolumeKeys.all],
    fn: async () => {
      const res = await fetch('/api/v1/pipelines/cache-volumes/prune', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ dry_run: false }),
      })
      if (!res.ok) return fail(res, 'prune cache volumes')
      return (await res.json()) as CacheVolumePrune
    },
  })
}

// ref: c5c07d6b2eff
