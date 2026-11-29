import type { PipelineRun } from '../types/pipelines'

// Why a run or job action is unavailable. The keys map to
// pipelines:runView.why.* strings; the server enforces the same rules
// (internal/pipeline/retry.go), this only explains a disabled button.
export type ActionBlock =
  | 'running'
  | 'held'
  | 'rejected'
  | 'notRetryable'
  | 'runFinished'
  | 'jobFinished'
  | 'nothingFailed'

export interface ActionState {
  enabled: boolean
  reason?: ActionBlock
}

const OK: ActionState = { enabled: true }

// Status stays a plain string so the hub, which reports statuses as text, reuses the same rules.
type RunLike = { status: string; hold?: PipelineRun['hold'] }

const RUN_TERMINAL = ['succeeded', 'failed', 'cancelled']
const JOB_DONE = ['succeeded', 'failed', 'cancelled', 'skipped']

function blocked(reason: ActionBlock): ActionState {
  return { enabled: false, reason }
}

function holdBlock(run: RunLike): ActionBlock | undefined {
  if (run.hold?.state === 'pending') return 'held'
  if (run.hold?.state === 'rejected') return 'rejected'
  return undefined
}

export function retryJobState(
  run: RunLike,
  job: { status: string },
): ActionState {
  const hold = holdBlock(run)
  if (hold) return blocked(hold)
  if (!RUN_TERMINAL.includes(run.status)) return blocked('running')
  if (job.status !== 'failed' && job.status !== 'cancelled') {
    return blocked('notRetryable')
  }
  return OK
}

export function cancelJobState(
  run: RunLike,
  job: { status: string },
): ActionState {
  if (RUN_TERMINAL.includes(run.status)) return blocked('runFinished')
  if (JOB_DONE.includes(job.status)) return blocked('jobFinished')
  return OK
}

export function rerunFailedState(
  run: RunLike,
  jobs: { status: string }[],
): ActionState {
  const hold = holdBlock(run)
  if (hold) return blocked(hold)
  if (!RUN_TERMINAL.includes(run.status)) return blocked('running')
  if (!jobs.some((j) => j.status !== 'succeeded')) {
    return blocked('nothingFailed')
  }
  return OK
}
