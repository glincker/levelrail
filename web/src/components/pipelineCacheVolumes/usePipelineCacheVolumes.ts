import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../../lib/apiRequest'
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

export function usePipelineCacheVolumes() {
  return useQuery({
    queryKey: cacheVolumeKeys.all,
    retry: false,
    queryFn: () =>
      apiRequest<CacheVolumeList>('/api/v1/pipelines/cache-volumes', {
        fallbackMessage: 'fetch cache volumes failed',
      }),
  })
}

export function usePruneCacheVolumes() {
  return useApiMutation<CacheVolumePrune, void>({
    meta: { errorToast: false },
    invalidate: [cacheVolumeKeys.all],
    fn: () =>
      apiRequest<CacheVolumePrune>('/api/v1/pipelines/cache-volumes/prune', {
        method: 'POST',
        body: { dry_run: false },
        fallbackMessage: 'prune cache volumes failed',
      }),
  })
}

// ref: c5c07d6b2eff
