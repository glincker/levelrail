import { useQuery } from '@tanstack/react-query'
import type { AppContainerChanges } from '../types/containerChanges'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { appKeys } from './apps'

export async function fetchContainerChanges(
  name: string,
): Promise<AppContainerChanges> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(name)}/container-changes`,
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch container changes: ${res.status}`),
    )
  }
  return (await res.json()) as AppContainerChanges
}

// Disabled on purpose: the diff is expensive, so only refetch() runs it.
export function useContainerChanges(name: string) {
  return useQuery({
    queryKey: [...appKeys.detail(name), 'container-changes'] as const,
    queryFn: () => fetchContainerChanges(name),
    enabled: false,
    retry: false,
  })
}

// ref: 2b1b3098ec07
