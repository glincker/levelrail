import { HEALTH_CHECK_DEFAULT_PATH } from '../../lib/healthCheckDefaults'
import type { DomainCheckStatus } from '../../queries/domainCheck'
import type { PendingChanges } from '../../queries/appTimeline'
import type { TrafficStats } from '../../queries/appTraffic'
import type { AppDetail } from '../../types/appDetail'
import type { DeployAttemptStatus } from '../../types/deployAttempt'
import {
  ERROR_RATE_DANGER,
  MEMORY_HIGH_RATIO,
  MIN_SAMPLE_REQUESTS,
} from './config'
import type { Tone } from '@/components/kit'

export const MAX_SUGGESTIONS = 3

export type SuggestionActionKind =
  | 'open_health'
  | 'restart'
  | 'apply_pending'
  | 'open_logs'
  | 'show_fix'
  | 'open_deploy'
  | 'open_domains'
  | 'open_resources'
  | 'connect_git'
  | 'enable_sleep'

export interface SuggestionDescriptor {
  id: string
  priority: number
  tone: Tone
  title: string
  detail?: string
  action: {
    kind: SuggestionActionKind
    label: string
    value?: number
    /** Set when the card offers an explicit decline next to the action. */
    dismissLabel?: string
  }
}

export const SLEEP_SUGGESTION_ID = 'sleep_when_idle'

/** sleepSuggestion proposes sleep for an idle app; the caller supplies translated text. */
export function sleepSuggestion(input: {
  idleMinutes: number | null
  title: string
  detail: string
  label: string
  dismissLabel: string
  dismissed: ReadonlySet<string>
}): SuggestionDescriptor[] {
  if (input.idleMinutes === null || input.dismissed.has(SLEEP_SUGGESTION_ID))
    return []
  return [
    {
      id: SLEEP_SUGGESTION_ID,
      priority: 20,
      tone: 'info',
      title: input.title,
      detail: input.detail,
      action: {
        kind: 'enable_sleep',
        label: input.label,
        value: input.idleMinutes,
        dismissLabel: input.dismissLabel,
      },
    },
  ]
}

export interface SuggestionInput {
  app: Pick<
    AppDetail,
    'health' | 'resources' | 'domains' | 'env_dirty' | 'suspended'
  >
  pending?: PendingChanges | null
  traffic?: TrafficStats
  memory?: { usage: number; limit: number }
  latestAttemptStatus?: DeployAttemptStatus
  unhealthy?: boolean
  topCauseTitle?: string
  domainStatus?: DomainCheckStatus
  gitSourceKnown: boolean
  hasGitSource: boolean
  /** Deployed from an image or template, so a git source does not apply. */
  imageDeployed?: boolean
  imageUpdate?: { current: string; latest: string } | null
  dismissed: ReadonlySet<string>
}

const SETUP_ONLY = new Set(['no_health_check', 'no_git_source'])

/** Failing or degraded signals; the rest are recommended setup and sink down the page. */
export function isAttention(d: SuggestionDescriptor): boolean {
  return (
    !SETUP_ONLY.has(d.id) &&
    !d.id.startsWith('image_update_') &&
    (d.tone === 'danger' || d.tone === 'warning')
  )
}

function plural(n: number, word: string): string {
  return `${n} ${word}${n === 1 ? '' : 's'}`
}

function pendingCount(pending: PendingChanges): number {
  const keys = pending.changes.reduce((s, c) => s + (c.keys?.length ?? 1), 0)
  return Math.max(keys, 1)
}

