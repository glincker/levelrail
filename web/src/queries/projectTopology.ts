// Query-key factory and fetcher for GET /api/v1/projects/{id}/topology
// (internal/api/topology.go), mirroring queries/networkTopology.ts's own
// shape: AbilityRead-gated, one request, no mutations.

import { queryOptions, useSuspenseQuery } from '@tanstack/react-query'
import type { ProjectTopologyGraph } from '../types/projectTopology'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { pollMs } from '@/lib/pollTier'
import { readSignal } from '../lib/apiRequest'

export const projectTopologyKeys = {
  all: ['project-topology'] as const,
  detail: (projectId: string) =>
    [...projectTopologyKeys.all, projectId] as const,
}

export async function fetchProjectTopology(
  projectId: string,
  signal?: AbortSignal,
): Promise<ProjectTopologyGraph> {
  const res = await fetch(
    `/api/v1/projects/${encodeURIComponent(projectId)}/topology`,
    { signal: readSignal(signal) },
  )
  if (res.status === 404) {
    throw new ApiError(404, `project not found: ${projectId}`)
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `fetch project topology failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as ProjectTopologyGraph
}

export function projectTopologyQueryOptions(projectId: string) {
  return queryOptions({
    queryKey: projectTopologyKeys.detail(projectId),
    queryFn: ({ signal }) => fetchProjectTopology(projectId, signal),
  })
}

// The canvas shows live status badges, so it re-polls on a short interval.
export function useLiveProjectTopology(projectId: string) {
  return useSuspenseQuery({
    ...projectTopologyQueryOptions(projectId),
    refetchInterval: pollMs('steady'),
  })
}

export function useProjectTopology(projectId: string) {
  return useSuspenseQuery(projectTopologyQueryOptions(projectId))
}
