import { queryOptions } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { ApiError } from '../lib/apiError'

export type AnalyticsRange = '24h' | '7d' | '30d'

export interface AnalyticsCount {
  label: string
  count: number
}

export interface PagesAnalytics {
  site: string
  range: AnalyticsRange
  retention_days: number
  requests: number
  top_pages: AnalyticsCount[]
  top_referrers: AnalyticsCount[]
  status: { code: number; count: number }[]
  partial: boolean
}

/** null means no edge access source (501) or a range beyond retention (400); the panel hides itself. */
export function pagesAnalyticsQueryOptions(
  name: string,
  range: AnalyticsRange,
) {
  return queryOptions({
    queryKey: ['static-sites', 'analytics', name, range] as const,
    queryFn: async ({ signal }): Promise<PagesAnalytics | null> => {
      try {
        return await apiRequest<PagesAnalytics>(
          `/api/v1/static-sites/${encodeURIComponent(name)}/analytics?range=${range}`,
          { signal, fallbackMessage: 'site analytics failed' },
        )
      } catch (err) {
        if (err instanceof ApiError && [400, 501].includes(err.status))
          return null
        throw err
      }
    },
    staleTime: 60_000,
    retry: false,
  })
}
