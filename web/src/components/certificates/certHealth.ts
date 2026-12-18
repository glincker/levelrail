import { useRuntimeSettings } from '../../queries/runtimeSettings'
import { isInternalCert } from '../../lib/certStatus'
import type { CertificateCenterRow } from '../../lib/certificateCenter'
import { certLifecycle } from '../brand/certLifecycle'

export type ExpiryTone = 'ok' | 'warn' | 'danger' | 'muted'

export const TONE_TEXT: Record<ExpiryTone, string> = {
  ok: 'text-tone-success',
  warn: 'text-tone-warning',
  danger: 'text-tone-danger',
  muted: 'text-muted-foreground',
}

export const TONE_DOT: Record<ExpiryTone, string> = {
  ok: 'bg-tone-success',
  warn: 'bg-tone-warning',
  danger: 'bg-tone-danger',
  muted: 'bg-muted-foreground',
}

/** Shared row shell: one line on desktop, wraps cleanly on phones. */
export const ROW_CLASS =
  'flex flex-wrap items-center gap-x-3 gap-y-1.5 px-3 py-2 outline-none hover:bg-muted/40 focus-within:bg-muted/40 md:flex-nowrap'

export type CertHealth = 'expired' | 'expiring' | 'healthy'
export type HealthFilter = CertHealth | 'unused'

export const HEALTH_TONE: Record<HealthFilter, ExpiryTone> = {
  expired: 'danger',
  expiring: 'warn',
  healthy: 'ok',
  unused: 'muted',
}

export function isHealthFilter(v: unknown): v is HealthFilter {
  return (
    v === 'expired' || v === 'expiring' || v === 'healthy' || v === 'unused'
  )
}

const WARN_KEY = 'tls.library.expiry_warn_days'

/** The operator's expiry warning window from runtime settings, undefined when unreadable. */
export function useExpiryWarnDays(): number | undefined {
  const { data } = useRuntimeSettings([WARN_KEY])
  const v = data?.settings.find((s) => s.key === WARN_KEY)?.value
  return typeof v === 'number' ? v : undefined
}

/** Health from whole days left; without a warning window nothing counts as expiring. */
export function healthOf(
  days: number,
  warnDays: number | undefined,
): CertHealth {
  if (days < 0) return 'expired'
  if (warnDays !== undefined && days <= warnDays) return 'expiring'
  return 'healthy'
}

export interface TimelineItem {
  id: string
  name: string
  notAfter: string
  days: number
  health: CertHealth
}

export const domainRowId = (domain: string) => `cert-row-${domain}`

/** Health of a domain row's certificate, undefined when it has no dated certificate. */
export function domainHealth(
  row: CertificateCenterRow,
): CertHealth | undefined {
  const { cert } = row
  if (!cert?.not_after || isInternalCert(cert)) return undefined
  const { state } = certLifecycle(cert.status, cert.not_after, 0)
  if (state === 'expired' || state === 'revoked') return 'expired'
  return state === 'expiring' ? 'expiring' : 'healthy'
}

// ref: 51d0efa9f4a4
