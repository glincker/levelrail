// Matches /api/v1/cloudflare/zones/{zone_id}/cache and /analytics. Every wire shape of the Cache tab lives here.

import { useQuery } from '@tanstack/react-query'
import { cfRequest, hasCode, isCfUnavailable } from './cloudflareApi'
import type { StepUpNeed } from './cloudflareDnsEditor'
import { useApiMutation } from './useApiMutation'
import { cfCache } from './cloudflareQueryOptions'

export const PURGE_KINDS = [
  'urls',
  'tags',
  'hosts',
  'prefixes',
  'everything',
] as const
export type PurgeKind = (typeof PURGE_KINDS)[number]
export type PurgeSource = 'hub' | 'app' | 'deploy'
export type AnalyticsRange = '24h' | '7d' | '30d'
export type AnalyticsStep = 'hour' | 'day'

export interface RecentPurge {
  at: string
  by: string
  kind: PurgeKind
  count: number
  source: PurgeSource
}

export interface ZoneCache {
  zone_id: string
  cache_level: string
  browser_ttl: number
  development_mode: { on: boolean; expires_at?: string }
  always_online: string
  tiered_cache: string
  recent_purges: RecentPurge[]
}

export interface PurgeBody {
  urls?: string[]
  tags?: string[]
  hosts?: string[]
  prefixes?: string[]
  everything?: true
  dry_run: boolean
}

export interface PurgePlan {
  plan: {
    purge: { kind: PurgeKind; count: number; sample: string[]; batches: number }
  }
  critical: boolean
  step_up: StepUpNeed
}

export interface DevModePlan {
  plan: { development_mode: { on: boolean } }
  critical: boolean
  step_up: StepUpNeed
}

export interface AnalyticsPoint {
  t: string
  requests: number
  cached_requests: number
  bytes: number
  cached_bytes: number
  threats: number
  status_4xx: number
  status_5xx: number
}

export type AnalyticsTotals = Omit<AnalyticsPoint, 't'>

export interface ZoneAnalytics {
  series: AnalyticsPoint[]
  totals: AnalyticsTotals
  range: { since: string; until: string; step: AnalyticsStep }
}

export const cacheKey = (zone: string) => ['cloudflare', 'cache', zone] as const
export const analyticsKey = (zone: string, range: AnalyticsRange) =>
  ['cloudflare', 'analytics', zone, range] as const

const BASE = '/api/v1/cloudflare'
const zonePath = (zone: string) => `${BASE}/zones/${encodeURIComponent(zone)}`
const HOUR_MS = 3_600_000
const RANGE_MS: Record<AnalyticsRange, number> = {
  '24h': 24 * HOUR_MS,
  '7d': 7 * 24 * HOUR_MS,
  '30d': 30 * 24 * HOUR_MS,
}

export const isCacheUnavailable = isCfUnavailable
export const isMissingGrant = (e: unknown) => hasCode(e, 'missing_grant')
export const isInvalidPurge = (e: unknown) => hasCode(e, 'invalid_purge')
export const isOutsideZone = (e: unknown) => hasCode(e, 'url_outside_zone')
export const isInvalidRange = (e: unknown) => hasCode(e, 'invalid_range')

// The last 24 hours read hourly, longer windows read daily.
export function analyticsParams(range: AnalyticsRange, now: number) {
  const step: AnalyticsStep = range === '24h' ? 'hour' : 'day'
  return {
    since: new Date(now - RANGE_MS[range]).toISOString(),
    until: new Date(now).toISOString(),
    step,
  }
}

// Exactly one purge kind goes on the wire; the server rejects a mix.
export function purgeBody(
  kind: PurgeKind,
  items: string[],
  dryRun: boolean,
): PurgeBody {
  if (kind === 'everything') return { everything: true, dry_run: dryRun }
  const body: PurgeBody = { dry_run: dryRun }
  body[kind] = items
  return body
}

export function useZoneCache(zone: string) {
  return useQuery({
    ...cfCache('slow'),
    queryKey: cacheKey(zone),
    queryFn: ({ signal }) =>
      cfRequest<ZoneCache>(`${zonePath(zone)}/cache`, {
        signal,
        fallbackMessage: 'Could not load the cache settings',
      }),
    enabled: zone !== '',
    retry: false,
  })
}

export function useZoneAnalytics(zone: string, range: AnalyticsRange) {
  return useQuery({
    ...cfCache('range'),
    queryKey: analyticsKey(zone, range),
    queryFn: ({ signal }) => {
      const p = analyticsParams(range, Date.now())
      const qs = new URLSearchParams(p).toString()
      return cfRequest<ZoneAnalytics>(`${zonePath(zone)}/analytics?${qs}`, {
        signal,
        fallbackMessage: 'Could not load the analytics',
      })
    },
    enabled: zone !== '',
    retry: false,
  })
}

export function purgeRequest<T>(zone: string, body: PurgeBody): Promise<T> {
  return cfRequest<T>(`${zonePath(zone)}/cache/purge`, {
    method: 'POST',
    body,
    fallbackMessage: 'Could not purge the cache',
  })
}

export function previewPurge(
  zone: string,
  kind: PurgeKind,
  items: string[],
): Promise<PurgePlan> {
  return purgeRequest<PurgePlan>(zone, purgeBody(kind, items, true))
}

export function usePurge(zone: string) {
  return useApiMutation<unknown, { kind: PurgeKind; items: string[] }>({
    meta: { errorToast: false },
    fn: ({ kind, items }) => purgeRequest(zone, purgeBody(kind, items, false)),
    invalidate: [[...cacheKey(zone)]],
  })
}

export function useDevMode(zone: string) {
  return useApiMutation<DevModePlan | null, boolean>({
    meta: { errorToast: false },
    fn: (on) =>
      cfRequest<DevModePlan | null>(
        `${zonePath(zone)}/cache/development-mode`,
        {
          method: 'PUT',
          body: { on, dry_run: false },
          fallbackMessage: 'Could not change development mode',
        },
      ),
    invalidate: [[...cacheKey(zone)]],
  })
}

// ref: 3006d2d64be2
