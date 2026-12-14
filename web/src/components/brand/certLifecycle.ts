const DAY_MS = 86_400_000

export type CertLifecycle =
  'active' | 'pending' | 'expiring' | 'expired' | 'revoked' | 'other'

// Raw provider status first, then the clock: revoked and expired always win.
export function certLifecycle(
  status: string,
  expiresAt: string | undefined,
  warnDays: number,
  now: number = Date.now(),
): { state: CertLifecycle; days: number } {
  const s = status.toLowerCase()
  const at = expiresAt ? new Date(expiresAt).getTime() : Number.NaN
  const days = Number.isNaN(at) ? 0 : Math.ceil((at - now) / DAY_MS)
  if (s === 'revoked' || s === 'deleted') return { state: 'revoked', days }
  if (s === 'expired' || (!Number.isNaN(at) && at <= now)) {
    return { state: 'expired', days }
  }
  if (s.startsWith('pending') || s === 'initializing') {
    return { state: 'pending', days }
  }
  if (s !== 'active' && s !== 'healthy' && s !== 'expiring_soon') {
    return { state: 'other', days }
  }
  if (s === 'expiring_soon' || (!Number.isNaN(at) && days <= warnDays)) {
    return { state: 'expiring', days }
  }
  return { state: 'active', days }
}

// ref: 21e97a52d3b3
