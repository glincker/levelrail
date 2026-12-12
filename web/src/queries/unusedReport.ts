import { queryOptions, useQuery } from '@tanstack/react-query'

// GET /api/v1/unused-report (internal/api/unused_report.go). Read only.
export interface UnusedReport {
  idle_days: number
  apps: { name: string; idle_days: number; since: string }[]
  secrets: { kind: string; name: string; owner?: string; reason: string }[]
  routes: { domain: string; app?: string; reason: string }[]
  total: number
  note: string
}

async function fetchUnusedReport(): Promise<UnusedReport> {
  const res = await fetch('/api/v1/unused-report')
  if (!res.ok) throw new Error(`unused report: ${String(res.status)}`)
  const body = (await res.json()) as Partial<UnusedReport>
  return {
    idle_days: body.idle_days ?? 0,
    apps: body.apps ?? [],
    secrets: body.secrets ?? [],
    routes: body.routes ?? [],
    total: body.total ?? 0,
    note: body.note ?? '',
  }
}

export function unusedReportQueryOptions() {
  return queryOptions({
    queryKey: ['unused-report'] as const,
    queryFn: fetchUnusedReport,
  })
}

export function useUnusedReport() {
  return useQuery(unusedReportQueryOptions())
}

// ref: bc2e7e6c8173
