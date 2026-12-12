// Query for GET /api/v1/apps/{name}/restarts, newest first.
import { queryOptions } from '@tanstack/react-query'
import { appKeys } from './apps'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { pollMs } from '@/lib/pollTier'

export interface AppRestart {
  at: string
  container: string
  exit_code?: number
  oom_killed: boolean
}

async function fetchAppRestarts(appName: string): Promise<AppRestart[]> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(appName)}/restarts`,
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `fetch restart history failed: ${res.status}`,
      ),
    )
  }
  return ((await res.json()) as { restarts: AppRestart[] }).restarts
}

export function appRestartsQueryOptions(appName: string) {
  return queryOptions({
    queryKey: [...appKeys.detail(appName), 'restarts'] as const,
    queryFn: () => fetchAppRestarts(appName),
    refetchInterval: pollMs('steady'),
  })
}

// ref: 29704f6323cd
