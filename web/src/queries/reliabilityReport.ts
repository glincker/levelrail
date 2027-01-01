// The per app reliability report (internal/api/reliability_report.go).

import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest, readSignal } from '../lib/apiRequest'

export type RestoreProofState =
  'proven' | 'stale' | 'never' | 'failing' | 'none'

export interface ReliabilityDay {
  day: string
  deploys_ok: number
  deploys_failed: number
  restarts: number
  alerts: number
  uptime_percent: number | null
}

export interface ReliabilityApp {
  name: string
  uptime_percent: number | null
  deploys: number
  deploys_failed: number
  deploy_success_percent: number | null
  restarts: number
  oom_restarts: number
  alerts: number
  restore_state: RestoreProofState
  restore_proven: number
  restore_total: number
  restore_proven_at?: string
  restarts_truncated?: boolean
  daily: ReliabilityDay[]
}

export interface ReliabilityReport {
  from: string
  to: string
  days: number
  apps: ReliabilityApp[]
}

export function reliabilityReportQueryOptions(days: number) {
  return queryOptions({
    queryKey: ['reliability-report', days] as const,
    queryFn: ({ signal }) =>
      apiRequest<ReliabilityReport>(`/api/v1/reliability-report?days=${days}`, {
        signal: readSignal(signal),
        fallbackMessage: 'loading the reliability report failed',
      }),
  })
}

export function useReliabilityReport(days: number) {
  return useQuery(reliabilityReportQueryOptions(days))
}

// ref: 4d3ad727f613
