import {
  ASLEEP_LABEL,
  isAwaitingReadiness,
  summarizeAppStatus,
} from '../../lib/appStatus'
import type { ReconcileCondition } from '../../types/deploy'
import type { DeployAttemptStatus } from '../../types/deployAttempt'
import type { Tone } from '@/components/kit'

export interface HeroStatusInput {
  conditions: ReconcileCondition[]
  suspended: boolean
  asleep?: boolean
  envDirty: boolean
  deploying: boolean
  /** Plain-words label of the running deploy stage, when deploying. */
  deployPhase?: string
  latestAttemptStatus?: DeployAttemptStatus
  /** The server's outcome for the newest deploy; absent on older servers. */
  serverOutcome?: { outcome?: string; reason?: string }
}

export interface HeroStatus {
  tone: Tone
  label: string
  live: boolean
  title?: string
}

/** Single source of truth for the hero pill: exactly one state wins. */
export function deriveHeroStatus(input: HeroStatusInput): HeroStatus {
  if (input.asleep && !input.deploying) {
    return { tone: 'neutral', label: ASLEEP_LABEL, live: false }
  }
  if (input.suspended) {
    return { tone: 'neutral', label: 'Stopped', live: false }
  }
  if (input.deploying) {
    return {
      tone: 'info',
      label: input.deployPhase
        ? `Deploying: ${input.deployPhase}`
        : 'Deploying',
      live: true,
    }
  }
  if (isAwaitingReadiness(input.conditions, input.serverOutcome?.outcome)) {
    return { tone: 'info', label: 'Deploying: rolling out', live: true }
  }
  const summary = summarizeAppStatus(input.conditions)
  // Without this branch an offline host fell through to the Healthy default.
  if (summary.label === 'Node offline') {
    return { tone: 'danger', label: 'Node offline', live: false }
  }
  if (summary.label === 'Attention needed') {
    const failing = input.conditions.find((c) => c.Status === 'False')
    return {
      tone: 'danger',
      label: summary.label,
      live: false,
      title: failing ? `${failing.Type}: ${failing.Reason}` : undefined,
    }
  }
  // A crash loop reads as Reconciling locally; the server says it failed.
  if (
    summary.label === 'Reconciling' &&
    input.serverOutcome?.outcome === 'failed'
  ) {
    return {
      tone: 'danger',
      label: 'Attention needed',
      live: false,
      title: input.serverOutcome.reason,
    }
  }
  if (summary.label === 'Reconciling') {
    return { tone: 'info', label: 'Starting up', live: true }
  }
  if (summary.label === 'Not deployed') {
    return { tone: 'neutral', label: 'Not deployed', live: false }
  }
  if (summary.label === 'No status yet') {
    return { tone: 'neutral', label: 'Waiting for first status', live: false }
  }
  if (input.envDirty) {
    return { tone: 'warning', label: 'Restart to apply changes', live: false }
  }
  if (input.latestAttemptStatus === 'failed') {
    return {
      tone: 'warning',
      label: 'Running, last deploy failed',
      live: false,
    }
  }
  return { tone: 'success', label: 'Healthy', live: false }
}

const STAGE_PHASE: Record<string, string> = {
  build: 'building image',
  rollout: 'rolling out',
  'health-check': 'checking health',
  cutover: 'switching traffic',
  cleanup: 'cleaning up',
}

export function phaseWords(stageKey: string | undefined): string | undefined {
  return stageKey ? STAGE_PHASE[stageKey] : undefined
}

/** True when the hero would show a failure, so other chips must not claim healthy. */
export function appIsDown(
  conditions: ReconcileCondition[],
  serverOutcome?: HeroStatusInput['serverOutcome'],
): boolean {
  return (
    deriveHeroStatus({
      conditions,
      suspended: false,
      envDirty: false,
      deploying: false,
      serverOutcome,
    }).tone === 'danger'
  )
}
