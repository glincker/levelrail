import type { OriginCert } from '../../../queries/cloudflareCerts'

const DAY_MS = 86_400_000

function envInt(raw: unknown, fallback: number): number {
  const n = Number(raw)
  return Number.isFinite(n) && n > 0 ? Math.floor(n) : fallback
}

// Days before expiry that turn a certificate chip to a warning; mirrors the alert window.
export const CERT_WARN_DAYS = envInt(import.meta.env.VITE_CF_CERT_WARN_DAYS, 30)

export type ExpiryState = 'ok' | 'warn' | 'expired'

export function expiryState(
  iso: string,
  now: number = Date.now(),
  warnDays: number = CERT_WARN_DAYS,
): ExpiryState {
  const at = new Date(iso).getTime()
  if (Number.isNaN(at)) return 'ok'
  if (at <= now) return 'expired'
  return at - now <= warnDays * DAY_MS ? 'warn' : 'ok'
}

export const VALIDITY_QUICK = [90, 365] as const
export const VALIDITY_MORE = [7, 30, 730, 1095, 5475] as const
export const DEFAULT_VALIDITY = 90

// Apex plus wildcard is the safe default when no proxied hostnames are known.
export function defaultHosts(zone: string, proxied: string[]): string[] {
  const unique = [...new Set(proxied)]
  return unique.length > 0 ? unique : [zone, `*.${zone}`]
}

export function isZoneId(id: string): boolean {
  return /^[0-9a-f]{32}$/i.test(id)
}

export function installLabel(i: { app: string; domain: string }): string {
  return `${i.app}/${i.domain}`
}

export const isManaged = (c: OriginCert) => c.levelrail_managed

// ref: 121ccf2ad58a
