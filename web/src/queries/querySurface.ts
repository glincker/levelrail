// GET /api/v1/dns/queries (internal/api/dns_queries.go); logs and access reuse their own queries.

import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export type QuerySource =
  'logs' | 'access' | 'dns' | 'metrics' | 'traces' | 'changes'

/** Sources that read one app at a time, so Run needs an app. */
export const APP_BOUND_SOURCES: readonly QuerySource[] = [
  'access',
  'metrics',
  'traces',
  'changes',
]

export const DNS_QUERY_LOG_SETTING = 'dns.query_log_enabled'

export interface DnsQueryFilters {
  app: string
  qname: string
  rcode: string
  since: string
}

export interface DnsQueryRecord {
  time: string
  source?: string
  app?: string
  qname: string
  qtype: string
  rcode: string
  answers: number
  latency_us: number
  reason: string
}

export interface DnsQueriesResponse {
  enabled: boolean
  privacy: string
  queries: DnsQueryRecord[] | null
}

export function dnsQueryParams(f: DnsQueryFilters): URLSearchParams {
  const q = new URLSearchParams()
  if (f.app !== '') q.set('app', f.app)
  if (f.qname !== '') q.set('qname', f.qname)
  if (f.rcode !== '') q.set('rcode', f.rcode)
  if (f.since !== '') q.set('since', f.since)
  return q
}

export function dnsQueriesQueryOptions(f: DnsQueryFilters) {
  return queryOptions({
    queryKey: ['dns-queries', f] as const,
    queryFn: async () => {
      const res = await fetch(`/api/v1/dns/queries?${dnsQueryParams(f)}`)
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `dns queries failed: ${res.status}`),
        )
      }
      return (await res.json()) as DnsQueriesResponse
    },
  })
}

// Runs even when the log is off: the response carries the enabled flag the off state needs.
export function useDnsQueries(f: DnsQueryFilters, enabled: boolean) {
  return useQuery({ ...dnsQueriesQueryOptions(f), enabled })
}

const SINCE_MS: Record<string, number> = {
  '15m': 15 * 60_000,
  '1h': 60 * 60_000,
  '24h': 24 * 60 * 60_000,
}

export function sinceToRange(since: string, now: number) {
  const span = SINCE_MS[since] ?? 60 * 60_000
  return {
    fromIso: new Date(now - span).toISOString(),
    toIso: new Date(now).toISOString(),
  }
}

// ref: 29ea82588447
