import { isAwaitingReadiness, isNodeOfflineStatus } from '../../lib/appStatus'
import type { ReconcileCondition } from '../../types/deploy'
import type { DeployAttempt } from '../../types/deployAttempt'

export type AppFix = 'node' | 'deployLog' | 'health'

// One next step for a broken app. Stopped and restart-pending are covered by the header button.
export function pickFix(input: {
  conditions: ReconcileCondition[]
  suspended: boolean
  latest?: DeployAttempt
  serverOutcome?: string
}): AppFix | null {
  if (input.suspended) return null
  if (isNodeOfflineStatus(input.conditions)) return 'node'
  if (input.latest?.status === 'failed') return 'deployLog'
  if (isAwaitingReadiness(input.conditions, input.serverOutcome)) return null
  const failing = input.conditions.some(
    (c) => c.Status === 'False' && c.Reason !== 'Suspended',
  )
  return failing || input.serverOutcome === 'failed' ? 'health' : null
}

// ref: f3bf567cc858
