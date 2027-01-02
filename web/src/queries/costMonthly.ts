// Query for GET /api/v1/costs/monthly: cost per project and app for one month.

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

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

export function useCostMonthly(month: string, enabled = true) {
  return useQuery({
    enabled,
    queryKey: ['costs', 'monthly', month],
    queryFn: async ({ signal }): Promise<CostMonthly> => {
      return apiRequest<CostMonthly>(costMonthlyUrl(month, false), {
        fallbackMessage: 'monthly costs failed',
        signal,
      })
    },
  })
}

// ref: 5044a566e2ac
