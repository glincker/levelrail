// GET /api/v1/databases/{name}/growth (internal/api/database_growth.go).
import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export const GROWTH_RANGES = [7, 30, 90] as const

export type GrowthRange = (typeof GROWTH_RANGES)[number]

export interface GrowthPoint {
  at: string
  bytes: number
}

export interface GrowthSeries {
  schema: string
  table: string
  index?: string
  points: GrowthPoint[]
}

export interface DatabaseGrowth {
  database: string
  engine: string
  days: number
  interval_minutes: number
  retention_days: number
  series: GrowthSeries[]
}

export function useDatabaseGrowth(
  name: string,
  days: GrowthRange,
  options?: { retry?: boolean; staleTime?: number },
) {
  return useQuery({
    ...options,
    queryKey: ['databases', name, 'growth', days],
    queryFn: async ({ signal }): Promise<DatabaseGrowth> => {
      return apiRequest<DatabaseGrowth>(
        `/api/v1/databases/${encodeURIComponent(name)}/growth?days=${days}`,
        { fallbackMessage: 'growth history failed', signal },
      )
    },
  })
}
