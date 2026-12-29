import { queryOptions, useQuery } from '@tanstack/react-query'
import type { ReleaseNotes } from '../types/deployCompare'
import { appKeys } from './apps'
import { apiRequest } from '../lib/apiRequest'

export const releaseNotesKeys = {
  notes: (appName: string, from: string, to: string | undefined) =>
    [
      ...appKeys.detail(appName),
      'deploys',
      'release-notes',
      from,
      to ?? 'latest',
    ] as const,
}

export async function fetchReleaseNotes(
  appName: string,
  from: string,
  to: string | undefined,
  signal?: AbortSignal,
): Promise<ReleaseNotes> {
  const params = new URLSearchParams({ from })
  if (to) {
    params.set('to', to)
  }
  return apiRequest<ReleaseNotes>(
    `/api/v1/apps/${encodeURIComponent(appName)}/deploys/release-notes?${params.toString()}`,
    { fallbackMessage: 'fetch release notes failed', signal },
  )
}

export function useReleaseNotes(
  appName: string,
  from: string,
  to: string | undefined,
  enabled: boolean,
) {
  return useQuery(
    queryOptions({
      queryKey: releaseNotesKeys.notes(appName, from, to),
      queryFn: ({ signal }) => fetchReleaseNotes(appName, from, to, signal),
      enabled,
    }),
  )
}
