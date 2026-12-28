// POST /api/v1/apps/{name}/previews/{number}/redeploy|stop|wake
// (internal/api/preview_environments_actions.go): per-preview run controls.

import { apiRequest } from '../lib/apiRequest'
import type { PreviewEnvironment } from '../types/previewEnvironment'
import { previewEnvironmentKeys } from './previewEnvironments'
import { previewsOverviewKey } from './previewsOverview'
import { useApiMutation } from './useApiMutation'

export type PreviewRunAction = 'redeploy' | 'stop' | 'wake'

export interface PreviewRunArgs {
  prNumber: number
  action: PreviewRunAction
}

export function usePreviewRunAction(appName: string) {
  return useApiMutation<PreviewEnvironment, PreviewRunArgs>({
    fn: async ({ prNumber, action }) => {
      return apiRequest<PreviewEnvironment>(
        `/api/v1/apps/${encodeURIComponent(appName)}/previews/${prNumber}/${action}`,
        { method: 'POST', fallbackMessage: `${action} preview failed` },
      )
    },
    invalidate: [previewEnvironmentKeys.list(appName), previewsOverviewKey],
  })
}

// ref: 7fbb2eb58245
