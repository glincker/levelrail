import type {
  CloudflareCheck,
  CloudflareFeature,
  CloudflareHub,
  CloudflarePermission,
} from '../queries/cloudflareHub'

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

export const ROLL_FEATURE = 'token_roll'

// Capabilities shown as cards, in display order; account, zones and token_roll are plumbing.
export const CAPABILITY_ORDER = [
  'dns',
  'tunnels',
  'r2',
  'pages',
  'workers',
  'ssl',
  'access',
] as const
export type CapabilityName = (typeof CAPABILITY_ORDER)[number]

// Levelrail page that is the real home of a capability; none yet for the rest (no stubs).
export const CAPABILITY_LINKS: Partial<Record<CapabilityName, string>> = {
  dns: '/dns',
  tunnels: '/settings/cloudflare-tunnel',
  ssl: '/settings/certificates',
}

// Secondary page links shown as a quieter action with their own label.
export const CAPABILITY_SECONDARY: Partial<
  Record<CapabilityName, { to: string; labelKey: 'openBackups' }>
> = {
  r2: { to: '/settings/backup-targets', labelKey: 'openBackups' },
}

export function findFeature(
  check: CloudflareCheck | undefined,
  name: string,
): CloudflareFeature | undefined {
  return check?.features.find((f) => f.feature === name)
}

export function canRoll(check: CloudflareCheck | undefined): boolean {
  const f = findFeature(check, ROLL_FEATURE)
  return f ? f.enabled : false
}

export type HubAction = 'connect' | 'fix' | 'rotate' | 'recheck'

// One primary action for the header, by urgency.
export function hubAction(hub: CloudflareHub, now: number): HubAction {
  const check = hub.check
  if (!hub.connected || !check) return 'connect'
  const broken = check.features.some(
    (f) => f.feature !== ROLL_FEATURE && featureState(f) === 'missing',
  )
  if (!check.valid || broken) return 'fix'
  const exp = expiryState(check.expires_at, now).state
  if ((exp === 'soon' || exp === 'expired') && canRoll(check)) return 'rotate'
  return 'recheck'
}

// Prefer the dashboard link of the first missing scope, else the prefilled create link.
export function fixUrl(hub: CloudflareHub): string {
  const missing = hub.check?.features.find(
    (f) => f.feature !== ROLL_FEATURE && featureState(f) === 'missing',
  )
  return missing?.edit_url || createTokenUrl(hub.help.token_url)
}

export type PermissionStatus = 'granted' | 'missing' | 'unchecked'

// A permission is granted when every feature it unlocks is enabled.
export function permissionStatus(
  p: CloudflarePermission,
  check: CloudflareCheck,
): PermissionStatus {
  const states = p.features
    .map((name) => findFeature(check, name))
    .filter((f): f is CloudflareFeature => f !== undefined)
    .map(featureState)
  if (states.length === 0) return 'unchecked'
  if (states.includes('missing')) return 'missing'
  return states.every((s) => s === 'ready') ? 'granted' : 'unchecked'
}

// ref: 3b5f9d79e040
