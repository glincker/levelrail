import type { DeployAttempt } from '../../types/deployAttempt'
import { deployStateKey } from '../pages/overviewHelpers'

/** Dot colour per deploy status, shared by the summary strip and the deployments table. */
export const DEPLOY_DOT: Record<string, string> = {
  succeeded: 'bg-success',
  running: 'bg-warning motion-safe:animate-pulse',
  failed: 'bg-destructive',
}

export function dotClass(status: DeployAttempt['status']): string {
  return DEPLOY_DOT[status] ?? 'bg-muted-foreground/50'
}

/** i18n key suffix for a status, so an unknown server value never renders raw. */
export function stateKey(status: DeployAttempt['status'] | undefined) {
  return deployStateKey(status)
}

/** What a deploy row claims; the live deploy of a down app is not called Live or Succeeded. */
export function rowView(attempt: DeployAttempt, appDown: boolean) {
  const liveDown = Boolean(attempt.live) && appDown
  const rollingOut =
    attempt.status === 'succeeded' && attempt.outcome === 'in_progress'
  if (rollingOut && !liveDown) {
    return {
      showLive: false,
      state: 'rollingOut',
      dot: DEPLOY_DOT.running,
    }
  }
  return {
    showLive: Boolean(attempt.live) && !appDown,
    state:
      liveDown && attempt.status === 'succeeded'
        ? 'deployedDown'
        : stateKey(attempt.status),
    dot: liveDown ? 'bg-destructive' : dotClass(attempt.status),
  }
}
