// Pure rules for the status page custom domain: one verdict, when to poll,
// which host to suggest.
import type { Tone } from '../components/kit/tone'
import type { StatusDomain } from '../queries/statusPageDomain'

export type DomainVerdict =
  | 'unset'
  | 'off'
  | 'conflict'
  | 'dns'
  | 'propagating'
  | 'certPending'
  | 'certFailed'
  | 'unreachable'
  | 'live'

export function domainVerdict(d: StatusDomain): DomainVerdict {
  if (d.route.state === 'unset') return 'unset'
  if (d.route.state === 'conflict') return 'conflict'
  if (d.route.state === 'off') return 'off'
  if (d.dns && d.dns.status !== 'connected') {
    return d.dns.status === 'propagating' ? 'propagating' : 'dns'
  }
  if (d.certificate?.state === 'failed') return 'certFailed'
  if (d.certificate?.state === 'pending') return 'certPending'
  return d.http?.state === 'ok' ? 'live' : 'unreachable'
}

export const VERDICT_TONE: Record<DomainVerdict, Tone> = {
  unset: 'neutral',
  off: 'neutral',
  conflict: 'danger',
  dns: 'warning',
  propagating: 'info',
  certPending: 'info',
  certFailed: 'danger',
  unreachable: 'warning',
  live: 'success',
}

/** Only states that can change without the operator doing anything. */
export function shouldPollDomain(d: StatusDomain | undefined): boolean {
  if (!d) return false
  const v = domainVerdict(d)
  if (v === 'dns') return d.dns?.status !== 'unconfigured'
  return v === 'propagating' || v === 'certPending' || v === 'unreachable'
}

const DASHBOARD_LABELS = new Set([
  'admin',
  'app',
  'console',
  'control',
  'cp',
  'dash',
  'dashboard',
  'manage',
  'panel',
  'www',
])

export function suggestStatusHost(
  appsBase: string | undefined,
  primary: string | undefined,
): string | null {
  if (appsBase) return `status.${appsBase}`
  if (!primary) return null
  const [first = '', ...rest] = primary.split('.')
  // dash.example.com is a name for the dashboard, so its sibling is suggested.
  const sibling = rest.length > 1 && DASHBOARD_LABELS.has(first)
  return `status.${sibling ? rest.join('.') : primary}`
}

/** Drops what people paste around a hostname: scheme, path, port, final dot. */
export function cleanHost(raw: string): string {
  return raw
    .trim()
    .toLowerCase()
    .replace(/^[a-z][a-z0-9+.-]*:\/\//, '')
    .replace(/[/?#].*$/, '')
    .replace(/:\d+$/, '')
    .replace(/\.$/, '')
}

// ref: 7318682db039
