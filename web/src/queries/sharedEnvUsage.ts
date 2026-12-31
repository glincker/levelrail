// Where-used lookup and forced removal for shared env vars
// (internal/api/shared_env_usage.go).

import { useQuery, useQueryClient, type QueryKey } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { offerEnvReload, putPlainEnv } from './sharedEnvRevision'
import { scopePath, sharedEnvKeys, type SharedEnvScope } from './sharedEnv'
import { useApiMutation } from './useApiMutation'

export interface SharedKeyUsage {
  key: string
  apps: string[]
  hidden_apps: number
}

export const SHARED_ENV_IN_USE = 'shared_env_in_use'

export function isSharedEnvInUse(error: unknown): boolean {
  return error instanceof ApiError && error.code === SHARED_ENV_IN_USE
}

export function usageCount(u: SharedKeyUsage): number {
  return u.apps.length + u.hidden_apps
}

export const sharedEnvUsageKey = (scope: SharedEnvScope, id: string) =>
  [...sharedEnvKeys.all, 'usage', scope, id] as const

export async function fetchSharedEnvUsage(
  scope: SharedEnvScope,
  id: string,
  signal?: AbortSignal,
): Promise<SharedKeyUsage[]> {
  return apiRequest<SharedKeyUsage[]>(`${scopePath(scope, id)}/env/usage`, {
    fallbackMessage: 'shared env usage failed',
    signal,
  })
}

export function useSharedEnvUsage(
  scope: SharedEnvScope,
  id: string,
  enabled = true,
) {
  return useQuery({
    queryKey: sharedEnvUsageKey(scope, id),
    queryFn: ({ signal }) => fetchSharedEnvUsage(scope, id, signal),
    enabled: enabled && Boolean(id),
    staleTime: 0,
  })
}

// Full replace of the plain vars that drops keys apps still inherit.
export function useForceSetSharedEnv(
  scope: SharedEnvScope,
  id: string,
  queryKey: QueryKey,
) {
  const queryClient = useQueryClient()
  return useApiMutation<Record<string, string>, Record<string, string>>({
    meta: { errorToast: false },
    fn: (vars) =>
      putPlainEnv(
        `${scopePath(scope, id)}/env`,
        vars,
        'set shared env failed',
        '?force=true',
      ),
    invalidate: [sharedEnvKeys.all],
    onSuccess: (updated) => {
      queryClient.setQueryData(queryKey, updated)
    },
    onError: (error) => {
      offerEnvReload(error, queryClient, queryKey)
    },
  })
}

// ref: a07142856db6
