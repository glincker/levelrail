// Matches /api/v1/cloudflare/zones; a setting the token cannot read is omitted.

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'
import { cfCache } from './cloudflareQueryOptions'

export const SSL_MODES = ['off', 'flexible', 'full', 'strict'] as const
export const MIN_TLS = ['1.0', '1.1', '1.2', '1.3'] as const
export const CACHE_LEVELS = ['aggressive', 'basic', 'simplified'] as const

export type OnOff = 'on' | 'off'

export interface ZoneSettings {
  ssl?: (typeof SSL_MODES)[number]
  always_use_https?: OnOff
  min_tls_version?: (typeof MIN_TLS)[number]
  development_mode?: OnOff
  cache_level?: (typeof CACHE_LEVELS)[number]
}

export interface CloudflareZone {
  id: string
  name: string
  status: string
  plan: string
  nameservers: string[]
  settings: ZoneSettings
  favicon?: boolean
}

export interface ZoneSettingsPatch extends ZoneSettings {
  dry_run?: boolean
}

export interface ZoneDiffLine {
  field: string
  before: unknown
  after: unknown
}

export interface ZoneChangeResult {
  plan: {
    resource: 'zone_settings'
    id: string
    action: 'update'
    before: Record<string, unknown>
    after: Record<string, unknown>
    diff: ZoneDiffLine[]
    critical: boolean
    reason?: string
  }
  dry_run: boolean
  applied: boolean
  result?: ZoneSettings
}

export const cloudflareZonesKey = ['cloudflare', 'zones'] as const

export function useCloudflareZones(enabled: boolean) {
  return useQuery({
    ...cfCache('slow'),
    queryKey: cloudflareZonesKey,
    queryFn: ({ signal }) =>
      apiRequest<{ zones: CloudflareZone[] }>('/api/v1/cloudflare/zones', {
        signal,
        fallbackMessage: 'Could not load Cloudflare zones',
      }),
    enabled,
    retry: false,
  })
}

export function useChangeZoneSettings() {
  return useApiMutation<
    ZoneChangeResult,
    { zone: string; patch: ZoneSettingsPatch }
  >({
    meta: { errorToast: false },
    fn: ({ zone, patch }) =>
      apiRequest<ZoneChangeResult>(
        `/api/v1/cloudflare/zones/${encodeURIComponent(zone)}/settings`,
        {
          method: 'PATCH',
          body: patch,
          fallbackMessage: 'Could not change the zone settings',
        },
      ),
    // A dry run changes nothing, so only a real apply refreshes the list.
    invalidate: (vars) => (vars.patch.dry_run ? [] : [cloudflareZonesKey]),
  })
}

// ref: 5fc8b3fb2b4d
