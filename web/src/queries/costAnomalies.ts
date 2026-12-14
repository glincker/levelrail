import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { costKeys } from './costExplorer'

// Matches costbudget.Anomaly; key is an app name or "total".
export interface CostAnomaly {
  key: string
  day: string
  baseline: number
  today: number
  ratio: number
  driver: string
  driver_delta: number
}

export interface CostAnomalies {
  anomalies: CostAnomaly[]
  currency: string
  multiplier: number
  min_amount: number
  baseline_days: number
  days: number
}

export function useCostAnomalies(days: number) {
  return useQuery({
    queryKey: [...costKeys.all, 'anomalies', days] as const,
    retry: false,
    queryFn: async ({ signal }): Promise<CostAnomalies> => {
      const res = await fetch(`/api/v1/costs/anomalies?days=${String(days)}`, {
        signal,
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(
            res,
            `fetch cost anomalies failed: ${String(res.status)}`,
          ),
        )
      }
      return (await res.json()) as CostAnomalies
    },
  })
}

// ref: 77be5f5fd6af
