import { getActiveLocale } from './activeLocale'
import { formatUserDateTime } from './userPreferences'

// Human-readable formatting for values the backend expresses in raw
// machine units: internal/store.ServiceResources (bytes, nano-CPUs) and
// internal/store.ServiceProbe (nanosecond time.Duration, marshaled as a
// plain number since time.Duration has no custom MarshalJSON). Per that
// package's own doc comment, translating "512Mi"/"0.5 cores" style units
// happens in the deploy pipeline on the way in; translating raw units
// back to something readable on the way out is this display layer's job.

export function formatBytes(bytes?: number | null): string {
  if (!bytes || bytes <= 0) {
    return 'not set'
  }
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB']
  let value = bytes
  let unitIndex = 0
  while (value >= 1024 && unitIndex < units.length - 1) {
    value /= 1024
    unitIndex += 1
  }
  const decimals = unitIndex > 0 && value < 10 ? 1 : 0
  return `${value.toFixed(decimals)} ${units[unitIndex]}`
}

// formatSize is formatBytes for measured values, where zero is a real
// reading ("0 B") rather than "not set".
export function formatSize(bytes: number): string {
  return bytes <= 0 ? '0 B' : formatBytes(bytes)
}

export function formatCores(cores: number): string {
  if (cores <= 0) return '0'
  return cores < 10 ? cores.toFixed(2).replace(/\.?0+$/, '') : cores.toFixed(1)
}

export function formatNanoCpus(nanoCpus?: number | null): string {
  if (!nanoCpus || nanoCpus <= 0) {
    return 'not set'
  }
  const cores = nanoCpus / 1_000_000_000
  return `${cores.toFixed(2)} cores`
}

// formatDate renders an RFC3339 timestamp (as every attempt-history
// record in this app carries: BackupHistoryRecord.started_at,
// RestoreHistoryRecord.started_at, BackupVerificationRecord.started_at,
// and each type's own optional finished_at) in the viewer's local time,
// falling back to a placeholder for a field that hasn't been filled in
// yet (e.g. finished_at on a still-running attempt).
export function formatDate(iso: string | undefined, fallback: string): string {
  return formatUserDateTime(iso, fallback)
}

const AGE_UNITS: Array<[Intl.RelativeTimeFormatUnit, number]> = [
  ['year', 31_536_000],
  ['month', 2_592_000],
  ['day', 86_400],
  ['hour', 3_600],
  ['minute', 60],
]

// formatAge renders an RFC3339 timestamp as a relative "Set N days ago"
// style string for a secret/env var's last-set time
// (SecretKeyState.updatedAt, SharedEnvVar.updatedAt). Falls back to a
// placeholder for an unset/unparseable timestamp, the same "absence is
// not an error" shape formatDate's own fallback param already has.
export function formatAge(
  iso: string | undefined,
  fallback = 'unknown',
): string {
  if (!iso) return fallback
  const then = new Date(iso).getTime()
  if (Number.isNaN(then)) return fallback

  const seconds = Math.floor((Date.now() - then) / 1000)
  // Same wording and language as formatRelativeTime; floored so an age never rounds up.
  const [unit, size] = AGE_UNITS.find(([, min]) => seconds >= min) ?? []
  const rtf = new Intl.RelativeTimeFormat(getActiveLocale(), {
    numeric: 'always',
  })
  if (unit && size) return rtf.format(-Math.floor(seconds / size), unit)
  return getActiveLocale().startsWith('en')
    ? 'just now'
    : new Intl.RelativeTimeFormat(getActiveLocale(), {
        numeric: 'auto',
      }).format(0, 'second')
}

// ageInDays converts an RFC3339 timestamp to a whole number of days
// elapsed since, for a numeric "N days" display rather than formatAge's
// prose. Returns null for an unset/unparseable timestamp.
export function ageInDays(iso: string | undefined): number | null {
  if (!iso) return null
  const then = new Date(iso).getTime()
  if (Number.isNaN(then)) return null
  return Math.floor((Date.now() - then) / (1000 * 60 * 60 * 24))
}

export function formatDurationNs(nanoseconds?: number | null): string {
  if (!nanoseconds || nanoseconds <= 0) {
    return 'not set'
  }
  const seconds = nanoseconds / 1_000_000_000
  if (seconds < 1) {
    return `${Math.round(nanoseconds / 1_000_000)} ms`
  }
  if (seconds < 60) {
    return `${seconds.toFixed(seconds < 10 ? 1 : 0)} s`
  }
  const minutes = seconds / 60
  return `${minutes.toFixed(1)} min`
}

// Milliseconds as "850 ms" or "1.5 s"; with minutes, a minute or more reads "2 m 5 s".
export function formatShortMs(
  ms: number,
  { minutes = false }: { minutes?: boolean } = {},
): string {
  if (ms < 1000) return `${Math.round(ms)} ms`
  const s = ms / 1000
  if (!minutes || s < 60) return `${s.toFixed(1)} s`
  return `${Math.floor(s / 60)} m ${Math.round(s % 60)} s`
}

// compact "5m" or "2h", pair "2m 5s", floor "3d" (whole units), spaced "5 min" or "1.5 h".
export type ShortSecondsStyle = 'compact' | 'pair' | 'floor' | 'spaced'

export function formatShortSeconds(
  seconds: number,
  style: ShortSecondsStyle,
): string {
  if (style === 'compact') {
    if (seconds < 90) return `${Math.max(seconds, 0)}s`
    const minutes = Math.round(seconds / 60)
    if (minutes < 120) return `${minutes}m`
    return `${Math.round(minutes / 60)}h`
  }
  if (style === 'pair') {
    if (seconds < 60) return `${seconds}s`
    const m = Math.floor(seconds / 60)
    const s = seconds % 60
    return s === 0 ? `${m}m` : `${m}m ${s}s`
  }
  if (style === 'floor') {
    if (seconds >= 86_400) return `${Math.floor(seconds / 86_400)}d`
    if (seconds >= 3_600) return `${Math.floor(seconds / 3_600)}h`
    return `${Math.max(0, Math.floor(seconds / 60))}m`
  }
  if (seconds < 90) return `${seconds} s`
  if (seconds < 5400) return `${Math.round(seconds / 60)} min`
  return `${(seconds / 3600).toFixed(1)} h`
}

// A number grouped the way the app language writes it.
export function formatCount(
  value: number,
  opts?: Intl.NumberFormatOptions,
  locale: string = getActiveLocale(),
): string {
  return new Intl.NumberFormat(locale, opts).format(value)
}
