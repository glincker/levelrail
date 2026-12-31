// Query for image size history (internal/api/app_image_history.go).

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface ImageHistoryPoint {
  deploy_id: string
  started_at: string
  bytes: number
  delta_bytes: number
  grew: boolean
}

export interface ImageHistory {
  warn_percent: number
  points: ImageHistoryPoint[]
}

export function useImageHistory(app: string) {
  return useQuery({
    queryKey: ['image-history', app],
    queryFn: ({ signal }) =>
      apiRequest<ImageHistory>(
        `/api/v1/apps/${encodeURIComponent(app)}/image-history`,
        { fallbackMessage: 'image history failed', signal },
      ),
  })
}
