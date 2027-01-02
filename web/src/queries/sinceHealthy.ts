// GET /api/v1/apps/{name}/since-healthy (internal/api/app_since_healthy.go).

import { queryOptions, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface SinceHealthyEntry {
  at: string
  kind: string
  title: string
  actor?: string
  keys?: string[]
  ref?: string
  count?: number
}

export interface SinceHealthy {
  app: string
  since?: string
  until: string
  basis: 'health_record' | 'last_successful_deploy' | 'not_recorded'
  entries: SinceHealthyEntry[]
  notes?: {
    source: string
    state: 'not_recorded' | 'trimmed' | 'not_permitted'
  }[]
}

export function sinceHealthyQueryOptions(name: string) {
  return queryOptions({
    queryKey: ['since-healthy', name] as const,
    queryFn: ({ signal }) =>
      apiRequest<SinceHealthy>(
        `/api/v1/apps/${encodeURIComponent(name)}/since-healthy`,
        { fallbackMessage: 'fetch changes since healthy failed', signal },
      ),
  })
}

export function useSinceHealthy(name: string) {
  return useQuery(sinceHealthyQueryOptions(name))
}

// ref: f9d162488b42
