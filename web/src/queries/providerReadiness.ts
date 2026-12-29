import { useQuery } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import {
  parseCapabilities,
  type Capability,
} from '../components/nodeProviders/capabilityParse'
import { readSignal } from '../lib/apiRequest'

export const providerReadinessKey = (provider: string) =>
  ['node-providers', provider, 'readiness'] as const

// 404 (older server) and 409 (plugin declares nothing) mean not checked: an empty matrix, never an error.
async function fetchReadiness(
  provider: string,
  signal?: AbortSignal,
): Promise<Capability[]> {
  const res = await fetch(
    `/api/v1/node-providers/${encodeURIComponent(provider)}/readiness`,
    { signal: readSignal(signal) },
  )
  if (res.status === 404 || res.status === 409) return []
  if (!res.ok)
    throw new ApiError(res.status, `fetch readiness failed: ${res.status}`)
  return parseCapabilities(await res.json().catch(() => null))
}

export function useProviderReadiness(provider: string, enabled = true) {
  return useQuery({
    queryKey: providerReadinessKey(provider),
    queryFn: ({ signal }) => fetchReadiness(provider, signal),
    enabled: enabled && provider !== '',
  })
}

// ref: 136a3bd443bd
