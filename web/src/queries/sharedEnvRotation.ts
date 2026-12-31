import { useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { rotationKeys, type RotationPolicy } from './secretRotation'
import {
  plainEnvQueryKey,
  scopePath,
  sharedEnvKeys,
  type SharedEnvScope,
} from './sharedEnv'
import { useApiMutation } from './useApiMutation'

// POST .../env/secrets/{key}/rotate: writes a new value (generated when empty)
// and restarts consumers one at a time. A repeat call finishes failed restarts.
export function useRotateSharedEnvSecret(
  scope: SharedEnvScope,
  id: string,
  key: string,
) {
  const queryClient = useQueryClient()
  const keys = [
    rotationKeys.all,
    sharedEnvKeys.list(scope, id),
    plainEnvQueryKey(scope, id),
  ]
  return useApiMutation<RotationPolicy, string>({
    meta: { errorToast: false },
    fn: async (value) => {
      const res = await fetch(
        `${scopePath(scope, id)}/env/secrets/${encodeURIComponent(key)}/rotate`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(value ? { value } : {}),
        },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(
            res,
            `rotate shared secret failed: ${String(res.status)}`,
          ),
        )
      }
      return (await res.json()) as RotationPolicy
    },
    invalidate: keys,
    // A half finished rotation still changed the value, so refresh on failure too.
    onError: () => {
      for (const queryKey of keys) {
        void queryClient.invalidateQueries({ queryKey })
      }
    },
  })
}

// ref: 8f88939c0236
