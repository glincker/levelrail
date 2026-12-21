import type { DeployAttempt } from '../types/deployAttempt'
import type { HealthExplainState } from '../types/healthExplain'
import { isRollbackAttempt } from './deployHistorySummary'
import { releaseLabel } from './releaseLabel'

function envMinutes(raw: unknown, fallback: number): number {
  const n = Number(raw)
  return Number.isFinite(n) && n > 0 ? n : fallback
}

// One window for the banner and the deploy row, so they never disagree.
export const ROLLBACK_OFFER_WINDOW_MS =
  envMinutes(import.meta.env.VITE_ROLLBACK_OFFER_WINDOW_MINUTES, 30) * 60_000

const IN_PROGRESS = new Set(['running', 'queued', 'held', 'awaiting_approval'])

// The wire type carries no environment field, so only trigger and image can filter.
function sameRelease(a: DeployAttempt, b: DeployAttempt): boolean {
  if (a.image_digest && b.image_digest) return a.image_digest === b.image_digest
  return a.image === b.image
}

export interface RollbackOffer {
  /** Previous good deploy to return to. */
  deployId: string
  /** The failing deploy the offer is about. */
  currentId: string
  label: string
  attempt: DeployAttempt
}

/** Offers one safe rollback only when health is red soon after a finished deploy. */
export function rollbackOffer(
  app: { stopped: boolean; sleeping: boolean },
  deploys: readonly DeployAttempt[],
  health: HealthExplainState | undefined,
  now: number,
  windowMs: number = ROLLBACK_OFFER_WINDOW_MS,
): RollbackOffer | null {
  if (health !== 'failing' && health !== 'degraded') return null
  if (app.stopped || app.sleeping) return null
  if (deploys.some((d) => IN_PROGRESS.has(d.status))) return null
  const published = deploys.filter((deploy) => deploy.publish_state !== 'held')
  const latest = published[0]
  if (latest?.status !== 'succeeded' || !latest.finished_at) return null
  // Already a rollback: going back again would hop to the release just left.
  if (isRollbackAttempt(latest)) return null
  const age = now - new Date(latest.finished_at).getTime()
  if (!Number.isFinite(age) || age < 0 || age > windowMs) return null
  const previous = published
    .slice(1)
    .find(
      (d) =>
        d.status === 'succeeded' &&
        d.id !== latest.id &&
        !isRollbackAttempt(d) &&
        !sameRelease(d, latest),
    )
  if (!previous) return null
  return {
    deployId: previous.id,
    currentId: latest.id,
    label: releaseLabel(previous),
    attempt: previous,
  }
}

// ref: 578a622721e6
