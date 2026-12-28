// GET /api/v1/topology: the project topology graph across the whole install.

import { queryOptions } from '@tanstack/react-query'
import type { ProjectTopologyGraph } from '../types/projectTopology'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'

async function fetchInstallTopology(
  signal?: AbortSignal,
): Promise<ProjectTopologyGraph> {
  const res = await fetch('/api/v1/topology', { signal: readSignal(signal) })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch topology failed: ${res.status}`),
    )
  }
  return (await res.json()) as ProjectTopologyGraph
}

export function installTopologyQueryOptions() {
  return queryOptions({
    queryKey: ['install-topology'] as const,
    queryFn: ({ signal }) => fetchInstallTopology(signal),
  })
}

// ref: 14d41ca8850d
