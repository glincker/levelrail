// GET /api/v1/databases/{name}/growth (internal/api/database_growth.go).
import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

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
    queryFn: async (): Promise<DatabaseGrowth> => {
      const res = await fetch(
        `/api/v1/databases/${encodeURIComponent(name)}/growth?days=${days}`,
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `growth history failed: ${res.status}`),
        )
      }
      return (await res.json()) as DatabaseGrowth
    },
  })
}
