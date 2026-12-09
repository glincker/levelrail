import { useQuery } from '@tanstack/react-query'
import type { BadReleaseReport } from '../types/badRelease'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { appKeys } from './apps'

export async function fetchBadRelease(name: string): Promise<BadReleaseReport> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(name)}/bad-release`,
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `compare releases: ${res.status}`),
    )
  }
  return (await res.json()) as BadReleaseReport
}

// Disabled on purpose: the comparison reads every release window, so only refetch() runs it.
export function useBadRelease(name: string) {
  return useQuery({
    queryKey: [...appKeys.detail(name), 'bad-release'] as const,
    queryFn: () => fetchBadRelease(name),
    enabled: false,
    retry: false,
  })
}

// ref: c0da69f11f66
