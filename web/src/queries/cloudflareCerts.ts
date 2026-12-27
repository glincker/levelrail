// Matches /api/v1/cloudflare/certificates and /zones/{id}/ssl-mode.

import { useQuery } from '@tanstack/react-query'
import { asList } from '../lib/utils'
import { cfRequest, hasCode } from './cloudflareApi'
import type { StepUpNeed } from './cloudflareDnsEditor'
import { useApiMutation } from './useApiMutation'
import { cfCache } from './cloudflareQueryOptions'

export type SslMode = 'off' | 'flexible' | 'full' | 'strict'
export const CERT_SSL_MODES: readonly SslMode[] = [
  'off',
  'flexible',
  'full',
  'strict',
]
export type CertSource = 'ok' | 'unavailable' | 'forbidden' | 'not_connected'
export type KeyType = 'rsa' | 'ecc'

export interface InstallTarget {
  app: string
  domain: string
}

export interface EdgeCert {
  id: string
  type: 'universal' | 'advanced' | 'custom'
  hosts: string[]
  status: string
  authority: string
  expires_at: string
}

export interface OriginCert {
  id: string
  hosts: string[]
  key_type: KeyType
  expires_at: string
  installed: InstallTarget[]
  levelrail_managed: boolean
}

export interface CertZone {
  zone_id: string
  zone: string
  ssl_mode: SslMode
  edge: EdgeCert[]
  origin: OriginCert[]
}

export interface CertificatesList {
  zones: CertZone[]
  sources: { cloudflare: CertSource }
}

export interface IssueBody {
  zone_id: string
  hosts: string[]
  key_type: KeyType
  validity_days: number
  install: InstallTarget
  dry_run: boolean
}

export interface IssuePlan {
  plan: {
    issue: { hosts: string[]; validity_days: number; key_type: KeyType }
    install: { app: string; domain: string; replaces?: unknown }
  }
  critical: boolean
  step_up?: StepUpNeed
}

export interface IssueResult {
  certificate: { id: string; hosts: string[]; expires_at: string }
  installed: InstallTarget | null
}

export interface RevokePlan {
  plan: { revoke: unknown; uninstall: unknown }
  critical: boolean
  step_up?: StepUpNeed
}

export interface SslModePlan {
  zone_id: string
  from: SslMode
  mode: SslMode
  missing: string[]
  critical: boolean
  step_up?: StepUpNeed
  dry_run: boolean
}

export interface CertInUse {
  installed: InstallTarget[]
}

export const certsKey = ['cloudflare', 'certificates'] as const
const BASE = '/api/v1/cloudflare/certificates'

export const isCertInUse = (e: unknown) => hasCode(e, 'cert_in_use')
export const isOriginNotReady = (e: unknown) => hasCode(e, 'origin_not_ready')
export const isMissingGrant = (e: unknown) => hasCode(e, 'missing_grant')

// An origin certificate Cloudflare lists without hostnames arrives as hosts: null.
function toCertificates(l: CertificatesList): CertificatesList {
  return {
    ...l,
    zones: asList(l.zones).map((z) => ({
      ...z,
      edge: asList(z.edge).map((c) => ({ ...c, hosts: asList(c.hosts) })),
      origin: asList(z.origin).map((c) => ({
        ...c,
        hosts: asList(c.hosts),
        installed: asList(c.installed),
      })),
    })),
  }
}

export function useCertificates() {
  return useQuery({
    ...cfCache('slow'),
    queryKey: certsKey,
    queryFn: async ({ signal }): Promise<CertificatesList> =>
      toCertificates(
        await cfRequest<CertificatesList>(BASE, {
          signal,
          fallbackMessage: 'Could not load certificates',
        }),
      ),
    retry: false,
  })
}

export function useIssueOrigin() {
  return useApiMutation<IssuePlan | IssueResult, IssueBody>({
    meta: { errorToast: false },
    fn: (body) =>
      cfRequest(`${BASE}/origin`, {
        method: 'POST',
        body,
        fallbackMessage: 'Could not issue the certificate',
      }),
    invalidate: (v) => (v.dry_run ? [] : [[...certsKey]]),
  })
}

export function useRevokeOrigin() {
  return useApiMutation<
    RevokePlan | null,
    { id: string; dry_run: boolean; force: boolean }
  >({
    meta: { errorToast: false },
    fn: ({ id, dry_run, force }) => {
      const qs = new URLSearchParams()
      if (dry_run) qs.set('dry_run', 'true')
      if (force) qs.set('force', 'true')
      const q = qs.toString()
      return cfRequest(
        `${BASE}/origin/${encodeURIComponent(id)}${q ? `?${q}` : ''}`,
        {
          method: 'DELETE',
          fallbackMessage: 'Could not revoke the certificate',
        },
      )
    },
    invalidate: (v) => (v.dry_run ? [] : [[...certsKey]]),
  })
}

export function useSetSslMode() {
  return useApiMutation<
    SslModePlan | { zone_id: string; mode: SslMode },
    { zone: string; mode: SslMode; dry_run: boolean; force: boolean }
  >({
    meta: { errorToast: false },
    fn: ({ zone, ...body }) =>
      cfRequest(
        `/api/v1/cloudflare/zones/${encodeURIComponent(zone)}/ssl-mode`,
        {
          method: 'PUT',
          body,
          fallbackMessage: 'Could not change the SSL mode',
        },
      ),
    invalidate: (v) => (v.dry_run ? [] : [[...certsKey]]),
  })
}

// ref: ad09c5f8b582
