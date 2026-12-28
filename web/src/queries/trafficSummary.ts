import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'

// Fields read from GET /api/v1/traffic/summary (trafficSummaryResource).
export interface TrafficSummary {
  // Domains that need a person.
  attention?: number
  domains_not_resolving?: number
  zones_not_delegated?: number
  routes_with_errors?: number
  // Signals the server could not work out, so a missing count is not zero.
  unavailable?: string[]
}

export const trafficSummaryKeys = {
  all: ['traffic', 'summary'] as const,
}

const MISSING_ENDPOINT_STATUSES = new Set([404, 405, 501])

// A missing endpoint resolves to null so the sidebar just shows no badge.
export async function fetchTrafficSummary(
  signal?: AbortSignal,
): Promise<TrafficSummary | null> {
  const res = await fetch('/api/v1/traffic/summary', {
    signal: readSignal(signal),
  })
  if (MISSING_ENDPOINT_STATUSES.has(res.status)) return null
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `fetch traffic summary failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as TrafficSummary
}

export function trafficSummaryQueryOptions() {
  return queryOptions({
    queryKey: trafficSummaryKeys.all,
    queryFn: ({ signal }) => fetchTrafficSummary(signal),
    staleTime: 30_000,
    retry: false,
  })
}

export function useTrafficSummary() {
  return useQuery(trafficSummaryQueryOptions())
}

export interface TrafficAttentionCounts {
  domains: number
  dns: number
  proxy: number
}

function count(n: number | undefined): number {
  return typeof n === 'number' && Number.isFinite(n) && n > 0
    ? Math.floor(n)
    : 0
}

/** Per-area counts of items that need a person, zero when unknown. */
export function attentionCounts(
  summary: TrafficSummary | null | undefined,
): TrafficAttentionCounts {
  return {
    domains: count(summary?.attention),
    dns: count(summary?.zones_not_delegated),
    proxy: count(summary?.routes_with_errors),
  }
}
