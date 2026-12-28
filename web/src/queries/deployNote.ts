// Short note on one deploy: internal/api/deploy_note.go.
import { apiRequest } from '../lib/apiRequest'
import { deployAttemptKeys } from './deployAttempts'
import { deploymentKeys } from './deployments'
import { useApiMutation } from './useApiMutation'

export function useDeployNote(appName: string, deployId: string) {
  return useApiMutation<unknown, string>({
    fn: async (note) =>
      apiRequest<unknown>(
        `/api/v1/apps/${encodeURIComponent(appName)}/deploys/${encodeURIComponent(deployId)}/note`,
        {
          method: 'PUT',
          body: { note },
          fallbackMessage: 'save deploy note failed',
        },
      ),
    invalidate: [deploymentKeys.all, deployAttemptKeys.list(appName)],
  })
}

// ref: 5dc2a9a44bc0
