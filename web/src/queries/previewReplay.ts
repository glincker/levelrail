import { ApiError, readErrorMessage } from '../lib/apiError'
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
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(appName)}/previews/${prNumber}/replay`,
        { method: 'POST' },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `preview replay: ${res.status}`),
        )
      }
      return (await res.json()) as PreviewReplay
    },
    invalidate: [],
  })
}

// ref: 49be9da7e5b0
