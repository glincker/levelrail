import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

interface ReplaySide {
  status: number
  duration_ms: number
  error?: string
}

export interface PreviewReplay {
  differs: number
  items: {
    method: string
    path: string
    live: ReplaySide
    preview: ReplaySide
    shape_added?: string[]
    shape_removed?: string[]
    differs: boolean
  }[]
}

export function usePreviewReplay(appName: string) {
  return useApiMutation<PreviewReplay, number>({
    fn: async (prNumber) => {
      return apiRequest<PreviewReplay>(
        `/api/v1/apps/${encodeURIComponent(appName)}/previews/${prNumber}/replay`,
        { method: 'POST', fallbackMessage: 'preview replay' },
      )
    },
    invalidate: [],
  })
}

// ref: 49be9da7e5b0
