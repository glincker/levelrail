import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type {
  DeployEventComparison,
  DeployEventTimeline,
} from '../types/deployEvents'
import { readSignal } from '../lib/apiRequest'

export const deployEventKeys = {
  compare: (id: string, other: string) =>
    ['deploy-events', 'compare', id, other] as const,
}

async function fetchComparison(
  id: string,
  other: string,
  signal?: AbortSignal,
): Promise<DeployEventComparison> {
  const res = await fetch(
    `/api/v1/deployments/${encodeURIComponent(id)}/timeline/compare?with=${encodeURIComponent(other)}`,
    { signal: readSignal(signal) },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `deploy timeline compare failed: ${String(res.status)}`,
      ),
    )
  }
  return (await res.json()) as DeployEventComparison
}

export function deployEventCompareOptions(id: string, other: string) {
  return queryOptions({
    queryKey: deployEventKeys.compare(id, other),
    queryFn: ({ signal }) => fetchComparison(id, other, signal),
    staleTime: 30_000,
  })
}

export function useDeployEventComparison(id: string, other: string) {
  return useQuery({
    ...deployEventCompareOptions(id, other),
    enabled: other !== '',
  })
}

async function fetchTimeline(
  id: string,
  signal?: AbortSignal,
): Promise<DeployEventTimeline> {
  const res = await fetch(
    `/api/v1/deployments/${encodeURIComponent(id)}/timeline`,
    { signal: readSignal(signal) },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `deploy timeline failed: ${String(res.status)}`,
      ),
    )
  }
  return (await res.json()) as DeployEventTimeline
}

export function useDeployTimeline(id: string) {
  return useQuery({
    queryKey: ['deploy-events', 'timeline', id] as const,
    queryFn: ({ signal }) => fetchTimeline(id, signal),
    staleTime: 30_000,
    retry: false,
    enabled: id !== '',
  })
}
