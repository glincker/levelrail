// Keep or release one deploy: internal/api/deploy_pin.go.
import { apiRequest } from '../lib/apiRequest'
import { deployAttemptKeys } from './deployAttempts'
import { useApiMutation } from './useApiMutation'

export function useDeployPin(appName: string, deployId: string) {
  return useApiMutation<unknown, boolean>({
    fn: async (pin) => {
      return apiRequest<unknown>(
        `/api/v1/apps/${encodeURIComponent(appName)}/deploys/${encodeURIComponent(deployId)}/pin`,
        {
          method: pin ? 'PUT' : 'DELETE',
          fallbackMessage: 'pin deploy failed',
        },
      )
    },
    invalidate: [deployAttemptKeys.list(appName)],
  })
}

// ref: 7c0cbc91cae3
