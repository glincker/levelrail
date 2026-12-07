// Query for GET /api/v1/costs/monthly: cost per project and app for one month.

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export interface CostMonthlyApp {
  kind: string
  name: string
  total: number
}

export interface CostMonthlyProject {
  project_id: string
  project: string
  total: number
  apps: CostMonthlyApp[]
}

export interface CostMonthly {
  month: string
  currency: string
  total: number
  projects: CostMonthlyProject[]
}

export function costMonthlyUrl(month: string, csv: boolean): string {
  const q = new URLSearchParams()
  if (month) q.set('month', month)
  if (csv) q.set('format', 'csv')
  const s = q.toString()
  return `/api/v1/costs/monthly${s ? `?${s}` : ''}`
}

export function useCostMonthly(month: string) {
  return useQuery({
    queryKey: ['costs', 'monthly', month],
    queryFn: async (): Promise<CostMonthly> => {
      const res = await fetch(costMonthlyUrl(month, false))
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `monthly costs failed: ${res.status}`),
        )
      }
      return (await res.json()) as CostMonthly
    },
  })
}

// ref: 5044a566e2ac
