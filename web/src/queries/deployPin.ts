// Keep or release one deploy: internal/api/deploy_pin.go.
import { ApiError, readErrorMessage } from '../lib/apiError'
import { deployAttemptKeys } from './deployAttempts'
import { useApiMutation } from './useApiMutation'

export function useDeployPin(appName: string, deployId: string) {
  return useApiMutation<unknown, boolean>({
    fn: async (pin) => {
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(appName)}/deploys/${encodeURIComponent(deployId)}/pin`,
        { method: pin ? 'PUT' : 'DELETE' },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `pin deploy failed: ${res.status}`),
        )
      }
      return res.json() as Promise<unknown>
    },
    invalidate: [deployAttemptKeys.list(appName)],
  })
}

// ref: 7c0cbc91cae3
