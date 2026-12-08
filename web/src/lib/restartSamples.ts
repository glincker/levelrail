import type { MetricPoint } from '../types/metrics'

// A rolled up point stands for several restart events.
const eventsIn = (p: MetricPoint) => Math.max(p.count || 0, 1)

export function restartTotal(points: MetricPoint[]): number {
  return points.reduce((total, p) => total + eventsIn(p), 0)
}

export function restartTimestamps(points: MetricPoint[]): string[] {
  return points.flatMap((p) =>
    Array.from({ length: eventsIn(p) }, () => p.timestamp),
  )
}

export function restartsPerBucket(
  points: MetricPoint[],
  bucketMs: number,
): { t: number; v: number }[] {
  const buckets = new Map<number, number>()
  for (const p of points) {
    const start = Math.floor(Date.parse(p.timestamp) / bucketMs) * bucketMs
    buckets.set(start, (buckets.get(start) ?? 0) + eventsIn(p))
  }
  return [...buckets].map(([t, v]) => ({ t, v }))
}

// ref: 22fa85543a14
