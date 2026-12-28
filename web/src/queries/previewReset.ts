import { ApiError, readErrorMessage } from '../lib/apiError'
import { previewEnvironmentKeys } from './previewEnvironments'
import { useApiMutation } from './useApiMutation'

export function useResetPreviewData(appName: string) {
  return useApiMutation<void, { prNumber: number; confirm: string }>({
    fn: async ({ prNumber, confirm }) => {
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(appName)}/previews/${prNumber}/reset-data`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ confirm }),
        },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `reset preview data: ${res.status}`),
        )
      }
    },
    invalidate: [previewEnvironmentKeys.list(appName)],
  })
}

// ref: 1d828b030779
