import { useQuery } from '@tanstack/react-query'
import type { AppReleasesResponse } from '../types/appRelease'
import { fetchAllPages } from '../lib/fetchAllPages'
import { appKeys } from './apps'

export const appReleasesKeys = {
  list: (appName: string) => [...appKeys.detail(appName), 'releases'] as const,
}

// 404/501 mean release tracking is off; treated as an empty list so the
// section simply stays hidden.
export async function fetchAppReleases(
  appName: string,
  signal?: AbortSignal,
): Promise<AppReleasesResponse> {
  const pages = await fetchAllPages<AppReleasesResponse>(
    `/api/v1/apps/${encodeURIComponent(appName)}/releases`,
    (b) => b.releases?.length ?? 0,
    'fetch app releases',
    [404, 501],
    signal,
  )
  const [first] = pages
  if (!first) return { releases: [] }
  return {
    ...first,
    releases: pages.flatMap((b) => b.releases ?? []),
  }
}

export function useAppReleases(appName: string) {
  return useQuery({
    queryKey: appReleasesKeys.list(appName),
    queryFn: ({ signal }) => fetchAppReleases(appName, signal),
    retry: false,
  })
}
