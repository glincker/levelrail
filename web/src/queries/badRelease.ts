import { useQuery } from '@tanstack/react-query'
import type { BadReleaseReport } from '../types/badRelease'
import { apiRequest } from '../lib/apiRequest'
import { appKeys } from './apps'

export async function fetchBadRelease(
  name: string,
  signal?: AbortSignal,
): Promise<BadReleaseReport> {
  return apiRequest<BadReleaseReport>(
    `/api/v1/apps/${encodeURIComponent(name)}/bad-release`,
    { fallbackMessage: 'compare releases', signal },
  )
}

// Disabled on purpose: the comparison reads every release window, so only refetch() runs it.
export function useBadRelease(name: string) {
  return useQuery({
    queryKey: [...appKeys.detail(name), 'bad-release'] as const,
    queryFn: ({ signal }) => fetchBadRelease(name, signal),
    enabled: false,
    retry: false,
  })
}

// ref: c0da69f11f66
