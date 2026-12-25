import { getUserTimezone } from '@/lib/userPreferences'
import type { ScheduleEntry, ScheduleOverview } from '@/queries/schedules'

export const CLASH_MINUTES = Number(
  import.meta.env.VITE_SCHEDULE_CLASH_MINUTES ?? 15,
)

export const DAY_MINUTES = 24 * 60

export interface Run {
  id: number
  entry: ScheduleEntry
  start: number
  end: number
  clashes: ScheduleEntry[]
}

export interface DayRun {
  run: Run
  from: number
  to: number
}

export interface Moment {
  day: string
  minute: number
}

/** Calendar day (yyyy-mm-dd) and minute of that day in the viewer's zone. */
export function momentOf(ms: number): Moment {
  const tz = getUserTimezone()
  const options: Intl.DateTimeFormatOptions = {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
  }
  let format: Intl.DateTimeFormat
  try {
    format = new Intl.DateTimeFormat('en-US', {
      ...options,
      ...(tz === '' ? {} : { timeZone: tz }),
    })
  } catch {
    format = new Intl.DateTimeFormat('en-US', options)
  }
  const part = Object.fromEntries(
    format.formatToParts(ms).map((p) => [p.type, p.value]),
  )
  return {
    day: `${part.year}-${part.month}-${part.day}`,
    minute: Number(part.hour) * 60 + Number(part.minute),
  }
}

function sameResource(a: ScheduleEntry, b: ScheduleEntry): boolean {
  const typed = (t: string) => t === 'app' || t === 'database'
  return !(
    typed(a.resource_type) &&
    typed(b.resource_type) &&
    a.resource_type !== b.resource_type
  )
}

// A maintenance window with no target covers the whole instance.
function touches(a: ScheduleEntry, b: ScheduleEntry): boolean {
  const global = (e: ScheduleEntry) =>
    e.kind === 'maintenance' && e.targets.length === 0
  if (global(a) || global(b)) return true
  return sameResource(a, b) && a.targets.some((t) => b.targets.includes(t))
}

// A schedule repeating itself is not a clash.
function sameSchedule(a: ScheduleEntry, b: ScheduleEntry): boolean {
  return (
    a.kind === b.kind &&
    a.label === b.label &&
    a.targets.join(',') === b.targets.join(',')
  )
}

/** Detail route for a target, or null for kinds that have no page. */
export function targetRoute(resourceType: string) {
  if (resourceType === 'app') return '/apps/$name' as const
  if (resourceType === 'database') return '/databases/$name' as const
  return null
}

const APP_EDIT_ROUTE = {
  task: '/apps/$name/scheduled-tasks',
  restart: '/apps/$name/deploy-settings',
  deploy: '/apps/$name/deploy-settings',
  sleep: '/apps/$name/sleep',
  wake: '/apps/$name/sleep',
  backup: '/apps/$name/volumes',
} as const

/** The page where this schedule is changed, or null when there is no single one. */
export function editRoute(entry: ScheduleEntry) {
  if (entry.targets.length !== 1) return null
  if (entry.resource_type === 'database' && entry.kind === 'backup') {
    return '/databases/$name/overview' as const
  }
  if (entry.kind === 'sql') return '/databases/$name/console' as const
  if (entry.resource_type !== 'app') return null
  if (entry.kind === 'maintenance' || entry.kind === 'pipeline') return null
  return APP_EDIT_ROUTE[entry.kind]
}

/** Runs sorted by start, each with the other runs that overlap it on a shared target. */
export function findRuns(
  items: ScheduleEntry[],
  clashMinutes = CLASH_MINUTES,
): Run[] {
  const runs = items
    .map((entry, id): Run => {
      const start = Date.parse(entry.at)
      const window = start + clashMinutes * 60_000
      const openEnded = entry.kind === 'maintenance' && !entry.ends_at
      const end = openEnded
        ? Number.POSITIVE_INFINITY
        : Math.max(window, entry.ends_at ? Date.parse(entry.ends_at) : window)
      return { id, entry, start, end, clashes: [] }
    })
    .sort((a, b) => a.start - b.start)
  runs.forEach((a, i) => {
    for (let j = i + 1; j < runs.length; j++) {
      const b = runs[j]
      if (!b || b.start >= a.end) break
      if (sameSchedule(a.entry, b.entry) || !touches(a.entry, b.entry)) continue
      a.clashes.push(b.entry)
      b.clashes.push(a.entry)
    }
  })
  return runs
}

/** The calendar days the overview covers, in order. */
export function overviewDays(data: ScheduleOverview): string[] {
  const from = Date.parse(data.from)
  const days = new Set<string>()
  for (let i = 0; i <= data.days; i++) {
    days.add(momentOf(from + i * DAY_MINUTES * 60_000).day)
  }
  return [...days]
}

/** Runs visible on a day, clipped to that day's 24 hours. */
export function runsOnDay(runs: Run[], day: string): DayRun[] {
  const out: DayRun[] = []
  for (const run of runs) {
    const start = momentOf(run.start)
    const endsAt = run.entry.ends_at
    const openEnded = run.end === Number.POSITIVE_INFINITY
    const last = endsAt ? momentOf(Date.parse(endsAt) - 1) : start
    if (day < start.day || (!openEnded && day > last.day)) continue
    const from = day === start.day ? start.minute : 0
    let to = from
    if (openEnded || (endsAt && day < last.day)) to = DAY_MINUTES
    else if (endsAt) to = last.minute + 1
    out.push({ run, from, to })
  }
  return out
}

export function clockLabel(minute: number): string {
  const h = String(Math.floor(minute / 60)).padStart(2, '0')
  return `${h}:${String(minute % 60).padStart(2, '0')}`
}

// ref: db04f138ae5c
