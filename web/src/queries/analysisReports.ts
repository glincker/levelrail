import { useQuery } from '@tanstack/react-query'
import type {
  AnalysisReportDetail,
  AnalysisReportSummary,
} from '../types/analysisReport'
import { appKeys } from './apps'
import { apiRequest } from '../lib/apiRequest'
import { ApiError } from '../lib/apiError'

export const analysisReportsKeys = {
  list: (appName: string) =>
    [...appKeys.detail(appName), 'analysis-reports'] as const,
  detail: (id: string) => ['analysis-report', id] as const,
}

function isAnalysisOff(err: unknown): boolean {
  return err instanceof ApiError && [404, 501].includes(err.status)
}

// 404/501 mean analysis is off; treated as empty so the section stays hidden.
export async function fetchAnalysisReports(
  appName: string,
  signal?: AbortSignal,
): Promise<AnalysisReportSummary[]> {
  try {
    const body = await apiRequest<AnalysisReportSummary[] | null>(
      `/api/v1/apps/${encodeURIComponent(appName)}/analysis/reports?limit=20`,
      { signal, fallbackMessage: 'fetch analysis reports failed' },
    )
    return body ?? []
  } catch (err) {
    if (isAnalysisOff(err)) return []
    throw err
  }
}

export async function fetchAnalysisReport(
  id: string,
  signal?: AbortSignal,
): Promise<AnalysisReportDetail | null> {
  try {
    return await apiRequest<AnalysisReportDetail>(
      `/api/v1/analysis/reports/${encodeURIComponent(id)}`,
      { signal, fallbackMessage: 'fetch analysis report failed' },
    )
  } catch (err) {
    if (isAnalysisOff(err)) return null
    throw err
  }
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
