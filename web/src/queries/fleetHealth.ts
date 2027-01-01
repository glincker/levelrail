// GET /api/v1/fleet/health (internal/api/fleet_health.go).

import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useEnvironmentScope } from '../lib/environmentScope'
import { currentScope, scopeKey, withScope } from '../lib/scopeQuery'

export type FleetHealthWindow = '24h' | '7d'

export type FleetHealthStatus =
  'up' | 'degraded' | 'down' | 'stopped' | 'unknown'

export interface FleetHealthMarker {
  at: string
  kind: 'deploy' | 'deploy_failed' | 'alert'
  id: string
  label?: string
}

export interface FleetHealthApp {
  name: string
  buckets: FleetHealthStatus[]
  markers: FleetHealthMarker[]
}

export interface FleetHealth {
  window: FleetHealthWindow
  since: string
  until: string
  bucket_seconds: number
  apps: FleetHealthApp[]
  truncated: boolean
}

export function useFleetHealth(window: FleetHealthWindow) {
  useEnvironmentScope()
  const scope = currentScope()
  return useQuery({
    queryKey: ['fleet-health', window, ...scopeKey(scope)] as const,
    queryFn: ({ signal }) => {
      const params = withScope(new URLSearchParams({ window }), scope)
      return apiRequest<FleetHealth>(
        `/api/v1/fleet/health?${params.toString()}`,
        { fallbackMessage: 'fetch fleet health failed', signal },
      )
    },
    placeholderData: keepPreviousData,
    refetchInterval: 60_000,
  })
}

// ref: 19eab25dfc61
