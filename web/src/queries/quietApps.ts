// GET /api/v1/apps-quiet (internal/api/apps_quiet.go).

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface QuietApp {
  name: string
  status: 'quiet' | 'unknown'
  reason?: 'no_domain' | 'no_telemetry'
  last_deploy_at?: string
}

export interface QuietApps {
  days: number
  apps: QuietApp[]
  truncated: boolean
}

export function useQuietApps() {
  return useQuery({
    queryKey: ['apps-quiet'] as const,
    queryFn: ({ signal }) =>
      apiRequest<QuietApps>('/api/v1/apps-quiet', {
        fallbackMessage: 'fetch quiet apps failed',
        signal,
      }),
  })
}
