import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { databaseKeys } from './databases'

// Matches internal/api's databaseHealthFiguresResponse; a missing figure is unknown, never 0.
export interface DatabaseHealthFigures {
  database: string
  engine: string
  availability: 'measured' | 'unknown' | 'suspended' | 'unsupported'
  sampled_at?: string
  connections_used?: number
  connections_max?: number
  connections_percent?: number
  cache_hit_percent?: number
  cache_window_seconds: number
  long_running_queries?: number
  long_query_seconds: number
}

const REFRESH_MS = 30_000

// null: statistics are not configured or the account may not read them.
export function useDatabaseHealthFigures(name: string) {
  return useQuery({
    queryKey: [...databaseKeys.detail(name), 'health-figures'] as const,
    queryFn: async ({ signal }): Promise<DatabaseHealthFigures | null> => {
      const res = await fetch(
        `/api/v1/databases/${encodeURIComponent(name)}/health-figures`,
        { signal },
      )
      if (res.status === 501 || res.status === 403) return null
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(
            res,
            `fetch health figures failed: ${res.status}`,
          ),
        )
      }
      return (await res.json()) as DatabaseHealthFigures
    },
    refetchInterval: REFRESH_MS,
  })
}

// ref: e30c5011a076
