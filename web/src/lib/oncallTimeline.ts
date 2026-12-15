import type { OnCallSchedule } from '../queries/oncall'

const HOUR_MS = 3_600_000
const DAY_MS = 86_400_000

interface LocalParts {
  y: number
  m: number
  d: number
  minutes: number
}

function localParts(t: number, timeZone: string): LocalParts {
  const parts = new Intl.DateTimeFormat('en-CA', {
    timeZone,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
  }).formatToParts(new Date(t))
  const get = (type: string) =>
    Number(parts.find((p) => p.type === type)?.value ?? 0)
  return {
    y: get('year'),
    m: get('month'),
    d: get('day'),
    minutes: get('hour') * 60 + get('minute'),
  }
}

function parseDay(iso: string): number {
  const [y, m, d] = iso.split('-').map(Number)
  return Date.UTC(y ?? 1970, (m ?? 1) - 1, d ?? 1)
}

// Mirrors Schedule.slot in internal/oncall/rotation.go so the strip matches the server.
export function memberIndexAt(s: OnCallSchedule, t: number): number {
  const n = s.members.length
  if (n === 0) return -1
  const [hh, mm] = s.handoff_time.split(':').map(Number)
  const lp = localParts(t, s.timezone)
  let day = Date.UTC(lp.y, lp.m - 1, lp.d)
  if (lp.minutes < (hh ?? 0) * 60 + (mm ?? 0)) day -= DAY_MS
  let start = parseDay(s.start_date)
  let period = 1
  if (s.handoff === 'weekly') {
    period = 7
    while (new Date(day).getUTCDay() !== s.handoff_weekday) day -= DAY_MS
    while (new Date(start).getUTCDay() !== s.handoff_weekday) start += DAY_MS
  }
  const days = Math.round((day - start) / DAY_MS)
  return ((Math.floor(days / period) % n) + n) % n
}

export function whoAt(
  s: OnCallSchedule,
  t: number,
): { userId: string; override: boolean } | null {
  const idx = memberIndexAt(s, t)
  if (idx < 0) return null
  let best: OnCallSchedule['overrides'][number] | null = null
  for (const o of s.overrides) {
    const a = Date.parse(o.starts_at)
    const b = Date.parse(o.ends_at)
    if (t < a || t >= b) continue
    if (best === null || a > Date.parse(best.starts_at)) best = o
  }
  if (best) return { userId: best.user_id, override: true }
  return { userId: s.members[idx]?.user_id ?? '', override: false }
}

// One entry per hour so the strip can render fixed grid cells without inline styles.
export function hourlyCoverage(
  s: OnCallSchedule,
  from: number,
  hours: number,
): ({ userId: string; override: boolean } | null)[] {
  return Array.from({ length: hours }, (_, i) => whoAt(s, from + i * HOUR_MS))
}

// ref: c2dc7f3861c9
