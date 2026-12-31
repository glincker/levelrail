import type { badgeVariants } from '@/components/ui/badge'
import type { VariantProps } from 'class-variance-authority'
import type { ReconcileCondition } from '../types/deploy'
import type { AppStatusSummary } from '../types/appDetail'
import { TONE, type Tone } from '@/components/kit/tone'
import type { VerdictLabel } from './healthVerdict'

/** True while a rollout is inside its readiness time; the reconciler swaps the reason once it fails. */
export function isAwaitingReadiness(
  conditions: ReconcileCondition[],
  outcome: string | undefined,
): boolean {
  if (outcome !== 'in_progress') return false
  const notReady = conditions.filter((c) => c.Status === 'False')
  return (
    notReady.length > 0 &&
    notReady.every((c) => c.Reason === 'ReadinessPending')
  )
}

// Wire label for a sleeping app, matching the API's list status.
export const ASLEEP_LABEL = 'Asleep'

export function isAsleepStatus(status: { label: string }): boolean {
  return status.label === ASLEEP_LABEL
}

// Shared between routes/apps/$name.tsx (page header) and
// AppScopedSidebar.tsx (sidebar app-info block): both render the same
// one-line status rollup from the same conditions array, so the logic
// lives here once instead of being copy-pasted at both call sites.
export function summarizeAppStatus(
  conditions: ReconcileCondition[],
  asleep = false,
): {
  label: string
  variant: VariantProps<typeof badgeVariants>['variant']
} {
  if (asleep) {
    return { label: ASLEEP_LABEL, variant: 'muted' }
  }
  if (conditions.length === 0) {
    return { label: 'No status yet', variant: 'muted' }
  }
  if (conditions.some((c) => c.Reason === 'Suspended')) {
    return { label: 'Stopped', variant: 'muted' }
  }
  if (isNodeOfflineStatus(conditions)) {
    return { label: 'Node offline', variant: 'destructive' }
  }
  if (conditions.some((c) => c.Status === 'False')) {
    return { label: 'Attention needed', variant: 'destructive' }
  }
  // At least one condition must be True: all-optional-unknown proves nothing.
  if (
    conditions.some((c) => c.Status === 'True') &&
    conditions.every(
      (c) => c.Status === 'True' || isOptionalFeatureUnconfigured(c),
    )
  ) {
    return { label: 'Healthy', variant: 'success' }
  }
  if (
    conditions.some(
      (c) => c.Status === 'Unknown' && c.Reason === 'AwaitingFirstBuild',
    )
  ) {
    return { label: 'Not deployed', variant: 'muted' }
  }
  if (conditions.every(isOptionalFeatureUnconfigured)) {
    return { label: 'No status yet', variant: 'muted' }
  }
  return { label: 'Reconciling', variant: 'muted' }
}

// One status vocabulary for every app surface: sidebar, header, health card and Canvas
// all show these words, so one app never reads as two different problems.
export type AppStatusWord = VerdictLabel | 'deploying'

export const APP_STATUS_WORDS: Record<
  AppStatusWord,
  { tone: Tone; labelKey: `healthPage.state.${AppStatusWord}` }
> = {
  healthy: { tone: 'success', labelKey: 'healthPage.state.healthy' },
  deploying: { tone: 'info', labelKey: 'healthPage.state.deploying' },
  reconciling: { tone: 'info', labelKey: 'healthPage.state.reconciling' },
  degraded: { tone: 'warning', labelKey: 'healthPage.state.degraded' },
  failing: { tone: 'danger', labelKey: 'healthPage.state.failing' },
  nodeOffline: { tone: 'danger', labelKey: 'healthPage.state.nodeOffline' },
  stopped: { tone: 'neutral', labelKey: 'healthPage.state.stopped' },
  asleep: { tone: 'neutral', labelKey: 'healthPage.state.asleep' },
  notDeployed: { tone: 'neutral', labelKey: 'healthPage.state.notDeployed' },
  noStatus: { tone: 'neutral', labelKey: 'healthPage.state.noStatus' },
}

const SUMMARY_WORD: Record<string, AppStatusWord> = {
  [ASLEEP_LABEL]: 'asleep',
  'No status yet': 'noStatus',
  Stopped: 'stopped',
  'Node offline': 'nodeOffline',
  'Attention needed': 'degraded',
  Healthy: 'healthy',
  'Not deployed': 'notDeployed',
  Reconciling: 'reconciling',
}

/** Maps a summarizeAppStatus label to the shared word, for surfaces without a health verdict. */
export function appStatusWord(
  summaryLabel: string,
  deploying = false,
): AppStatusWord {
  if (deploying) return 'deploying'
  return SUMMARY_WORD[summaryLabel] ?? 'reconciling'
}

// The control plane marks an app whose node has no live agent with Ready=False/NodeOffline.
export function isNodeOfflineStatus(conditions: ReconcileCondition[]): boolean {
  return conditions.some(
    (c) => c.Status === 'False' && c.Reason === 'NodeOffline',
  )
}

// An Unknown condition reporting that an optional per-service feature
// (egress policy today) was simply never turned on, the same
// "Disabled"/Unknown idiom the cloudflare-tunnel and registry
// controllers already use for an unconfigured optional integration.
// Without this, a service with no egress policy configured (the common
// case) carries a permanently-Unknown EgressPolicyReady condition that
// never resolves, keeping the app stuck on "Reconciling" forever.
export function isOptionalFeatureUnconfigured(c: ReconcileCondition): boolean {
  return (
    c.Status === 'Unknown' &&
    (c.Reason === 'NotConfigured' ||
      c.Reason === 'Disabled' ||
      c.Reason === 'Unverified')
  )
}

// A dot has no room for the badge's soft background, so it takes the tone's solid color.
export const STATUS_DOT_COLOR: Record<AppStatusSummary['variant'], string> = {
  success: TONE.success.solid,
  destructive: TONE.danger.solid,
  muted: TONE.neutral.solid,
}

export const STATUS_TEXT_COLOR: Record<AppStatusSummary['variant'], string> = {
  success: TONE.success.text,
  destructive: TONE.danger.text,
  muted: 'text-muted-foreground',
}
