import type { CloudflareFeature } from '../queries/cloudflareHub'

// Days before expiry that turn the token card amber; the server alerts on its own schedule.
function days(raw: unknown, fallback: number): number {
  const n = Number(raw)
  return Number.isFinite(n) && n > 0 ? n : fallback
}
export const CLOUDFLARE_EXPIRY_WARN_DAYS = days(
  import.meta.env.VITE_CLOUDFLARE_TOKEN_WARN_DAYS,
  14,
)

const DEFAULT_TOKEN_URL = 'https://dash.cloudflare.com/profile/api-tokens'
const DAY_MS = 86_400_000

export type ExpiryState = 'none' | 'ok' | 'soon' | 'expired'

export function expiryState(
  expiresAt: string | undefined,
  now: number,
  warnDays = CLOUDFLARE_EXPIRY_WARN_DAYS,
): { state: ExpiryState; daysLeft: number } {
  if (!expiresAt) return { state: 'none', daysLeft: 0 }
  const ms = Date.parse(expiresAt)
  if (Number.isNaN(ms)) return { state: 'none', daysLeft: 0 }
  const daysLeft = Math.floor((ms - now) / DAY_MS)
  if (ms <= now) return { state: 'expired', daysLeft }
  return { state: daysLeft <= warnDays ? 'soon' : 'ok', daysLeft }
}

export type FeatureState = 'ready' | 'missing' | 'unchecked'

export function featureState(f: CloudflareFeature): FeatureState {
  if (f.enabled) return 'ready'
  return f.evidence === 'unknown' ? 'unchecked' : 'missing'
}

// Only the "dns" key is documented for prefill; unknown keys are dropped by the dashboard.
export function createTokenUrl(base: string | undefined): string {
  const keys = JSON.stringify([{ key: 'dns', type: 'edit' }])
  const q = new URLSearchParams({
    permissionGroupKeys: keys,
    accountId: '*',
    zoneId: 'all',
    name: 'Levelrail',
  })
  return `${base || DEFAULT_TOKEN_URL}?${q.toString()}`
}

export const METER_SEGMENTS = 12

// Remaining share of the token lifetime in segments; null when the start is unknown.
export function meterSegments(
  notBefore: string | undefined,
  expiresAt: string | undefined,
  now: number,
): number | null {
  if (!notBefore || !expiresAt) return null
  const start = Date.parse(notBefore)
  const end = Date.parse(expiresAt)
  if (Number.isNaN(start) || Number.isNaN(end) || end <= start) return null
  const left = Math.min(1, Math.max(0, (end - now) / (end - start)))
  return Math.ceil(left * METER_SEGMENTS)
}

// ref: 3b5f9d79e040
