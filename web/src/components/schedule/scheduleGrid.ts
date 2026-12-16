import { parseCron, type CronSpec } from '../../lib/cronNext'

export const HOURS = 24
export const DAYS = 7
const WEEKS_SIMULATED = 2

export type WeekGrid = boolean[][]

function fires(spec: CronSpec, day: number, hour: number): boolean {
  return spec.dow.values.has(day) && spec.hour.values.has(hour)
}

/** weekGrid marks each weekday x hour cell where a sleep/wake cron pair leaves things asleep. */
export function weekGrid(sleepCron: string, wakeCron: string): WeekGrid {
  const sleep = sleepCron.trim() ? parseCron(sleepCron) : null
  const wake = wakeCron.trim() ? parseCron(wakeCron) : null
  const grid: WeekGrid = Array.from({ length: DAYS }, () =>
    Array.from({ length: HOURS }, () => false),
  )
  if (!sleep) return grid
  let asleep = false
  for (let i = 0; i < DAYS * HOURS * WEEKS_SIMULATED; i++) {
    const day = Math.floor(i / HOURS) % DAYS
    const hour = i % HOURS
    if (wake && fires(wake, day, hour)) asleep = false
    if (fires(sleep, day, hour)) asleep = true
    if (i >= DAYS * HOURS) (grid[day] as boolean[])[hour] = asleep
  }
  return grid
}

/** sleepingHours counts the asleep cells in a week, the "hours saved" figure. */
export function sleepingHours(grid: WeekGrid): number {
  return grid.reduce((n, row) => n + row.filter(Boolean).length, 0)
}

/** dayBar is the typical day (Monday) as a 24 cell bar for preset cards. */
export function dayBar(grid: WeekGrid): boolean[] {
  return grid[1] ?? []
}

// 2024-01-07 is a Sunday, so day index 0 maps to Sunday.
export function weekdayName(day: number, locale: string): string {
  return new Intl.DateTimeFormat(locale, {
    weekday: 'short',
    timeZone: 'UTC',
  }).format(new Date(Date.UTC(2024, 0, 7 + day)))
}

export interface CronHuman {
  kind: 'invalid' | 'daily' | 'days' | 'custom'
  time?: string
  days?: string
}

/** describeCron turns simple "m h * * dow" crons into a readable line; anything else is custom. */
export function describeCron(expr: string, locale: string): CronHuman {
  const spec = parseCron(expr)
  if (!spec) return { kind: 'invalid' }
  const simple =
    spec.minute.values.size === 1 &&
    spec.hour.values.size === 1 &&
    spec.dom.star &&
    spec.month.star
  if (!simple) return { kind: 'custom' }
  const [minute = 0] = [...spec.minute.values]
  const [hour = 0] = [...spec.hour.values]
  const time = new Intl.DateTimeFormat(locale, {
    hour: '2-digit',
    minute: '2-digit',
    timeZone: 'UTC',
  }).format(new Date(Date.UTC(2024, 0, 1, hour, minute)))
  if (spec.dow.star || spec.dow.values.size === DAYS) {
    return { kind: 'daily', time }
  }
  const days = [...spec.dow.values]
    .sort((a, b) => a - b)
    .map((d) => weekdayName(d, locale))
    .join(', ')
  return { kind: 'days', time, days }
}

// ref: b91b541a3b3d
