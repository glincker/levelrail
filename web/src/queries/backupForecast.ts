import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export interface BackupForecast {
  bytes: number
  objects: number
  monthly_cents: number
  sample_days: number
  projections: { days: number; bytes: number; monthly_cents: number }[]
  days_until_full?: number
  what_if?: { keep: number; delete_count: number; freed_bytes: number }
}

export function useBackupForecast(id: string, keep: number) {
  return useQuery({
    queryKey: ['backup-forecast', id, keep],
    enabled: id !== '',
    retry: false,
    queryFn: async () => {
      const res = await fetch(
        `/api/v1/backup-targets/${encodeURIComponent(id)}/forecast${keep > 0 ? `?keep=${keep}` : ''}`,
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `forecast failed: ${res.status}`),
        )
      }
      return (await res.json()) as BackupForecast
    },
  })
}
