import {
  certAttentionRank,
  effectiveDomainCert,
  isInternalCert,
} from '../../lib/certStatus'
import { TLS_WARN_DAYS } from '../../lib/domainTls'
import { domainScope } from '../../lib/standaloneDomain'
import type { CertificateStatus } from '../../queries/certificates'
import type { Domain } from '../../queries/domains'

export const STATUS_FILTERS = [
  'all',
  'attention',
  'expiring',
  'notResolving',
  'noCert',
] as const

export type StatusFilter = (typeof STATUS_FILTERS)[number]

export function isStatusFilter(value: unknown): value is StatusFilter {
  return STATUS_FILTERS.some((f) => f === value)
}

// Internal certificates renew themselves within hours, so they never expire soon.
export function isExpiring(d: Domain, stored?: CertificateStatus): boolean {
  const cert = effectiveDomainCert(d, stored)
  if (cert && isInternalCert(cert)) return false
  if (d.tls_days_left !== undefined) return d.tls_days_left < TLS_WARN_DAYS
  return cert !== undefined && cert.status !== 'healthy'
}

export interface ExpiryMark {
  domain: string
  /** Which owner's page to open; two apps can share one name. */
  app: string
  days: number
  expiring: boolean
}

// Soonest first. Self renewing internal certificates would only be noise.
export function expiryMarks(
  domains: readonly Domain[],
  stored: ReadonlyMap<string, CertificateStatus>,
  now = Date.now(),
): ExpiryMark[] {
  const marks: ExpiryMark[] = []
  for (const d of domains) {
    const cert = effectiveDomainCert(d, stored.get(d.domain))
    if (d.fallback || (cert && isInternalCert(cert))) continue
    const days =
      d.tls_days_left ??
      Math.floor((Date.parse(cert?.not_after ?? '') - now) / 86_400_000)
    if (Number.isNaN(days)) continue
    marks.push({
      domain: d.domain,
      app: domainScope(d),
      days,
      expiring: isExpiring(d, stored.get(d.domain)),
    })
  }
  return marks.sort((a, b) => a.days - b.days)
}

// Everything known without a DNS lookup; rank 2 is healthy or no certificate.
export function needsAttention(d: Domain, stored?: CertificateStatus): boolean {
  return (
    certAttentionRank(effectiveDomainCert(d, stored)) < 2 ||
    isExpiring(d, stored) ||
    Boolean(d.issues?.length) ||
    Boolean(d.acme_failure && d.tls_owner !== 'proxy') ||
    Boolean(d.fallback)
  )
}

// A generated sslip.io name is a fallback, not a domain the operator set.
export function isOwnDomain(name: string | undefined): boolean {
  return Boolean(name) && !name?.endsWith('.sslip.io')
}

export function hostOf(url: string): string {
  return URL.canParse(url) ? new URL(url).hostname : ''
}
