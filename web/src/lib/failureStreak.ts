import type { DeployAttempt } from '../types/deployAttempt'

export interface FailureStreak {
  count: number
  first: DeployAttempt
  lastGood?: DeployAttempt
  /** Every failure in the run was classified with the same code. */
  sameCause: boolean
}

// Restart, start and stop rows never build or release, so they say nothing about the run.
const LIFECYCLE_SOURCES = new Set(['restart', 'start', 'stop'])

/** The unbroken run of failed deploys ending at `current`; attempts are newest first. */
export function failureStreak(
  attempts: DeployAttempt[],
  current: DeployAttempt,
): FailureStreak | null {
  const start = attempts.findIndex((a) => a.id === current.id)
  if (start < 0 || current.status !== 'failed') return null
  const failed: DeployAttempt[] = []
  let lastGood: DeployAttempt | undefined
  for (const a of attempts.slice(start)) {
    if (a.source && LIFECYCLE_SOURCES.has(a.source)) continue
    if (a.status === 'succeeded') {
      lastGood = a
      break
    }
    if (a.status === 'failed') failed.push(a)
  }
  const first = failed.at(-1)
  if (!first || failed.length < 2) return null
  const code = current.failure?.code
  return {
    count: failed.length,
    first,
    lastGood,
    sameCause: Boolean(code) && failed.every((a) => a.failure?.code === code),
  }
}

// ref: 0aebfa883064
