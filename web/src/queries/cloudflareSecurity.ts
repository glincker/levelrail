// Matches /api/v1/cloudflare/zones/{zone_id}/security. Every wire shape of the Security tab lives here.

import { useQuery } from '@tanstack/react-query'
import { cfRequest, hasCode, isCfUnavailable } from './cloudflareApi'
import type { StepUpNeed } from './cloudflareDnsEditor'
import { useApiMutation } from './useApiMutation'
import { cfCache } from './cloudflareQueryOptions'

// Ordered weakest first, so a lower index is a weaker setting.
export const SSL_MODES = ['off', 'flexible', 'full', 'strict'] as const
export type SslMode = (typeof SSL_MODES)[number]
export const MIN_TLS = ['1.0', '1.1', '1.2', '1.3'] as const
export type MinTls = (typeof MIN_TLS)[number]
export const HSTS_AGES = [
  { id: 'sixMonths', seconds: 15_552_000 },
  { id: 'oneYear', seconds: 31_536_000 },
  { id: 'twoYears', seconds: 63_072_000 },
] as const

export interface Hsts {
  enabled: boolean
  max_age: number
  include_subdomains: boolean
  preload: boolean
}

export interface ZoneSecurity {
  ssl: SslMode
  always_https: boolean
  hsts: Hsts
  min_tls: MinTls
  sources?: { cloudflare?: string }
}

export type SecurityPatch = Partial<Omit<ZoneSecurity, 'sources'>> & {
  /** Moves to strict even when a proxied host has no valid origin certificate. */
  force?: boolean
}

export interface SecurityDiffRow {
  field: string
  from: unknown
  to: unknown
  weakens: boolean
}

export interface SecurityPlan {
  diff: SecurityDiffRow[]
  /** Proxied hosts a move to strict would break. */
  missing?: string[]
  critical: boolean
  step_up: StepUpNeed
}

export const securityKey = (zone: string) =>
  ['cloudflare', 'security', zone] as const

const zonePath = (zone: string) =>
  `/api/v1/cloudflare/zones/${encodeURIComponent(zone)}/security`

export const isSecurityUnavailable = isCfUnavailable
export const isSecurityNoAccess = (e: unknown) => hasCode(e, 'missing_grant')

export function useZoneSecurity(zone: string) {
  return useQuery({
    ...cfCache('slow'),
    queryKey: securityKey(zone),
    queryFn: ({ signal }) =>
      cfRequest<ZoneSecurity>(zonePath(zone), {
        signal,
        fallbackMessage: 'Could not load the security settings',
      }),
    enabled: zone !== '',
    retry: false,
  })
}

export function previewSecurity(
  zone: string,
  patch: SecurityPatch,
): Promise<SecurityPlan> {
  return cfRequest<SecurityPlan>(zonePath(zone), {
    method: 'PUT',
    body: { ...patch, dry_run: true },
    fallbackMessage: 'Could not check the security change',
  })
}

export function useApplySecurity(zone: string) {
  return useApiMutation<unknown, SecurityPatch>({
    meta: { errorToast: false },
    fn: (patch) =>
      cfRequest(zonePath(zone), {
        method: 'PUT',
        body: { ...patch, dry_run: false },
        fallbackMessage: 'Could not change the security settings',
      }),
    invalidate: [[...securityKey(zone)]],
  })
}

// ref: 9a22c88b925d
