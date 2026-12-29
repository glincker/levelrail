import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface BackupForecast {
  bytes: number
  objects: number
  monthly_cents: number
  sample_days: number
  projections: { days: number; bytes: number; monthly_cents: number }[]
  days_until_full?: number
  what_if?: { keep: number; delete_count: number; freed_bytes: number }
}

export function useBackupForecast(
  id: string,
  keep: number,
  capacityGB: number,
) {
  return useQuery({
    queryKey: ['backup-forecast', id, keep, capacityGB],
    enabled: id !== '',
    retry: false,
    queryFn: async ({ signal }) => {
      const params = new URLSearchParams()
      if (keep > 0) params.set('keep', String(keep))
      if (capacityGB > 0) params.set('capacity_gb', String(capacityGB))
      const query = params.size > 0 ? `?${params.toString()}` : ''
      return apiRequest<BackupForecast>(
        `/api/v1/backup-targets/${encodeURIComponent(id)}/forecast${query}`,
        { fallbackMessage: 'forecast failed', signal },
      )
    },
  })
}

// ref: 321de4fd3a69
