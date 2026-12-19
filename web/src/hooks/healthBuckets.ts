import type { ProbeSample } from '../queries/selfHeal'
import type { TimelineEntry } from '../queries/appTimeline'

export type HealthState = 'up' | 'degraded' | 'down' | 'deploying' | 'unknown'

export interface HealthBucket {
  start: number
  state: HealthState
}

const HOUR_MS = 3_600_000
const WINDOW_MS = 24 * HOUR_MS
const BUCKET_COUNT = 48
export const BUCKET_MINUTES = WINDOW_MS / BUCKET_COUNT / 60_000

export const HEALTH_STATES: HealthState[] = [
  'up',
  'degraded',
  'down',
  'deploying',
  'unknown',
]

export const HEALTH_STATE_CLASS: Record<HealthState, string> = {
  up: 'bg-tone-success-solid',
  degraded: 'bg-tone-warning-solid',
  down: 'bg-tone-danger-solid',
  deploying: 'bg-tone-info-solid',
  unknown: 'bg-muted-foreground/30',
}

// Probe history is a bounded ring, so buckets with no samples stay unknown.
export function buildBuckets(
  probes: ProbeSample[],
  deploys: TimelineEntry[],
  now: number,
): HealthBucket[] {
  const size = WINDOW_MS / BUCKET_COUNT
  const origin = now - WINDOW_MS
  const pass = new Array<number>(BUCKET_COUNT).fill(0)
  const fail = new Array<number>(BUCKET_COUNT).fill(0)
  const deploying = new Array<boolean>(BUCKET_COUNT).fill(false)
  const index = (at: number) => Math.floor((at - origin) / size)
  for (const p of probes) {
    const i = index(Date.parse(p.at))
    if (!(i >= 0 && i < BUCKET_COUNT)) continue
    if (p.outcome === 'pass') pass[i] = (pass[i] ?? 0) + 1
    else fail[i] = (fail[i] ?? 0) + 1
  }
  for (const d of deploys) {
    if (d.kind !== 'deploy') continue
    const i = index(Date.parse(d.at))
    if (i >= 0 && i < BUCKET_COUNT) deploying[i] = true
  }
  return pass.map((ok, i) => {
    let state: HealthState = 'unknown'
    const bad = fail[i] ?? 0
    if (bad > 0 && ok === 0) state = 'down'
    else if (bad > 0) state = 'degraded'
    else if (ok > 0) state = 'up'
    if (deploying[i] === true && state !== 'down') state = 'deploying'
    return { start: origin + i * size, state }
  })
}

export function summarize(buckets: HealthBucket[]) {
  const counts: Record<HealthState, number> = {
    up: 0,
    degraded: 0,
    down: 0,
    deploying: 0,
    unknown: 0,
  }
  let incidents = 0
  let prevBad = false
  for (const b of buckets) {
    counts[b.state] += 1
    const bad = b.state === 'down' || b.state === 'degraded'
    if (bad && !prevBad) incidents += 1
    prevBad = bad
  }
  const known = counts.up + counts.degraded + counts.down
  // Floor so a window with any failure never rounds up to 100 percent.
  const uptime = known === 0 ? null : Math.floor((counts.up / known) * 100)
  const downMinutes = counts.down * BUCKET_MINUTES
  return { counts, incidents, uptime, downMinutes }
}

export interface HealthRun {
  start: number
  state: HealthState
  span: number
}

// Adjacent equal buckets share one DOM node to keep the strip small.
export function mergeBuckets(buckets: HealthBucket[]): HealthRun[] {
  const runs: HealthRun[] = []
  for (const b of buckets) {
    const last = runs[runs.length - 1]
    if (last && last.state === b.state) last.span += 1
    else runs.push({ start: b.start, state: b.state, span: 1 })
  }
  return runs
}

// ref: 16c33122a80b
