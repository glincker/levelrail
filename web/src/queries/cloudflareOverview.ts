// Matches GET /api/v1/cloudflare/overview; sections the caller cannot see come back empty.

import { queryOptions, useQuery } from '@tanstack/react-query'
import { cfRequest } from './cloudflareApi'
import { cfCache } from './cloudflareQueryOptions'
import { asCount, asList } from '../lib/utils'

export type HealthStatus = 'ok' | 'degraded' | 'down' | 'not_connected'
export type ProtectPosture = 'protected' | 'partial' | 'open' | 'unknown'

export interface OverviewCert {
  id: string
  hostname: string
  kind: string
  expires_at: string
}

export interface OverviewActivity {
  id: string
  at: string
  by: string
  action: string
  target: string
  result: string
}

export type OverviewSection =
  'health' | 'drift' | 'protect' | 'certs' | 'activity'

// Sections can be missing or null on a failed pass; section_errors names why.
export interface CloudflareOverview {
  section_errors?: Partial<Record<OverviewSection, string>> | null
  health?: {
    status: HealthStatus
    token: { valid: boolean; expires_at: string | null }
    last_sync_at: string | null
  }
  drift?: {
    total: number
    by_kind: { dns: number; tunnel: number; access: number }
  }
  protect?: {
    posture: ProtectPosture
    apps_open: number
    apps_protected: number
  }
  certs?: { expiring: OverviewCert[]; warn_days: number }
  activity?: OverviewActivity[] | null
}

export const overviewKey = ['cloudflare', 'overview'] as const

// A section that is absent stays absent so its card still shows the error note.
function toOverview(o: CloudflareOverview): CloudflareOverview {
  const { drift, certs } = o
  return {
    ...o,
    drift: drift && {
      total: asCount(drift.total ?? drift),
      by_kind: {
        dns: asCount(drift.by_kind?.dns),
        tunnel: asCount(drift.by_kind?.tunnel),
        access: asCount(drift.by_kind?.access),
      },
    },
    certs: certs && { ...certs, expiring: asList(certs.expiring) },
  }
}

export function overviewQueryOptions() {
  return queryOptions({
    ...cfCache('short'),
    queryKey: overviewKey,
    queryFn: async ({ signal }): Promise<CloudflareOverview> =>
      toOverview(
        await cfRequest<CloudflareOverview>('/api/v1/cloudflare/overview', {
          signal,
          fallbackMessage: 'Could not load the overview',
        }),
      ),
    retry: false,
  })
}

export function useCloudflareOverview(enabled: boolean) {
  return useQuery({ ...overviewQueryOptions(), enabled })
}

// ref: 2c75382f9677
