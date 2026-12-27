import type {
  UpgradePolicy,
  UpgradeScheduleStatus,
} from '@/queries/upgradeSchedule'

const DAY_MS = 86_400_000

// The server words verdicts as "held: why"; the UI adds its own framing.
export function holdReason(decision: string): string {
  return decision.replace(/^(\s*held:\s*)+/i, '')
}

export type InstallPlan =
  | { kind: 'at'; at: Date }
  | { kind: 'ageWait'; at: Date; days: number; windowed: boolean }
  | { kind: 'window'; at: Date }
  | { kind: 'off' }
  | { kind: 'paused' }
  | { kind: 'held'; reason: string }

/** installPlan says when the newer release installs, from real API fields only. */
export function installPlan({
  policy,
  schedule,
  tag,
  publishedAt,
  now,
}: {
  policy: UpgradePolicy | null | undefined
  schedule: UpgradeScheduleStatus | undefined
  tag: string
  publishedAt: string | undefined
  now: number
}): InstallPlan | null {
  const active = schedule?.active
  if (active?.state === 'pending') {
    return { kind: 'at', at: new Date(active.run_at) }
  }
  if (active?.state === 'blocked' && active.last_reason) {
    return { kind: 'held', reason: holdReason(active.last_reason) }
  }
  if (!policy) return null
  if (policy.mode === 'off') return { kind: 'off' }
  if (policy.paused || policy.effective === 'paused') return { kind: 'paused' }

  const decision =
    policy.decision_tag === tag ? (policy.decision ?? '').trim() : ''
  const windows = policy.next_windows?.length
    ? policy.next_windows
    : policy.next_window
      ? [policy.next_window]
      : []
  const days = policy.min_release_age_days
  const published = publishedAt ? Date.parse(publishedAt) : Number.NaN
  const ready = published + days * DAY_MS
  const ageHold =
    days > 0 &&
    ready > now &&
    (decision === '' || /minimum release age/i.test(decision))
  if (ageHold) {
    const next = windows.find((w) => Date.parse(w.end) > ready)
    const at = next ? Math.max(Date.parse(next.start), ready) : ready
    return { kind: 'ageWait', at: new Date(at), days, windowed: !!next }
  }
  if (decision !== '' && !/^scheduled/i.test(decision)) {
    return { kind: 'held', reason: holdReason(decision) }
  }
  const start = windows[0]?.start
  return start ? { kind: 'window', at: new Date(start) } : null
}

export function relativeTo(at: Date, now: number, locale: string): string {
  const fmt = new Intl.RelativeTimeFormat(locale, { numeric: 'auto' })
  const mins = Math.round((at.getTime() - now) / 60_000)
  if (Math.abs(mins) < 60) return fmt.format(mins, 'minute')
  const hours = Math.round(mins / 60)
  if (Math.abs(hours) < 48) return fmt.format(hours, 'hour')
  return fmt.format(Math.round(hours / 24), 'day')
}

// Named days are worked out in the server's zone, so "today" is the server's today.
function dayNumber(d: Date, timeZone: string | undefined): number {
  const parts = new Intl.DateTimeFormat('en-US', {
    timeZone,
    year: 'numeric',
    month: 'numeric',
    day: 'numeric',
  }).formatToParts(d)
  const n = (type: string) =>
    Number(parts.find((p) => p.type === type)?.value ?? 0)
  return Date.UTC(n('year'), n('month') - 1, n('day')) / DAY_MS
}

function safeZone(timeZone: string): string | undefined {
  try {
    new Intl.DateTimeFormat('en-US', { timeZone })
    return timeZone
  } catch {
    return undefined
  }
}

/** formatWhen reads like "today 2:00 AM CST", always naming the time zone. */
export function formatWhen(
  at: Date,
  zone: string,
  now: number,
  locale: string,
): string {
  const timeZone = safeZone(zone)
  const diff = dayNumber(at, timeZone) - dayNumber(new Date(now), timeZone)
  const day =
    diff === 0 || diff === 1
      ? new Intl.RelativeTimeFormat(locale, { numeric: 'auto' }).format(
          diff,
          'day',
        )
      : new Intl.DateTimeFormat(locale, {
          timeZone,
          weekday: 'short',
          month: 'short',
          day: 'numeric',
        }).format(at)
  const time = new Intl.DateTimeFormat(locale, {
    timeZone,
    hour: 'numeric',
    minute: '2-digit',
    timeZoneName: 'short',
  }).format(at)
  return `${day} ${time}`
}

/** viewerWhen is the same instant on the viewer's clock, or null when both clocks agree. */
export function viewerWhen(
  at: Date,
  serverZone: string,
  viewerZone: string,
  locale: string,
): string | null {
  const wall = (zone: string) =>
    new Intl.DateTimeFormat(locale, {
      timeZone: safeZone(zone),
      weekday: 'short',
      hour: 'numeric',
      minute: '2-digit',
    }).format(at)
  const mine = wall(viewerZone)
  return mine === wall(serverZone) ? null : mine
}

// ref: 611d95a06acb
