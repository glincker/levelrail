// Query-key factory and fetcher for GET /api/v1/changelog
// (internal/api/changelog.go's handleGetChangelog): recent release
// notes parsed from the control plane's own CHANGELOG.md, the
// dashboard's "What's new" panel data source.

import { queryOptions } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface ChangelogEntry {
  version: string
  date: string
  bullets: string[]
}

export interface ChangelogResponse {
  current_version: string
  entries: ChangelogEntry[]
}

export const changelogKeys = {
  all: ['changelog'] as const,
}

export async function fetchChangelog(
  signal?: AbortSignal,
): Promise<ChangelogResponse> {
  return apiRequest<ChangelogResponse>('/api/v1/changelog', {
    fallbackMessage: 'fetch changelog failed',
    signal,
  })
}

export function changelogQueryOptions() {
  return queryOptions({
    queryKey: changelogKeys.all,
    queryFn: ({ signal }) => fetchChangelog(signal),
    staleTime: 5 * 60_000,
  })
}
