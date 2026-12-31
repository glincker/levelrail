// Port of cmd/levelrail-cli/schedule_words.go. Keep the two and their test tables the same.

export type ScheduleWords =
  | { type: 'passthrough' }
  | { type: 'cron'; cron: string }
  | { type: 'unreadable' }
  | { type: 'monthDay' }
  | { type: 'interval'; nearest: string[] }

const EVERY = /^every (?:(\d+) )?(minute|hour)s?$/
const MONTHLY = /^monthly on the (\d{1,2})(?:st|nd|rd|th)? at (.+)$/
const CLOCK = /^(\d{1,2})(?::(\d{2}))? ?(am|pm)?$/
const DAYS = [
  'sunday',
  'monday',
  'tuesday',
  'wednesday',
  'thursday',
  'friday',
  'saturday',
]
// Only steps that divide the hour or the day evenly.
const MINUTE_STEPS = [1, 2, 3, 4, 5, 6, 10, 12, 15, 20, 30, 60]
const HOUR_STEPS = [1, 2, 3, 4, 6, 8, 12, 24]

function weekdays(text: string): string | null {
  if (text === 'weekdays') return '1-5'
  if (text === 'weekends') return '0,6'
  const nums: number[] = []
  for (const part of text.replace(/^every /, '').split(',')) {
    const n = DAYS.findIndex(
      (d) => part === d || part === `${d}s` || part === d.slice(0, 3),
    )
    if (n < 0) return null
    nums.push(n)
  }
  return [...new Set(nums)].sort((a, b) => a - b).join(',')
}

function clock(text: string): { hour: number; minute: number } | null {
  const m = CLOCK.exec(text)
  if (!m) return null
  let hour = Number(m[1])
  const minute = Number(m[2] ?? '0')
  if (m[3]) {
    if (hour < 1 || hour > 12) return null
    hour %= 12
    if (m[3] === 'pm') hour += 12
  }
  return hour <= 23 && minute <= 59 ? { hour, minute } : null
}

function interval(n: number, unit: string): ScheduleWords {
  const valid = unit === 'hour' ? HOUR_STEPS : MINUTE_STEPS
  if (!valid.includes(n)) {
    const at = valid.findIndex((v) => v > n)
    const i = at < 0 ? valid.length : at
    const nearest = [valid[i - 1], valid[i]]
      .filter((v): v is number => v !== undefined)
      .map((v) => `every ${v} ${unit}s`)
    return { type: 'interval', nearest }
  }
  let cron: string
  if (unit === 'minute') {
    cron = n === 1 ? '* * * * *' : n === 60 ? '0 * * * *' : `*/${n} * * * *`
  } else {
    cron = n === 1 ? '0 * * * *' : n === 24 ? '0 0 * * *' : `0 */${n} * * *`
  }
  return { type: 'cron', cron }
}

export function scheduleToCron(input: string): ScheduleWords {
  const text = input
    .toLowerCase()
    .split(/\s+/)
    .filter(Boolean)
    .join(' ')
    .replaceAll(', ', ',')
  const fields = text.split(' ')
  if (text === '' || /^[@*?0-9]/.test(text)) return { type: 'passthrough' }
  if (
    fields.length === 1 &&
    !['hourly', 'daily', 'weekly', 'monthly'].includes(text) &&
    weekdays(text) === null
  )
    return { type: 'passthrough' }
  if (text === 'hourly') return { type: 'cron', cron: '0 * * * *' }
  const every = EVERY.exec(text)
  if (every) return interval(Number(every[1] ?? '1'), every[2] ?? 'minute')
  const monthly = MONTHLY.exec(text)
  if (monthly) {
    const day = Number(monthly[1])
    if (day < 1 || day > 28) return { type: 'monthDay' }
    const at = clock(monthly[2] ?? '')
    return at
      ? { type: 'cron', cron: `${at.minute} ${at.hour} ${day} * *` }
      : { type: 'unreadable' }
  }
  const cut = text.indexOf(' at ')
  if (cut < 0) return { type: 'unreadable' }
  const days = text.slice(0, cut)
  const dow = days === 'daily' || days === 'every day' ? '*' : weekdays(days)
  const at = clock(text.slice(cut + 4))
  return dow !== null && at
    ? { type: 'cron', cron: `${at.minute} ${at.hour} * * ${dow}` }
    : { type: 'unreadable' }
}

// ref: 836288603d51
