// POST /api/v1/apps/{name}/previews/{number}/extend
// (internal/api/preview_lifecycle_policy.go): push one preview's expiry out.

import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import type { PreviewEnvironment } from '../types/previewEnvironment'
import { previewEnvironmentKeys } from './previewEnvironments'

export interface ExtendPreviewArgs {
  prNumber: number
  hours: number
}

export function useExtendPreviewEnvironment(appName: string) {
  const queryClient = useQueryClient()
  return useMutation<PreviewEnvironment, ApiError, ExtendPreviewArgs>({
    mutationFn: async ({ prNumber, hours }) => {
      return apiRequest<PreviewEnvironment>(
        `/api/v1/apps/${encodeURIComponent(appName)}/previews/${prNumber}/extend`,
        {
          method: 'POST',
          body: { hours },
          fallbackMessage: 'extend preview failed',
        },
      )
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: previewEnvironmentKeys.list(appName),
      })
    },
  })
}
