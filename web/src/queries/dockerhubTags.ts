// Fetcher for GET /api/v1/registries/dockerhub/tags (internal/api/dockerhub_tag_browse.go):
// tags with size and update time plus the pull limit left, for the new app image field.

import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { DockerHubLimits } from '../types/dockerHubAccount'

export interface DockerHubTagEntry {
  name: string
  size_bytes: number
  updated_at?: string
  digest?: string
  architectures: string[]
}

export interface DockerHubTagBrowse {
  image: string
  authenticated: boolean
  tags: DockerHubTagEntry[]
  has_more: boolean
  pull_limit: DockerHubLimits | null
  cached: boolean
}

export const dockerHubTagBrowseKeys = {
  browse: (image: string, prefix: string) =>
    ['dockerhub', 'tag-browse', image, prefix] as const,
}

export async function fetchDockerHubTagBrowse(
  image: string,
  prefix: string,
): Promise<DockerHubTagBrowse> {
  const params = new URLSearchParams({ image })
  if (prefix) params.set('q', prefix)
  const res = await fetch(`/api/v1/registries/dockerhub/tags?${params}`)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `docker hub tags failed: ${res.status}`),
    )
  }
  return (await res.json()) as DockerHubTagBrowse
}

export function useDockerHubTagBrowse(
  image: string,
  prefix: string,
  enabled: boolean,
) {
  return useQuery(
    queryOptions({
      queryKey: dockerHubTagBrowseKeys.browse(image, prefix),
      queryFn: () => fetchDockerHubTagBrowse(image, prefix),
      enabled: enabled && image !== '',
      retry: false,
      staleTime: 60_000,
    }),
  )
}
