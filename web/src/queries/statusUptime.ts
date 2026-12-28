// GET /api/v1/status-page/uptime-report.
import { useQuery } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'

export interface UptimeReportRow {
  component: string
  target: string
  uptime_percent: number | null
  probes: number
  down_probes?: number
  summary: string
}

export function currentMonth(): string {
  return new Date().toISOString().slice(0, 7)
}

export function useUptimeReport(month: string) {
  return useQuery({
    queryKey: ['status-page', 'uptime-report', month],
    queryFn: async ({
      signal,
    }): Promise<{ month: string; rows: UptimeReportRow[] }> => {
      const res = await fetch(
        `/api/v1/status-page/uptime-report?month=${encodeURIComponent(month)}`,
        { signal: readSignal(signal) },
      )
      if (!res.ok) {
        throw new ApiError(res.status, `uptime report: ${res.status}`)
      }
      return (await res.json()) as { month: string; rows: UptimeReportRow[] }
    },
    retry: false,
  })
}

export function averageUptime(rows: UptimeReportRow[] | undefined) {
  const values = (rows ?? []).flatMap((r) =>
    r.uptime_percent === null ? [] : [r.uptime_percent],
  )
  if (values.length === 0) return null
  return values.reduce((a, b) => a + b, 0) / values.length
}

// ref: 6740d90f6f19
