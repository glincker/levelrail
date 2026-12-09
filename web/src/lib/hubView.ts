import type { Tone } from '@/components/kit/tone'
import type { HubRun, HubStage } from '../queries/hub'
import {
  cancelJobState,
  retryJobState,
  type ActionState,
} from './pipelineRunActions'

const DONE = new Set(['succeeded', 'done', 'ready', 'success'])
const RUNNING = new Set(['running', 'building', 'in_progress'])
const FAILED = new Set(['failed', 'error', 'rolled_back'])

export function statusTone(status: string): Tone {
  if (DONE.has(status)) return 'success'
  if (RUNNING.has(status)) return 'info'
  if (FAILED.has(status)) return 'danger'
  if (status === 'cancelled' || status === 'canceled') return 'neutral'
  return 'warning'
}

export function doneStages(stages: readonly HubStage[]): number {
  return stages.filter((s) => DONE.has(s.status)).length
}

export function isLive(status: string): boolean {
  return RUNNING.has(status)
}

/** First stage that reports a node, with the placement reason when the server gave one. */
export function runNode(run: HubRun): { id: string; why?: string } | null {
  for (const s of run.stages ?? []) {
    if (s.node?.id) return s.node
  }
  return null
}

const CANCELABLE = new Set([
  'queued',
  'pending',
  'running',
  'building',
  'in_progress',
  'held',
  'awaiting_approval',
  'waiting_approval',
])
const RETRYABLE = new Set(['failed', 'error', 'cancelled', 'canceled'])

export interface HubRunControls {
  cancel: boolean
  retry: boolean
}

/** Which whole-run actions a status allows; the server still has the last word. */
export function hubRunControls(status: string): HubRunControls {
  return { cancel: CANCELABLE.has(status), retry: RETRYABLE.has(status) }
}

export function runnerTone(status: string): Tone {
  if (status === 'ready') return 'success'
  if (status === 'busy') return 'info'
  if (status === 'offline') return 'danger'
  return 'warning'
}

export const HUB_KINDS = ['deploy', 'pipeline']

export type HubStatusBucket =
  'running' | 'succeeded' | 'failed' | 'cancelled' | 'other'

export const HUB_STATUS_BUCKETS: readonly HubStatusBucket[] = [
  'running',
  'succeeded',
  'failed',
  'cancelled',
  'other',
]

/** Folds the many deploy and pipeline statuses into the filter chips. */
export function statusBucket(status: string): HubStatusBucket {
  if (DONE.has(status)) return 'succeeded'
  if (RUNNING.has(status)) return 'running'
  if (FAILED.has(status)) return 'failed'
  if (status === 'cancelled' || status === 'canceled') return 'cancelled'
  return 'other'
}

export function statusCounts(
  runs: readonly HubRun[],
): Record<HubStatusBucket, number> {
  const out: Record<HubStatusBucket, number> = {
    running: 0,
    succeeded: 0,
    failed: 0,
    cancelled: 0,
    other: 0,
  }
  for (const r of runs) out[statusBucket(r.status)]++
  return out
}

export function filterByStatus(
  runs: readonly HubRun[],
  bucket: HubStatusBucket | '',
): HubRun[] {
  if (bucket === '') return [...runs]
  return runs.filter((r) => statusBucket(r.status) === bucket)
}

export interface HubJobActions {
  retry: ActionState
  cancel: ActionState
}

/** Retry and cancel rules for one stage of a pipeline run; null for deploys, which have no job actions. */
export function hubJobActions(
  run: HubRun,
  stage: HubStage,
): HubJobActions | null {
  if (run.kind !== 'pipeline') return null
  return {
    retry: retryJobState({ status: run.status }, stage),
    cancel: cancelJobState({ status: run.status }, stage),
  }
}
