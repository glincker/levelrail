import { useQuery } from '@tanstack/react-query'
import type {
  AnalysisReportDetail,
  AnalysisReportSummary,
} from '../types/analysisReport'
import { appKeys } from './apps'
import { readSignal } from '../lib/apiRequest'

export const analysisReportsKeys = {
  list: (appName: string) =>
    [...appKeys.detail(appName), 'analysis-reports'] as const,
  detail: (id: string) => ['analysis-report', id] as const,
}

// 404/501 mean analysis is off; treated as empty so the section stays hidden.
export async function fetchAnalysisReports(
  appName: string,
  signal?: AbortSignal,
): Promise<AnalysisReportSummary[]> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(appName)}/analysis/reports?limit=20`,
    { signal: readSignal(signal) },
  )
  if (res.status === 404 || res.status === 501) return []
  if (!res.ok) throw new Error(`fetch analysis reports failed: ${res.status}`)
  return ((await res.json()) as AnalysisReportSummary[] | null) ?? []
}

export async function fetchAnalysisReport(
  id: string,
  signal?: AbortSignal,
): Promise<AnalysisReportDetail | null> {
  const res = await fetch(
    `/api/v1/analysis/reports/${encodeURIComponent(id)}`,
    { signal: readSignal(signal) },
  )
  if (res.status === 404 || res.status === 501) return null
  if (!res.ok) throw new Error(`fetch analysis report failed: ${res.status}`)
  return (await res.json()) as AnalysisReportDetail
}

export function useAnalysisReports(appName: string) {
  return useQuery({
    queryKey: analysisReportsKeys.list(appName),
    queryFn: ({ signal }) => fetchAnalysisReports(appName, signal),
    retry: false,
  })
}

export function useAnalysisReport(id: string, enabled: boolean) {
  return useQuery({
    queryKey: analysisReportsKeys.detail(id),
    queryFn: ({ signal }) => fetchAnalysisReport(id, signal),
    enabled,
    retry: false,
  })
}
