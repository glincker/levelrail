import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

// Matches internal/api's outageReportResource.
export interface OutageReportData {
  id: string
  kind: 'reboot' | 'restart' | 'uplink'
  started_at: string
  ended_at: string
  duration_seconds: number
  apps_not_back: string[]
  // The saved app list could not be read, so "all back" is unknown.
  apps_unknown?: boolean
  missed_tasks: { id: string; app: string; schedule: string }[]
  missed_backups: { database: string; schedule: string }[]
}

export function useLatestOutage() {
  return useQuery({
    queryKey: ['outages', 'latest'],
    queryFn: async ({ signal }) => {
      const { outages } = await apiRequest<{ outages: { id: string }[] }>(
        '/api/v1/outages',
        { signal, fallbackMessage: 'fetch outages failed' },
      )
      const [latest] = outages
      if (!latest) return null
      return apiRequest<OutageReportData>(
        `/api/v1/outages/${encodeURIComponent(latest.id)}`,
        { signal, fallbackMessage: 'fetch outage report failed' },
      )
    },
    retry: false,
  })
}

// Runs a missed job or backup through its normal endpoint.
export function useRunMissed() {
  return useApiMutation({
    fn: (path: string) =>
      apiRequest<void>(path, {
        method: 'POST',
        body: {},
        fallbackMessage: 'run failed',
      }),
    invalidate: [['outages']],
  })
}

// ref: 16c2bf8ad91f
