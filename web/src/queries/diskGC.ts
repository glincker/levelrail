import { useQueryClient } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { ApiError, readErrorMessage } from '../lib/apiError'

export interface DiskGCCategory {
  category: string
  count: number
  reclaim_bytes: number
  reclaimed_bytes: number
  error?: string
}

export interface DiskGCResult {
  dry_run: boolean
  skipped?: string
  free_percent: number
  budget_percent: number
  categories: DiskGCCategory[] | null
  total_reclaim_bytes: number
  total_reclaimed_bytes: number
}

// POST /system/disk/gc, this server only. Without apply it only reports.
export function useDiskGC() {
  const qc = useQueryClient()
  return useApiMutation({
    fn: async (apply: boolean): Promise<DiskGCResult> => {
      const res = await fetch('/api/v1/system/disk/gc', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ apply, if_needed: apply }),
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `disk cleanup failed: ${res.status}`),
        )
      }
      return (await res.json()) as DiskGCResult
    },
    invalidate: [],
    onSuccess: (data) => {
      if (!data.dry_run) void qc.invalidateQueries()
    },
  })
}

// ref: fd932f7396f5
