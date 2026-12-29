import { useQueryClient } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { apiRequest } from '../lib/apiRequest'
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
      return apiRequest<ImageGCResult>('/api/v1/images/gc', {
        method: 'POST',
        body: { dry_run: dryRun },
        fallbackMessage: 'image cleanup failed',
      })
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
