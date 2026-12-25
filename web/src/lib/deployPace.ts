import type { DeployAttempt } from '../types/deployAttempt'

const DEFAULT_SAME_PCT = 5

function samePct(): number {
  const v = Number(
    import.meta.env.VITE_DEPLOY_SAME_DURATION_PCT ?? DEFAULT_SAME_PCT,
  )
  return Number.isFinite(v) && v >= 0 ? v : DEFAULT_SAME_PCT
}

function attemptMs(a: DeployAttempt): number | null {
  if (!a.finished_at) return null
  const ms = Date.parse(a.finished_at) - Date.parse(a.started_at)
  return Number.isFinite(ms) && ms > 0 ? ms : null
}

export interface DeployPace {
  /** 'reference' states the last duration only, with nothing to compare. */
  kind: 'faster' | 'slower' | 'same' | 'reference'
  lastMs: number
  diffMs: number
}

export function deployPace(
  attempt: DeployAttempt,
  lastGood: DeployAttempt | undefined,
): DeployPace | null {
  const lastMs = lastGood ? attemptMs(lastGood) : null
  if (lastMs === null) return null
  const own = attemptMs(attempt)
  // A failed or unfinished run is not comparable: it may have stopped early.
  if (attempt.status !== 'succeeded' || own === null) {
    return { kind: 'reference', lastMs, diffMs: 0 }
  }
  const diffMs = Math.abs(own - lastMs)
  if ((diffMs / lastMs) * 100 <= samePct()) {
    return { kind: 'same', lastMs, diffMs }
  }
  return { kind: own < lastMs ? 'faster' : 'slower', lastMs, diffMs }
}

// ref: 8d5155d70f5a
