import { HEALTH_CHECK_DEFAULT_PATH } from '../../lib/healthCheckDefaults'
import { translateShared } from '../../lib/activeLocale'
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

function tr(
  key: string,
  defaultValue: string,
  values?: Record<string, string | number>,
): string {
  return translateShared(`overviewSuggestions:${key}`, defaultValue, values)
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
        ? tr('failedDeployCause', 'Last deploy failed: {{cause}}', {
            cause: input.topCauseTitle,
          })
        : tr('failedDeploy', 'Last deploy failed'),
      action: input.topCauseTitle
        ? { kind: 'show_fix', label: tr('seeFix', 'See the fix') }
        : { kind: 'open_deploy', label: tr('viewDeploy', 'View deploy') },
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
      title: tr('unhealthy', 'App is unhealthy: {{cause}}', {
        cause: input.topCauseTitle,
      }),
      action: { kind: 'show_fix', label: tr('seeFix', 'See the fix') },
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
      title: tr('errorRate', '{{percent}}% of requests are failing', {
        percent: (errorRate * 100).toFixed(1),
      }),
      action: { kind: 'open_logs', label: tr('openLogs', 'Open logs') },
    })
  }

  if (input.pending?.pending) {
    const restart = input.pending.apply_action === 'restart'
    out.push({
      id: 'pending_changes',
      priority: 80,
      tone: 'warning',
      title: tr('notApplied', '{{count}} changes not applied', {
        count: pendingCount(input.pending),
        defaultValue_one: '{{count}} change not applied',
      }),
      action: {
        kind: 'apply_pending',
        label: restart
          ? tr('restartToApply', 'Restart to apply')
          : tr('redeployToApply', 'Redeploy to apply'),
      },
    })
  } else if (app.env_dirty) {
    out.push({
      id: 'pending_changes',
      priority: 80,
      tone: 'warning',
      title: tr('envNotApplied', 'Env changes not applied'),
      action: {
        kind: 'restart',
        label: tr('restartToApply', 'Restart to apply'),
      },
    })
  }

  const hasProbe = Boolean(app.health?.readiness || app.health?.liveness)
  if (!hasProbe && !app.suspended) {
    out.push({
      id: 'no_health_check',
      priority: 60,
      tone: 'warning',
      title: tr('noHealthCheck', 'No health check'),
      detail: tr('usualPath', '{{path}} is the usual path', {
        path: HEALTH_CHECK_DEFAULT_PATH,
      }),
      action: {
        kind: 'open_health',
        label: tr('setUpHealthCheck', 'Set up health check'),
      },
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
      title: tr('memoryNoLimit', 'Memory at {{percent}}% with no limit', {
        percent: Math.round((input.memory.usage / input.memory.limit) * 100),
      }),
      action: { kind: 'open_resources', label: tr('setLimit', 'Set a limit') },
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
      title: tr('notPointing', '{{domain}} is not pointing here yet', {
        domain: primary,
      }),
      action: { kind: 'open_domains', label: tr('checkDns', 'Check DNS') },
    })
  }

  if (input.imageUpdate) {
    out.push({
      id: `image_update_${input.imageUpdate.latest}`,
      priority: 35,
      tone: 'info',
      title: tr('newerImage', 'A newer version of this image is available'),
      detail: tr('imageRange', '{{current}} to {{latest}}', {
        current: input.imageUpdate.current,
        latest: input.imageUpdate.latest,
      }),
      action: {
        kind: 'open_deploy',
        label: tr('reviewUpdate', 'Review update'),
      },
    })
  }

  if (input.gitSourceKnown && !input.hasGitSource && !input.imageDeployed) {
    out.push({
      id: 'no_git_source',
      priority: 10,
      tone: 'info',
      title: tr('deployOnPush', 'Deploy on every push'),
      detail: tr('noGitSource', 'No git source connected'),
      action: { kind: 'connect_git', label: tr('connectGit', 'Connect git') },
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
      label: tr('setup.domain', 'Connect a domain'),
      done: (app.domains?.length ?? 0) > 0,
    },
    {
      id: 'health',
      label: tr('setup.health', 'Add a health check'),
      done: Boolean(app.health?.readiness || app.health?.liveness),
    },
    ...(input.imageDeployed
      ? []
      : [
          {
            id: 'git' as const,
            label: tr('setup.git', 'Connect a git source'),
            done: input.hasGitSource,
          },
        ]),
    {
      id: 'limits',
      label: tr('setup.limits', 'Set resource limits'),
      done: Boolean(app.resources?.memory_bytes || app.resources?.nano_cpus),
    },
  ]
  return { items, done: items.filter((i) => i.done).length }
}

/** isImageDeploy is true when the latest deploy came from an image or template rather than a git build. */
export function isImageDeploy(source?: string): boolean {
  return source === 'image' || source === 'compose'
}
