import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '@/lib/apiRequest'

// Matches internal/api's imageRetentionResource.
export interface ImageRetention {
  app: string
  keep: number
  effective_keep: number
  source: 'app' | 'app_default' | 'global'
  global_keep: number
  min_keep: number
  protected_environment?: string
}

export interface ImageRetentionPreview {
  app: string
  keep: number
  effective_keep: number
  dry_run: boolean
  remove: {
    id: string
    tags: string[]
    size_bytes: number
    reclaim_bytes: number
    created_at: string
  }[]
  remove_count: number
  reclaim_bytes: number
  kept: { id: string; tags: string[]; reason: string }[]
}

const key = (app: string) => ['image-retention', app] as const
const path = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/image-retention`

export function useImageRetention(app: string) {
  return useQuery({
    queryKey: key(app),
    queryFn: async ({ signal }) =>
      apiRequest<ImageRetention>(path(app), {
        signal,
        fallbackMessage: 'fetch image retention failed',
      }),
  })
}

export function usePreviewImageRetention(app: string) {
  return useMutation({
    mutationFn: async (keep: number) =>
      apiRequest<ImageRetentionPreview>(`${path(app)}/preview`, {
        method: 'POST',
        body: { keep },
        fallbackMessage: 'preview image retention failed',
      }),
  })
}

export function useSetImageRetention(app: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (keep: number) =>
      apiRequest<ImageRetention>(path(app), {
        method: 'PUT',
        body: { keep },
        fallbackMessage: 'save image retention failed',
      }),
    onSuccess: (data) => {
      qc.setQueryData(key(app), data)
      void qc.invalidateQueries({ queryKey: ['image-inventory'] })
    },
  })
}
