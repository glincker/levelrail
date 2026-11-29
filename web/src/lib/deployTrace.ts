import type { DeployStepEvent } from '../hooks/useDeployStepStream'
import type { DeployStageStatus } from './deployStages'

// The coarse steps a build deploy emits before the reconciler's own trace.
const BUILD_STEPS = new Set(['detecting', 'building', 'pushing', 'deploying'])

// isTraceStep tells a pipeline trace step from a coarse build step.
export function isTraceStep(ev: DeployStepEvent): boolean {
  return !BUILD_STEPS.has(ev.step) && ev.step !== 'failed'
}

export interface PullStepState {
  status: DeployStageStatus | 'warning'
  /** Server error text when the digest resolve failed and the deploy continued. */
  detail?: string
}

function latestByStep(
  steps: DeployStepEvent[],
  name: string,
): DeployStepEvent | undefined {
  // A repeated key updates one row, so the last event for a step wins.
  const rows = steps.filter((s) => s.step === name)
  return rows[rows.length - 1]
}

// derivePullStep reads resolve_digest and image_pull trace rows; without
// them (older attempts) it keeps the attempt-level fallback.
export function derivePullStep(
  steps: DeployStepEvent[],
  fallback: DeployStageStatus,
): PullStepState {
  const resolve = latestByStep(steps, 'resolve_digest')
  const pull = latestByStep(steps, 'image_pull')
  if (!resolve && !pull) return { status: fallback }
  if (pull?.status === 'failed') return { status: 'failed' }
  if (resolve?.status === 'warning' || resolve?.status === 'failed') {
    return { status: 'warning', detail: resolve.detail }
  }
  if (resolve?.status === 'running' || pull?.status === 'running') {
    return { status: 'running' }
  }
  const resolveOk = !resolve || resolve.status === 'done'
  if (pull?.status === 'done' && resolveOk) return { status: 'done' }
  return { status: fallback }
}
