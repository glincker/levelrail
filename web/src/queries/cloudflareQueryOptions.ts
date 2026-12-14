// Shared cache policy for Cloudflare reads: the data is slow and rate limited, so it stays warm.

import { keepPreviousData } from '@tanstack/react-query'

function minutes(raw: unknown, fallback: number): number {
  const n = Number(raw)
  return (Number.isFinite(n) && n > 0 ? n : fallback) * 60_000
}

const env = import.meta.env

export const CF_STALE_MS = {
  // Zones, inventory, certificates and settings change rarely.
  slow: minutes(env.VITE_CF_STALE_SLOW_MIN, 5),
  // Activity, drift and the overview should look recent.
  short: minutes(env.VITE_CF_STALE_SHORT_MIN, 1),
  // Analytics for a range is a snapshot; a new range is a new key.
  range: minutes(env.VITE_CF_STALE_RANGE_MIN, 10),
}

export const CF_GC_MS = minutes(env.VITE_CF_GC_MIN, 60)

// A first load slower than this shows a retry note beside the skeleton.
export const CF_SLOW_MS =
  Number(env.VITE_CF_SLOW_MS) > 0 ? Number(env.VITE_CF_SLOW_MS) : 3000

export type CfCacheKind = keyof typeof CF_STALE_MS

// Spread into useQuery; refetch happens on mount only when stale, never on window focus.
export function cfCache(kind: CfCacheKind = 'slow') {
  return {
    staleTime: CF_STALE_MS[kind],
    gcTime: CF_GC_MS,
    refetchOnWindowFocus: false,
    // A slow call must still finish when the browser misreports being offline.
    networkMode: 'always' as const,
    placeholderData: keepPreviousData,
  }
}
