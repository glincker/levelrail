// GET /api/v1/storage/volume-usage (internal/api/volume_usage.go).
import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export interface VolumeUsage {
  app: string
  volume: string
  node_id?: string
  status: 'ok' | 'stale' | 'unmeasured'
  used_bytes?: number
  budget_bytes?: number
  percent?: number
  alert_percent?: number
  growth_bytes_per_day?: number
  days_until_full?: number
}

export function useVolumeUsage() {
  return useQuery({
    queryKey: ['storage', 'volume-usage'],
    queryFn: async (): Promise<VolumeUsage[]> => {
      const res = await fetch('/api/v1/storage/volume-usage')
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `volume usage failed: ${res.status}`),
        )
      }
      return (await res.json()) as VolumeUsage[]
    },
  })
}

// ref: 4ad3746a524a
