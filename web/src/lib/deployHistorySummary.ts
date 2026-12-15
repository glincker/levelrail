import type { DeployAttempt } from '../types/deployAttempt'
import { releaseLabel } from './releaseLabel'

export type DeployKindFilter = 'all' | 'failed' | 'succeeded' | 'rollbacks'

export type DeployTriggerKind =
  'rollback' | 'webhook' | 'git' | 'image' | 'promote' | 'schedule' | 'other'

export function isRollbackAttempt(a: DeployAttempt): boolean {
  return a.trigger === 'rollback' || a.source === 'auto_rollback'
}

export function deployTriggerKind(a: DeployAttempt): DeployTriggerKind {
  if (isRollbackAttempt(a)) return 'rollback'
  switch (a.source) {
    case 'webhook':
    case 'pr_comment':
      return 'webhook'
    case 'git_push':
    case 'poll':
    case 'manual':
    case 'upload':
      return 'git'
    case 'image':
      return 'image'
    case 'promote':
      return 'promote'
    case 'schedule':
      return 'schedule'
    default:
      return a.commit_sha ? 'git' : 'other'
  }
}

export function matchesDeployKind(
  a: DeployAttempt,
  kind: DeployKindFilter,
): boolean {
  if (kind === 'failed') return a.status === 'failed'
  if (kind === 'succeeded') return a.status === 'succeeded'
  if (kind === 'rollbacks') return isRollbackAttempt(a)
  return true
}

export interface DeploySuggestion {
  fromId: string
  toId: string
  from: string
  to: string
}

export interface DeploySummary {
  /** Percent of finished deploys that succeeded, null with none finished. */
  successRate: number | null
  /** Newest successful deploy, the one a rollback should return to. */
  lastGood?: DeployAttempt
  /** Last good and the first deploy that broke after it, when the newest deploy failed. */
  suggestion?: DeploySuggestion
}

// attempts are newest first, as the server sends them.
export function summarizeDeploys(attempts: DeployAttempt[]): DeploySummary {
  const succeeded = attempts.filter((a) => a.status === 'succeeded')
  const failed = attempts.filter((a) => a.status === 'failed')
  const finished = succeeded.length + failed.length
  const lastGood = succeeded[0]
  let suggestion: DeploySuggestion | undefined
  if (attempts[0]?.status === 'failed' && lastGood) {
    const good = attempts.indexOf(lastGood)
    // The oldest failure in the run of failures sitting above the last good.
    const firstBad = attempts
      .slice(0, good)
      .reverse()
      .find((a) => a.status === 'failed')
    if (firstBad) {
      suggestion = {
        fromId: lastGood.id,
        toId: firstBad.id,
        from: releaseLabel(lastGood),
        to: releaseLabel(firstBad),
      }
    }
  }
  return {
    successRate:
      finished === 0 ? null : Math.round((succeeded.length / finished) * 100),
    lastGood,
    suggestion,
  }
}

// ref: 3882e73a0ed1
