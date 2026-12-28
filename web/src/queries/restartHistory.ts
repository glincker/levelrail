// Query for GET /api/v1/apps/{name}/restarts, newest first.
import { queryOptions } from '@tanstack/react-query'
import { appKeys } from './apps'
import { apiRequest } from '../lib/apiRequest'
import { pollMs } from '@/lib/pollTier'

export interface AppRestart {
  at: string
  container: string
  exit_code?: number
  oom_killed: boolean
}

async function fetchAppRestarts(
  appName: string,
  signal?: AbortSignal,
): Promise<AppRestart[]> {
  return (
    await apiRequest<{ restarts: AppRestart[] }>(
      `/api/v1/apps/${encodeURIComponent(appName)}/restarts`,
      { fallbackMessage: 'fetch restart history failed', signal },
    )
  ).restarts
}

export function appRestartsQueryOptions(appName: string) {
  return queryOptions({
    queryKey: [...appKeys.detail(appName), 'restarts'] as const,
    queryFn: ({ signal }) => fetchAppRestarts(appName, signal),
    refetchInterval: pollMs('steady'),
  })
}

// ref: 29704f6323cd