export function computeSuggestions(
  input: SuggestionInput,
): SuggestionDescriptor[] {
  const { app } = input
  const out: SuggestionDescriptor[] = []

  if (input.latestAttemptStatus === 'failed') {
    out.push({
      id: 'failed_deploy',
      priority: 100,
      tone: 'danger',
      title: input.topCauseTitle
        ? `Last deploy failed: ${input.topCauseTitle}`
        : 'Last deploy failed',
      action: input.topCauseTitle
        ? { kind: 'show_fix', label: 'See the fix' }
        : { kind: 'open_deploy', label: 'View deploy' },
    })
  }

  if (
    input.unhealthy &&
    input.latestAttemptStatus !== 'failed' &&
    input.topCauseTitle
  ) {
    out.push({
      id: 'unhealthy',
      priority: 95,
      tone: 'danger',
      title: `App is unhealthy: ${input.topCauseTitle}`,
      action: { kind: 'show_fix', label: 'See the fix' },
    })
  }

  const errorRate = input.traffic?.current.errorRate ?? 0
  if (
    input.traffic &&
    input.traffic.current.requests >= MIN_SAMPLE_REQUESTS &&
    errorRate >= ERROR_RATE_DANGER
  ) {
    out.push({
      id: 'high_errors',
      priority: 90,
      tone: 'danger',
      title: `${(errorRate * 100).toFixed(1)}% of requests are failing`,
      action: { kind: 'open_logs', label: 'Open logs' },
    })
  }

  if (input.pending?.pending) {
    const restart = input.pending.apply_action === 'restart'
    out.push({
      id: 'pending_changes',
      priority: 80,
      tone: 'warning',
      title: `${plural(pendingCount(input.pending), 'change')} not applied`,
      action: {
        kind: 'apply_pending',
        label: restart ? 'Restart to apply' : 'Redeploy to apply',
      },
    })
  } else if (app.env_dirty) {
    out.push({
      id: 'pending_changes',
      priority: 80,
      tone: 'warning',
      title: 'Env changes not applied',
      action: { kind: 'restart', label: 'Restart to apply' },
    })
  }

  const hasProbe = Boolean(app.health?.readiness || app.health?.liveness)
  if (!hasProbe && !app.suspended) {
    out.push({
      id: 'no_health_check',
      priority: 60,
      tone: 'warning',
      title: 'No health check',
      detail: `${HEALTH_CHECK_DEFAULT_PATH} is the usual path`,
      action: { kind: 'open_health', label: 'Set up health check' },
    })
  }

  const noLimit = !app.resources?.memory_bytes
  if (
    noLimit &&
    input.memory &&
    input.memory.limit > 0 &&
    input.memory.usage / input.memory.limit >= MEMORY_HIGH_RATIO
  ) {
    out.push({
      id: 'memory_no_limit',
      priority: 50,
      tone: 'warning',
      title: `Memory at ${Math.round((input.memory.usage / input.memory.limit) * 100)}% with no limit`,
      action: { kind: 'open_resources', label: 'Set a limit' },
    })
  }

  const primary = app.domains?.[0]
  if (
    primary &&
    (input.domainStatus === 'not_resolving' ||
      input.domainStatus === 'resolves_elsewhere')
  ) {
    out.push({
      id: 'domain_not_serving',
      priority: 40,
      tone: 'warning',
      title: `${primary} is not pointing here yet`,
      action: { kind: 'open_domains', label: 'Check DNS' },
    })
  }

  if (input.imageUpdate) {
    out.push({
      id: `image_update_${input.imageUpdate.latest}`,
      priority: 35,
      tone: 'info',
      title: 'A newer version of this image is available',
      detail: `${input.imageUpdate.current} to ${input.imageUpdate.latest}`,
      action: { kind: 'open_deploy', label: 'Review update' },
    })
  }

  if (input.gitSourceKnown && !input.hasGitSource && !input.imageDeployed) {
    out.push({
      id: 'no_git_source',
      priority: 10,
      tone: 'info',
      title: 'Deploy on every push',
      detail: 'No git source connected',
      action: { kind: 'connect_git', label: 'Connect git' },
    })
  }

  return out
    .filter((s) => !input.dismissed.has(s.id))
    .sort((a, b) => b.priority - a.priority)
    .slice(0, MAX_SUGGESTIONS)
}

export interface SetupItem {
  id: 'domain' | 'health' | 'git' | 'limits'
  label: string
  done: boolean
}

/** Actionable setup steps only; a step is done when configured. */
export function computeSetup(input: {
  app: Pick<AppDetail, 'health' | 'resources' | 'domains'>
  hasGitSource: boolean
  imageDeployed?: boolean
}): { items: SetupItem[]; done: number } {
  const { app } = input
  const items: SetupItem[] = [
    {
      id: 'domain',
      label: 'Connect a domain',
      done: (app.domains?.length ?? 0) > 0,
    },
    {
      id: 'health',
      label: 'Add a health check',
      done: Boolean(app.health?.readiness || app.health?.liveness),
    },
    ...(input.imageDeployed
      ? []
      : [
          {
            id: 'git' as const,
            label: 'Connect a git source',
            done: input.hasGitSource,
          },
        ]),
    {
      id: 'limits',
      label: 'Set resource limits',
      done: Boolean(app.resources?.memory_bytes || app.resources?.nano_cpus),
    },
  ]
  return { items, done: items.filter((i) => i.done).length }
}

/** isImageDeploy is true when the latest deploy came from an image or template rather than a git build. */
export function isImageDeploy(source?: string): boolean {
  return source === 'image' || source === 'compose'
}
