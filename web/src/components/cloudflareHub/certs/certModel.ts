import { useRuntimeSettings } from '../../../queries/runtimeSettings'
import type { OriginCert } from '../../../queries/cloudflareCerts'

const DAY_MS = 86_400_000

export const CERT_WARN_KEY = 'cloudflare.cert_warn_days'
export const DEFAULT_CERT_WARN_DAYS = 30

// Runtime setting value (int, 1 to 365); anything else falls back to the default.
export function certWarnDays(value: unknown): number {
  const n = Number(value)
  return Number.isInteger(n) && n >= 1 && n <= 365 ? n : DEFAULT_CERT_WARN_DAYS
}

export function useCertWarnDays(): number {
  const { data } = useRuntimeSettings([CERT_WARN_KEY])
  return certWarnDays(
    data?.settings.find((s) => s.key === CERT_WARN_KEY)?.value,
  )
}

export type ExpiryState = 'ok' | 'warn' | 'expired'

export function expiryState(
  iso: string,
  warnDays: number = DEFAULT_CERT_WARN_DAYS,
  now: number = Date.now(),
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
