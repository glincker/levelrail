import { queryOptions } from '@tanstack/react-query'
import type { PreviewEnvironment } from '../types/previewEnvironment'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { previewEnvironmentKeys } from './previewEnvironmentKeys'

export interface PreviewsOverviewData {
  limits: { max_per_app: number; max_total: number; live_total: number }
  previews: PreviewEnvironment[]
}

export const previewsOverviewKey = [
  ...previewEnvironmentKeys.all,
  'overview',
] as const

// GET /api/v1/previews: every preview of the apps the caller can read.
export async function fetchPreviewsOverview(): Promise<PreviewsOverviewData> {
  const res = await fetch('/api/v1/previews')
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch previews failed: ${res.status}`),
    )
  }
  return (await res.json()) as PreviewsOverviewData
}

export function previewsOverviewQueryOptions() {
  return queryOptions({
    queryKey: previewsOverviewKey,
    queryFn: fetchPreviewsOverview,
  })
}

// ref: b4f1bafb381f
