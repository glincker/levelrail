import { queryOptions } from '@tanstack/react-query'
import type { PreviewEnvironment } from '../types/previewEnvironment'
import { apiRequest } from '../lib/apiRequest'
import { previewEnvironmentKeys } from './previewEnvironmentKeys'

export interface PreviewsOverviewData {
  limits: {
    max_per_app: number
    max_total: number
    live_total: number
    budget_memory_mib?: number
    budget_cpu_millis?: number
    used_memory_mib?: number
    used_cpu_millis?: number
  }
  previews: PreviewEnvironment[]
}

export const previewsOverviewKey = [
  ...previewEnvironmentKeys.all,
  'overview',
] as const

// GET /api/v1/previews: every preview of the apps the caller can read.
export async function fetchPreviewsOverview(
  signal?: AbortSignal,
): Promise<PreviewsOverviewData> {
  return apiRequest<PreviewsOverviewData>('/api/v1/previews', {
    fallbackMessage: 'fetch previews failed',
    signal,
  })
}

export function previewsOverviewQueryOptions() {
  return queryOptions({
    queryKey: previewsOverviewKey,
    queryFn: ({ signal }) => fetchPreviewsOverview(signal),
  })
}

// ref: b4f1bafb381f
