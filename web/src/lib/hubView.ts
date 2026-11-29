import type { Tone } from '@/components/kit/tone'
import type { HubRun, HubStage } from '../queries/hub'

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

export const HUB_STATUSES = ['running', 'succeeded', 'failed', 'cancelled']
export const HUB_KINDS = ['deploy', 'pipeline']
