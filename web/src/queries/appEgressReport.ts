import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { appEgressKeys } from './appEgress'
import { readSignal } from '../lib/apiRequest'

export interface EgressReportName {
  name: string
  count: number
  first_seen: string
  last_seen: string
  would_deny: boolean
  reason?: string
}

// Mirrors internal/api's egressReportResponse wire shape.
export interface EgressReport {
  app: string
  enabled: boolean
  privacy: string
  retention_hours: number
  window_start?: string
  mode?: string
  allow?: string[]
  message?: string
  names: EgressReportName[]
  truncated?: number
}

export function useAppEgressReport(appName: string) {
  return useQuery({
    queryKey: appEgressKeys.report(appName),
    queryFn: async ({ signal }): Promise<EgressReport> => {
      const res = await fetch(
        `/api/v1/apps/${encodeURIComponent(appName)}/egress-report`,
        { signal: readSignal(signal) },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(
            res,
            `fetch egress report failed: ${String(res.status)}`,
          ),
        )
      }
      return (await res.json()) as EgressReport
    },
  })
}

// ref: 56133b12c635
