// Fetcher and mutation hook for POST /api/v1/apps/{name}/health/discover
// (internal/api/apps_health_discover.go): actively probes a fixed set of
// well-known paths against an app's running container and reports every
// path's real outcome. Not cached (useMutation, not useQuery): each click
// is a fresh, real probe, never a stale result replayed from the cache.

import { useMutation } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface HealthDiscoveryAttempt {
  path: string
  success: boolean
  error?: string
  latency_ms: number
}

export interface HealthDiscoveryResult {
  name: string
  attempts: HealthDiscoveryAttempt[]
  // Set only when exactly one candidate path returned a clear 2xx.
  found?: string
}

export async function discoverAppHealth(
  name: string,
): Promise<HealthDiscoveryResult> {
  return apiRequest<HealthDiscoveryResult>(
    `/api/v1/apps/${encodeURIComponent(name)}/health/discover`,
    { method: 'POST', fallbackMessage: 'discover health failed' },
  )
}

export function useDiscoverAppHealth() {
  return useMutation({
    meta: { errorToast: false },
    mutationFn: discoverAppHealth,
  })
}
