import type { AcmeFailure } from '../queries/domainCheck'
import type { CertificateCenterRow } from './certificateCenter'

// Fallback windows when the operator has not set tls.library.expiry_warn_days;
// critical is the "fix it this week" line, so it stays env tunable too.
export const CERT_EXPIRY_WARN_DAYS = Number(
  import.meta.env.VITE_CERT_EXPIRY_WARN_DAYS ?? 21,
)
export const CERT_EXPIRY_CRITICAL_DAYS = Number(
  import.meta.env.VITE_CERT_EXPIRY_CRITICAL_DAYS ?? 7,
)

export type ExpiryChipTone = 'expired' | 'critical' | 'warn' | 'ok'

export function expiryChipTone(
  days: number,
  warnDays: number = CERT_EXPIRY_WARN_DAYS,
  criticalDays: number = CERT_EXPIRY_CRITICAL_DAYS,
): ExpiryChipTone {
  if (days < 0) return 'expired'
  if (days <= criticalDays) return 'critical'
  if (days <= warnDays) return 'warn'
  return 'ok'
}

const DAY_MS = 86_400_000

/** Expired or failing rows come first, then the soonest expiry; undated rows last. */
export function sortCertRows(
  rows: CertificateCenterRow[],
  now: number = Date.now(),
): CertificateCenterRow[] {
  const key = (r: CertificateCenterRow) => {
    const at = r.cert?.not_after ? Date.parse(r.cert.not_after) : Number.NaN
    const dated = !Number.isNaN(at)
    const failing = Boolean(r.cert?.acme_failure ?? r.acmeFailure)
    const pinned = failing || (dated && at <= now) ? 0 : 1
    return { pinned, at: dated ? at : Number.POSITIVE_INFINITY }
  }
  return [...rows].sort((a, b) => {
    const ka = key(a)
    const kb = key(b)
    if (ka.pinned !== kb.pinned) return ka.pinned - kb.pinned
    if (ka.at !== kb.at) return ka.at < kb.at ? -1 : 1
    return a.domain.localeCompare(b.domain)
  })
}

export function wholeDaysLeft(notAfter: string, now: number = Date.now()) {
  return Math.ceil((Date.parse(notAfter) - now) / DAY_MS)
}

export type RenewOutcome =
  | { kind: 'idle' }
  | { kind: 'waiting' }
  | { kind: 'renewed'; until: string }
  | { kind: 'failed'; failure: AcmeFailure }

/** Decide the inline result from what the list now says versus when we asked. */
export function renewOutcome(
  requestedAt: number | null,
  notAfterBefore: string | undefined,
  notAfterNow: string | undefined,
  failure: AcmeFailure | undefined,
): RenewOutcome {
  if (requestedAt === null) return { kind: 'idle' }
  if (
    notAfterNow &&
    (!notAfterBefore || Date.parse(notAfterNow) > Date.parse(notAfterBefore))
  ) {
    return { kind: 'renewed', until: notAfterNow }
  }
  if (failure && Date.parse(failure.at) >= requestedAt) {
    return { kind: 'failed', failure }
  }
  return { kind: 'waiting' }
}

// ref: 8835510ee0ea
