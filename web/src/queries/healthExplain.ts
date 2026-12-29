// Query for GET /api/v1/apps/{name}/health-explain, the "why is this red or amber" line.
import { queryOptions, useQuery } from '@tanstack/react-query'
import type { AppHealthExplain } from '../types/healthExplain'
import { appKeys } from './apps'
import { apiRequest } from '../lib/apiRequest'
import { pollMs } from '@/lib/pollTier'

export const healthExplainKeys = {
  detail: (appName: string) =>
    [...appKeys.detail(appName), 'health-explain'] as const,
}

export async function fetchAppHealthExplain(
  appName: string,
  signal?: AbortSignal,
): Promise<AppHealthExplain> {
  return apiRequest<AppHealthExplain>(
    `/api/v1/apps/${encodeURIComponent(appName)}/health-explain`,
    { fallbackMessage: 'fetch health explain failed', signal },
  )
}

export function useAppHealthExplain(appName: string, enabled = true) {
  return useQuery(
    queryOptions({
      queryKey: healthExplainKeys.detail(appName),
      queryFn: ({ signal }) => fetchAppHealthExplain(appName, signal),
      refetchInterval: pollMs('steady'),
      enabled,
    }),
  )
}
