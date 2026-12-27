import { parseCron } from './cronNext'

export interface CronWords {
  key:
    | 'everyMinute'
    | 'everyMinutes'
    | 'hourly'
    | 'everyHours'
    | 'daily'
    | 'weekly'
    | 'monthly'
  values: Record<string, string>
}

const MACRO_FIELDS: Record<string, string> = {
  '@hourly': '0 * * * *',
  '@daily': '0 0 * * *',
  '@midnight': '0 0 * * *',
  '@weekly': '0 0 * * 0',
  '@monthly': '0 0 1 * *',
}

const NUM = /^\d{1,2}$/
const STEP = /^\*\/(\d{1,2})$/

function weekdayName(day: number, locale: string): string {
  // 2023-01-01 was a Sunday, which is day 0 in cron.
  return new Intl.DateTimeFormat(locale, {
    weekday: 'long',
    timeZone: 'UTC',
  }).format(new Date(Date.UTC(2023, 0, 1 + (day % 7))))
}

// A step only reads as "every N" when it divides the cycle evenly.
function evenStep(field: string, cycle: number): string | null {
  const n = Number(STEP.exec(field)?.[1] ?? 0)
  return n > 1 && cycle % n === 0 ? String(n) : null
}

// cronWords names only the simple shapes; null means the next runs have to
// speak for themselves, which is better than a misleading sentence.
export function cronWords(cron: string, locale: string): CronWords | null {
  if (!parseCron(cron)) return null
  const trimmed = cron.trim()
  const full = MACRO_FIELDS[trimmed.toLowerCase()] ?? trimmed
  const [min = '', hour = '', dom = '', month = '', dow = ''] =
    full.split(/\s+/)
  if (month !== '*') return null

  if (dom === '*' && dow === '*') {
    if (hour === '*') {
      if (min === '*') return { key: 'everyMinute', values: {} }
      const n = evenStep(min, 60)
      if (n) return { key: 'everyMinutes', values: { n } }
      if (NUM.test(min)) {
        return { key: 'hourly', values: { minute: min.padStart(2, '0') } }
      }
      return null
    }
    const n = evenStep(hour, 24)
    if (n && NUM.test(min)) {
      return {
        key: 'everyHours',
        values: { n, minute: min.padStart(2, '0') },
      }
    }
  }

  if (!NUM.test(min) || !NUM.test(hour)) return null
  const time = `${hour.padStart(2, '0')}:${min.padStart(2, '0')}`
  if (dom === '*') {
    if (dow === '*') return { key: 'daily', values: { time } }
    if (NUM.test(dow)) {
      return {
        key: 'weekly',
        values: { time, day: weekdayName(Number(dow), locale) },
      }
    }
    return null
  }
  if (dow === '*' && NUM.test(dom)) {
    return { key: 'monthly', values: { time, day: dom } }
  }
  return null
}

// ref: e4cd81663797
