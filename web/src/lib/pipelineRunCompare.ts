import type { PipelineJob, PipelineStatus } from '../types/pipelines'

export type JobChange =
  'newFailure' | 'slower' | 'fixed' | 'added' | 'removed' | 'same'

export interface JobComparison {
  key: string
  base?: PipelineJob
  next?: PipelineJob
  baseSeconds?: number
  nextSeconds?: number
  change: JobChange
  failedStep?: string
}

export interface SlowerThreshold {
  percent: number
  seconds: number
}

const ORDER: JobChange[] = [
  'newFailure',
  'slower',
  'fixed',
  'added',
  'removed',
  'same',
]

export function jobSeconds(job?: PipelineJob): number | undefined {
  if (!job?.started_at || !job.finished_at) return undefined
  const ms = Date.parse(job.finished_at) - Date.parse(job.started_at)
  return Math.max(0, Math.round(ms / 1000))
}

function failed(status?: PipelineStatus): boolean {
  return status === 'failed'
}

function changeOf(
  c: Omit<JobComparison, 'change'>,
  t: SlowerThreshold,
): JobChange {
  if (failed(c.next?.status) && !failed(c.base?.status)) return 'newFailure'
  if (!c.base) return 'added'
  if (!c.next) return 'removed'
  if (failed(c.base.status) && c.next.status === 'succeeded') return 'fixed'
  if (c.baseSeconds !== undefined && c.nextSeconds !== undefined) {
    const delta = c.nextSeconds - c.baseSeconds
    if (delta >= t.seconds && delta * 100 >= c.baseSeconds * t.percent) {
      return 'slower'
    }
  }
  return 'same'
}

// Jobs match by key, so each matrix leg is compared with its own past.
export function compareJobs(
  base: PipelineJob[],
  next: PipelineJob[],
  threshold: SlowerThreshold,
): JobComparison[] {
  const before = new Map(base.map((j) => [j.key, j]))
  const after = new Map(next.map((j) => [j.key, j]))
  const keys = [...new Set([...after.keys(), ...before.keys()])]
  const rows = keys.map((key) => {
    const b = before.get(key)
    const n = after.get(key)
    const row = {
      key,
      base: b,
      next: n,
      baseSeconds: jobSeconds(b),
      nextSeconds: jobSeconds(n),
      failedStep: n?.steps.find((s) => s.status === 'failed')?.name,
    }
    return { ...row, change: changeOf(row, threshold) }
  })
  const delta = (r: JobComparison) =>
    (r.nextSeconds ?? 0) - (r.baseSeconds ?? 0)
  return rows.sort(
    (a, b) =>
      ORDER.indexOf(a.change) - ORDER.indexOf(b.change) || delta(b) - delta(a),
  )
}
