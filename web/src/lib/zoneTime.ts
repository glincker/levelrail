// Time zone math for the server's update window.

import { formatClock, parseWindowCron } from './autoUpdateWindow'

export const DEFAULT_LOCAL_HOUR = 2
const UTC_ZONES = ['', 'UTC', 'Etc/UTC', 'Etc/Universal', 'Universal', 'Zulu']
const SEEDED_CRON = '0 3 * * *'

export function isUtcZone(zone: string): boolean {
  return UTC_ZONES.includes(zone)
}

/** True while the stored window is still the seeded UTC one nobody chose. */
export function isUntouchedZone(policy: {
  timezone: string
  window_cron: string
  updated_at?: string
  default_applied?: boolean
}): boolean {
  if (!isUtcZone(policy.timezone)) return false
  return (
    !policy.updated_at ||
    policy.default_applied === true ||
    policy.window_cron === SEEDED_CRON
  )
}

/** The hour and minute a form starts from: 02:00 until somebody picked one. */
export function startingClock(policy: Parameters<typeof isUntouchedZone>[0]) {
  const parts = parseWindowCron(policy.window_cron)
  return isUntouchedZone(policy)
    ? { hour: DEFAULT_LOCAL_HOUR, minute: 0, days: parts.days }
    : parts
}

function offsetMinutes(zone: string, at: Date): number {
  const parts = new Intl.DateTimeFormat('en-US', {
    timeZone: zone,
    hourCycle: 'h23',
    year: 'numeric',
    month: 'numeric',
    day: 'numeric',
    hour: 'numeric',
    minute: 'numeric',
  }).formatToParts(at)
  const get = (type: Intl.DateTimeFormatPartTypes) =>
    Number(parts.find((p) => p.type === type)?.value ?? 0)
  const wall = Date.UTC(
    get('year'),
    get('month') - 1,
    get('day'),
    get('hour'),
    get('minute'),
  )
  // The parts drop seconds, so compare from the start of the same minute.
  return (wall - Math.floor(at.getTime() / 60_000) * 60_000) / 60_000
}

/** UTC clock of a wall time in the zone, using the offset in force now. */
export function utcClock(
  zone: string,
  hour: number,
  minute: number,
  now: Date,
): string {
  const total =
    (((hour * 60 + minute - offsetMinutes(zone, now)) % 1440) + 1440) % 1440
  return formatClock(Math.floor(total / 60), total % 60)
}

/** A wall clock in the reader's own format, such as 2:00 AM. */
export function localClock(hour: number, minute: number): string {
  return new Intl.DateTimeFormat(undefined, {
    timeZone: 'UTC',
    hour: 'numeric',
    minute: '2-digit',
  }).format(new Date(Date.UTC(2000, 0, 1, hour, minute)))
}

// ref: 47d99d5e9e66
