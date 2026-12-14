export type SecretExpiryState = 'none' | 'expired' | 'soon' | 'ok'

const DAY_MS = 24 * 60 * 60 * 1000

/** Classifies an expiry against the server warning window; undefined warnDays never reports soon. */
export function secretExpiryState(
  expiresAt: string | undefined,
  warnDays: number | undefined,
  now: number,
): SecretExpiryState {
  if (!expiresAt) return 'none'
  const at = Date.parse(expiresAt)
  if (Number.isNaN(at)) return 'none'
  if (at <= now) return 'expired'
  if (warnDays !== undefined && at - now <= warnDays * DAY_MS) return 'soon'
  return 'ok'
}

/** Smallest date the picker may offer: tomorrow, because the server rejects past times. */
export function minExpiryDate(now: number): string {
  return new Date(now + DAY_MS).toISOString().slice(0, 10)
}

// ref: c488d05adee2
