import { useQueryClient } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { imageKeys, type ImageEntry } from './imageInventory'

export interface ImageGCResult {
  dry_run: boolean
  candidates: ImageEntry[] | null
  removed: string[] | null
  failed: { id: string; error: string }[] | null
  reclaimed_bytes: number
  reclaim_max_bytes: number
  reclaim_exact: boolean
  skipped: { id: string; tags: string[] | null; reason: string }[] | null
}

// POST /images/gc on this server; dryRun only lists what would go.
export function useImageGC() {
  const qc = useQueryClient()
  return useApiMutation({
    fn: async (dryRun: boolean): Promise<ImageGCResult> => {
      const res = await fetch('/api/v1/images/gc', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ dry_run: dryRun }),
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `image cleanup failed: ${res.status}`),
        )
      }
      return (await res.json()) as ImageGCResult
    },
    invalidate: [],
    onSuccess: (data) => {
      if (!data.dry_run) {
        void qc.invalidateQueries({ queryKey: imageKeys.all })
      }
    },
  })
}

// ref: 16f149806b5d
