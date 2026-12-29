// GET /api/v1/storage/volume-usage (internal/api/volume_usage.go).
import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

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
    queryFn: async ({ signal }): Promise<VolumeUsage[]> => {
      return apiRequest<VolumeUsage[]>('/api/v1/storage/volume-usage', {
        fallbackMessage: 'volume usage failed',
        signal,
      })
    },
  })
}

// ref: 4ad3746a524a
