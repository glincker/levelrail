import type { AppVisitors } from '../queries/appVisitors'

export const STATUS_CLASSES = ['2xx', '3xx', '4xx', '5xx'] as const
export type StatusClass = (typeof STATUS_CLASSES)[number]

export const STATUS_TEXT_TONE: Record<StatusClass, string> = {
  '2xx': 'text-tone-success',
  '3xx': 'text-muted-foreground',
  '4xx': 'text-tone-warning',
  '5xx': 'text-tone-danger',
}

export function statusTotal(status: AppVisitors['status']): number {
  return STATUS_CLASSES.reduce((s, c) => s + (status[c] ?? 0), 0)
}

export function statusPercent(
  status: AppVisitors['status'],
  c: StatusClass,
): number {
  const total = statusTotal(status)
  return total > 0 ? Math.round(((status[c] ?? 0) / total) * 100) : 0
}

// True when the stored history starts after the requested window opens.
export function isPartialData(data: AppVisitors): boolean {
  return (
    data.oldest_record !== undefined &&
    Date.parse(data.oldest_record) > Date.parse(data.since)
  )
}

export const OTHER_TRAFFIC_KEYS = [
  'bots',
  'monitors',
  'api',
  'assets',
  'errors',
] as const
export type OtherTrafficKey = (typeof OTHER_TRAFFIC_KEYS)[number]

// Servers that predate the split send no other_traffic; the row is then hidden.
export function otherTrafficCounts(
  data: AppVisitors,
): Array<{ key: OtherTrafficKey; count: number }> {
  const o = data.other_traffic
  if (!o) return []
  return OTHER_TRAFFIC_KEYS.map((key) => ({ key, count: o[key] ?? 0 }))
}

export type TrendMode = 'humans' | 'all'

// Humans-only page loads when the server sends them, else all requests.
export function trendValues(data: AppVisitors, mode: TrendMode): number[] {
  const humans =
    mode === 'humans' && data.series.some((b) => b.pages !== undefined)
  return data.series.map((b) => (humans ? (b.pages ?? 0) : b.requests))
}
