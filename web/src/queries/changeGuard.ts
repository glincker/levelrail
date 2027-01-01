// Verdict on the last config change (GET /apps/{name}/change-guard,
// internal/api/app_change_guard.go). Nothing is ever reverted.

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { pollMs } from '@/lib/pollTier'
import { readSignal } from '../lib/apiRequest'

export interface ChangeGuard {
  app: string
  revision: number
  verdict: 'ok' | 'suspect' | 'cannot_tell'
  final: boolean
  message: string
}

export async function fetchChangeGuard(
  app: string,
  signal?: AbortSignal,
): Promise<ChangeGuard | null> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(app)}/change-guard`,
    { signal: readSignal(signal) },
  )
  if (res.status === 404 || res.status === 501) return null
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch change guard failed: ${res.status}`),
    )
  }
  return (await res.json()) as ChangeGuard
}

export function useChangeGuard(app: string, enabled = true) {
  return useQuery({
    queryKey: ['app-change-guard', app],
    queryFn: ({ signal }) => fetchChangeGuard(app, signal),
    enabled,
    retry: false,
    staleTime: pollMs('steady'),
    refetchInterval: pollMs('steady'),
  })
}

// ref: bec1acaf145f
