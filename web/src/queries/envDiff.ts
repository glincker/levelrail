import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface EnvDiff {
  app: string
  against: string
  added: string[]
  removed: string[]
  changed: string[]
  same: number
  secret_unchecked: number
}

/** fetchEnvDiff reads GET /api/v1/apps/{name}/env-diff, which returns keys only and never a value. */
export async function fetchEnvDiff(
  app: string,
  against: string,
  signal?: AbortSignal,
): Promise<EnvDiff> {
  return apiRequest<EnvDiff>(
    `/api/v1/apps/${encodeURIComponent(app)}/env-diff?against=${encodeURIComponent(against)}`,
    { fallbackMessage: 'env diff failed', signal },
  )
}

export function useEnvDiff(app: string, against: string) {
  return useQuery({
    queryKey: ['env-diff', app, against] as const,
    queryFn: ({ signal }) => fetchEnvDiff(app, against, signal),
    enabled: against !== '',
  })
}
