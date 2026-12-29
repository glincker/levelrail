import { useQueryClient } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { apiRequest } from '../lib/apiRequest'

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
      return apiRequest<DiskGCResult>('/api/v1/system/disk/gc', {
        method: 'POST',
        body: { apply, if_needed: apply },
        fallbackMessage: 'disk cleanup failed',
      })
    },
    invalidate: [],
    onSuccess: (data) => {
      if (!data.dry_run) void qc.invalidateQueries()
    },
  })
}

// ref: fd932f7396f5
