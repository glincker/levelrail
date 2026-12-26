// POST /api/v1/apps/{name}/previews/{number}/redeploy|stop|wake
// (internal/api/preview_environments_actions.go): per-preview run controls.

import { ApiError, readErrorMessage } from '../lib/apiError'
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
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(appName)}/previews/${prNumber}/${action}`,
        { method: 'POST' },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(
            res,
            `${action} preview failed: ${res.status}`,
          ),
        )
      }
      return (await res.json()) as PreviewEnvironment
    },
    invalidate: [previewEnvironmentKeys.list(appName), previewsOverviewKey],
  })
}

// ref: 7fbb2eb58245
