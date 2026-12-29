import { apiRequest } from '../lib/apiRequest'
import { deployKeys } from './deploys'
import { useApiMutation } from './useApiMutation'

export function useResumeApp(appName: string) {
  return useApiMutation({
    fn: () =>
      apiRequest<{ resumed: number }>(
        `/api/v1/apps/${encodeURIComponent(appName)}/resume`,
        { method: 'POST', fallbackMessage: 'resume app failed' },
      ),
    invalidate: [deployKeys.status(appName)],
  })
}

// ref: 0d3cd03ae482
