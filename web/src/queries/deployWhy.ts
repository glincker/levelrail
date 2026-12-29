import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { DeployWhy } from '../types/deployWhy'
import { readSignal } from '../lib/apiRequest'

export const deployWhyKeys = {
  one: (id: string) => ['deploy-why', id] as const,
}

async function fetchDeployWhy(
  id: string,
  signal?: AbortSignal,
): Promise<DeployWhy> {
  const res = await fetch(`/api/v1/deploys/${encodeURIComponent(id)}/why`, {
    signal: readSignal(signal),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `deploy why failed: ${String(res.status)}`),
    )
  }
  return (await res.json()) as DeployWhy
}

export function deployWhyOptions(id: string) {
  return queryOptions({
    queryKey: deployWhyKeys.one(id),
    queryFn: ({ signal }) => fetchDeployWhy(id, signal),
    staleTime: 60_000,
  })
}

/** Loads only once the panel is opened, so a long history does not mine every failed row. */
export function useDeployWhy(id: string, enabled: boolean) {
  return useQuery({ ...deployWhyOptions(id), enabled })
}
