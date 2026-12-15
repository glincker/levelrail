export type BucketStep = 'hour' | 'day'

export interface TimeBucket {
  ts: number
  [key: string]: number
}

const HOUR_MS = 3_600_000
export const STEP_MS: Record<BucketStep, number> = {
  hour: HOUR_MS,
  day: 24 * HOUR_MS,
}

// Longest axis we label; more ticks than this crowd phone widths.
const MAX_X_TICKS = 8

export function bucketStart(ms: number, step: BucketStep): number {
  const size = STEP_MS[step]
  return Math.floor(ms / size) * size
}

// One bucket per step across the range, missing ones zero filled.
export function zeroFill<T extends { t: string }>(
  points: T[],
  keys: readonly (keyof T & string)[],
  range: { since: string; until: string },
  step: BucketStep,
): TimeBucket[] {
  const size = STEP_MS[step]
  const from = bucketStart(Date.parse(range.since), step)
  const to = bucketStart(Date.parse(range.until), step)
  if (!Number.isFinite(from) || !Number.isFinite(to) || to < from) return []
  const byTs = new Map<number, T>()
  for (const p of points) {
    const ms = Date.parse(p.t)
    if (Number.isFinite(ms)) byTs.set(bucketStart(ms, step), p)
  }
  const out: TimeBucket[] = []
  for (let ts = from; ts <= to; ts += size) {
    const src = byTs.get(ts)
    const row: TimeBucket = { ts }
    for (const k of keys) row[k] = src ? Number(src[k]) || 0 : 0
    out.push(row)
  }
  return out
}

// Evenly spaced bucket starts, at most MAX_X_TICKS, always including the first.
export function xTicks(buckets: TimeBucket[], max = MAX_X_TICKS): number[] {
  if (buckets.length === 0) return []
  const every = Math.max(1, Math.ceil(buckets.length / max))
  return buckets.filter((_, i) => i % every === 0).map((b) => b.ts)
}

// Integer-only y ticks from 0 to a rounded-up max.
export function integerTicks(maxValue: number, target = 4): number[] {
  const max = Math.max(1, Math.ceil(maxValue))
  if (max <= target) return Array.from({ length: max + 1 }, (_, i) => i)
  const raw = max / target
  const pow = 10 ** Math.floor(Math.log10(raw))
  const step = [1, 2, 5, 10].map((m) => m * pow).find((s) => s >= raw) ?? raw
  const top = Math.ceil(max / step) * step
  const ticks: number[] = []
  for (let v = 0; v <= top; v += step) ticks.push(v)
  return ticks
}

export function allZero(
  buckets: TimeBucket[],
  keys: readonly string[],
): boolean {
  return buckets.every((b) => keys.every((k) => !b[k]))
}
