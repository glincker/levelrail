// Fetchers for /api/v1/apps/{name}/build-cache (internal/api/apps_build_cache.go).

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface AppBuildCache {
  cache_id: string
  size_bytes: number
  record_count: number
  in_use: boolean
  last_used_at?: string
}

export interface AppBuildCacheClearResult {
  cache_id: string
  freed_bytes: number
  removed_count: number
}

export const appBuildCacheKey = (app: string) =>
  ['apps', app, 'build-cache'] as const

const path = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/build-cache`

function request<T>(url: string, init?: RequestInit): Promise<T> {
  return apiRequest<T>(url, {
    method: init?.method,
    fallbackMessage: 'build cache request failed',
    signal: init?.signal ?? undefined,
  })
}

export function useAppBuildCache(app: string) {
  return useQuery({
    queryKey: appBuildCacheKey(app),
    queryFn: ({ signal }) => request<AppBuildCache>(path(app), { signal }),
    staleTime: 10_000,
    retry: false,
  })
}

export interface AppBuildCacheReclaimResult {
  freed_bytes: number
  removed_count: number
}

export function useReclaimAppBuildCache(app: string) {
  const qc = useQueryClient()
  return useMutation<AppBuildCacheReclaimResult, Error>({
    meta: { errorToast: false },
    mutationFn: () =>
      request<AppBuildCacheReclaimResult>(`${path(app)}/reclaim`, {
        method: 'POST',
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: appBuildCacheKey(app) })
    },
  })
}

export function useClearAppBuildCache(app: string) {
  const qc = useQueryClient()
  return useMutation<AppBuildCacheClearResult, Error>({
    mutationFn: () =>
      request<AppBuildCacheClearResult>(path(app), { method: 'DELETE' }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: appBuildCacheKey(app) })
    },
  })
}
