import { getActiveLocale } from './activeLocale'
import { formatSize } from './format'
import { getUserTimezone } from './userPreferences'

type DateInput = string | number | Date | null | undefined

function zoneOptions(): Intl.DateTimeFormatOptions {
  const tz = getUserTimezone()
  return tz === '' ? {} : { timeZone: tz }
}

function toDate(value: DateInput): Date | null {
  if (value === null || value === undefined || value === '') return null
  const d = value instanceof Date ? value : new Date(value)
  return Number.isNaN(d.getTime()) ? null : d
}

// Falls back to the browser default if the stored zone or locale is rejected by Intl.
function render(
  value: DateInput,
  opts: Intl.DateTimeFormatOptions,
  fallback: string,
): string {
  const d = toDate(value)
  if (!d) return fallback
  try {
    return new Intl.DateTimeFormat(getActiveLocale(), {
      ...opts,
      ...zoneOptions(),
    }).format(d)
  } catch {
    return new Intl.DateTimeFormat(undefined, opts).format(d)
  }
}

export function formatDateTime(
  value: DateInput,
  opts: Intl.DateTimeFormatOptions = {
    dateStyle: 'medium',
    timeStyle: 'medium',
  },
  fallback = '',
): string {
  return render(value, opts, fallback)
}

export function formatDate(
  value: DateInput,
  opts: Intl.DateTimeFormatOptions = { dateStyle: 'medium' },
  fallback = '',
): string {
  return render(value, opts, fallback)
}

export function formatTime(
  value: DateInput,
  opts: Intl.DateTimeFormatOptions = { timeStyle: 'medium' },
  fallback = '',
): string {
  return render(value, opts, fallback)
}

// For calendar days built in browser time: the chosen language, without shifting into the chosen zone.
export function formatCalendarDate(
  value: DateInput,
  opts: Intl.DateTimeFormatOptions = { dateStyle: 'medium' },
): string {
  const d = toDate(value)
  if (!d) return ''
  try {
    return new Intl.DateTimeFormat(getActiveLocale(), opts).format(d)
  } catch {
    return new Intl.DateTimeFormat(undefined, opts).format(d)
  }
}

export function formatNumber(
  value: number,
  opts?: Intl.NumberFormatOptions,
): string {
  try {
    return new Intl.NumberFormat(getActiveLocale(), opts).format(value)
  } catch {
    return new Intl.NumberFormat(undefined, opts).format(value)
  }
}

// Byte sizes are unit-suffixed (KiB, MiB), so they reuse the shared formatter.
export const formatBytes = formatSize

// ref: 8cd96f2e2a3b
