import type { CertificateStatus } from '../queries/certificates'
import type { Domain } from '../queries/domains'
import { formatDate } from './formatDate'
import { translateShared } from './activeLocale'

// Shared between DomainRow.tsx (centralized domains list) and
// DomainEditor.tsx (per-app guided add flow), both render the same
// certificateStatus.status as a Badge.
export const certStatusMeta: Record<
  CertificateStatus['status'],
  { label: string; variant: 'success' | 'warning' | 'destructive' }
> = {
  healthy: {
    get label() {
      return translateShared('certStatus:healthy', 'Healthy')
    },
    variant: 'success',
  },
  expiring_soon: {
    get label() {
      return translateShared('certStatus:expiringSoon', 'Expiring soon')
    },
    variant: 'warning',
  },
  expired: {
    get label() {
      return translateShared('certStatus:expired', 'Expired')
    },
    variant: 'destructive',
  },
}

// isInternalCert is true for a certificate Caddy's built-in CA signed: it
// lives about half a day and Caddy renews it unattended, so its expiry is
// never a warning. Browsers do not trust it until HTTPS is enabled.
export function isInternalCert(
  cert: Pick<CertificateStatus, 'issuer' | 'source'>,
): boolean {
  return (
    cert.source === 'acme' &&
    /local authority|internal/i.test(cert.issuer ?? '')
  )
}

// isProxyManagedCert is true when a fronting proxy, not this server, issues
// and renews the certificate visitors receive.
export function isProxyManagedCert(
  cert: Pick<CertificateStatus, 'source' | 'tls_owner' | 'managed_by'>,
): boolean {
  return (
    cert.managed_by === 'proxy' ||
    cert.source === 'proxy' ||
    cert.tls_owner === 'proxy'
  )
}

// effectiveDomainCert is the certificate a domain row should describe: for a
// proxy-owned hostname only what the proxy serves, never a stored internal
// certificate visitors do not receive.
export function effectiveDomainCert(
  domain: Pick<Domain, 'domain' | 'tls_owner' | 'proxy_certificate'>,
  stored?: CertificateStatus,
): CertificateStatus | undefined {
  if (domain.tls_owner !== 'proxy') return stored
  if (stored && isProxyManagedCert(stored)) return stored
  const served = domain.proxy_certificate
  if (!served) return undefined
  return {
    domain: domain.domain,
    issuer: served.issuer,
    not_before: '',
    not_after: served.not_after,
    status: served.status,
    renewal: 'ok',
    source: 'proxy',
    tls_owner: 'proxy',
  }
}

export const CERT_RENEWAL_STALLED_HINT =
  'Renewal appears stalled: this certificate is expired, or has been expiring with no renewal for hours. Check that the domain resolves to this server and that ports 80 and 443 are reachable, then look at the ingress logs.'

// certRenewalBadge returns badge props only for a stalled renewal, so a
// healthy certificate keeps its single status badge.
export function certRenewalBadge(
  cert: Pick<CertificateStatus, 'renewal' | 'acme_failure'>,
): { label: string; hint: string } | null {
  if (cert.renewal !== 'stalled') {
    return null
  }
  const reason = cert.acme_failure?.error
  const hint = translateShared(
    'certStatus:stalledHint',
    CERT_RENEWAL_STALLED_HINT,
  )
  return {
    label: translateShared('certStatus:renewalStalled', 'Renewal stalled'),
    hint: reason
      ? translateShared(
          'certStatus:stalledHintCa',
          '{{hint}} The certificate authority said: {{reason}}',
          { hint, reason },
        )
      : hint,
  }
}

// certAttentionRank orders certificates for the "needs attention first"
// view on the domains page: stalled renewals ahead of any other
// non-healthy status, healthy or missing certs last.
export function certAttentionRank(cert?: CertificateStatus): number {
  if (!cert || cert.status === 'healthy') {
    return 2
  }
  if (isInternalCert(cert) && cert.status !== 'expired') {
    return 2
  }
  return certRenewalBadge(cert) ? 0 : 1
}

function compareCertAttention(
  a: CertificateStatus | undefined,
  b: CertificateStatus | undefined,
): number {
  const rankA = certAttentionRank(a)
  const rankB = certAttentionRank(b)
  if (rankA !== rankB) {
    return rankA - rankB
  }
  return rankA === 2
    ? 0
    : new Date(a!.not_after).getTime() - new Date(b!.not_after).getTime()
}

// sortByCertAttention puts stalled-renewal items first, then non-healthy
// items by soonest expiry, leaving healthy/uncertified items in their
// existing relative order (stable sort).
export function sortByCertAttention<T>(
  items: T[],
  certFor: (item: T) => CertificateStatus | undefined,
): T[] {
  return [...items].sort((a, b) => compareCertAttention(certFor(a), certFor(b)))
}

const DAY_MS = 24 * 60 * 60 * 1000

export function certExpiryLabel(notAfter: string, now = new Date()): string {
  const end = new Date(notAfter).getTime()
  if (Number.isNaN(end)) {
    return ''
  }
  const diff = end - now.getTime()
  const days = Math.floor(Math.abs(diff) / DAY_MS)
  if (diff < 0) {
    return days === 0
      ? translateShared('certStatus:expiredToday', 'expired today')
      : translateShared('certStatus:expiredAgo', 'expired {{count}} days ago', {
          count: days,
          defaultValue_one: 'expired {{count}} day ago',
        })
  }
  return days === 0
    ? translateShared('certStatus:expiresToday', 'expires today')
    : translateShared('certStatus:expiresIn', 'expires in {{count}} days', {
        count: days,
        defaultValue_one: 'expires in {{count}} day',
      })
}

const PROXY_CERT_WARN_DAYS = 30

// proxyCertStatus turns the certificate a fronting proxy was seen serving
// into the shape the domain list renders. Untrusted ones (a proxy's default
// certificate) return undefined so they never read as healthy.
export function proxyCertStatus(
  domain: string,
  cert: { issuer: string; not_after: string; valid: boolean },
  now = new Date(),
): CertificateStatus | undefined {
  const end = new Date(cert.not_after).getTime()
  if (!cert.valid || Number.isNaN(end)) {
    return undefined
  }
  const left = end - now.getTime()
  let status: CertificateStatus['status'] = 'healthy'
  if (left < 0) {
    status = 'expired'
  } else if (left < PROXY_CERT_WARN_DAYS * DAY_MS) {
    status = 'expiring_soon'
  }
  return {
    domain,
    issuer: cert.issuer,
    not_before: '',
    not_after: cert.not_after,
    status,
    renewal: 'ok',
    source: 'acme',
    managed_by: 'proxy',
  }
}

export function certExpiryDate(notAfter: string): string {
  return formatDate(notAfter, { dateStyle: 'medium' })
}
