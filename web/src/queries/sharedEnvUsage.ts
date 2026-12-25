// Where-used lookup and forced removal for shared env vars
// (internal/api/shared_env_usage.go).

import { useQuery, useQueryClient, type QueryKey } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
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
): Promise<SharedKeyUsage[]> {
  const res = await fetch(`${scopePath(scope, id)}/env/usage`)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `shared env usage failed: ${res.status}`),
    )
  }
  return (await res.json()) as SharedKeyUsage[]
}

export function useSharedEnvUsage(
  scope: SharedEnvScope,
  id: string,
  enabled = true,
) {
  return useQuery({
    queryKey: sharedEnvUsageKey(scope, id),
    queryFn: () => fetchSharedEnvUsage(scope, id),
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
    fn: async (vars) => {
      const res = await fetch(`${scopePath(scope, id)}/env?force=true`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(vars),
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `set shared env failed: ${res.status}`),
        )
      }
      return (await res.json()) as Record<string, string>
    },
    invalidate: [sharedEnvKeys.all],
    onSuccess: (updated) => {
      queryClient.setQueryData(queryKey, updated)
    },
  })
}

// ref: a07142856db6
