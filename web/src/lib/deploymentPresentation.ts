import {
  BanGlassIcon,
  CircleCheckGlassIcon,
  CirclePauseGlassIcon,
  CircleXGlassIcon,
  ClockGlassIcon,
  GavelGlassIcon,
  LoaderCircleGlassIcon,
  SkipForwardGlassIcon,
  UndoGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import type { Tone } from '@/components/kit'
import type { Deployment, DeploymentStatus } from '../types/deployment'
import { formatRelative } from '@/components/kit/formatRelative'
import { formatDurationMs } from './deployDuration'
import { translateShared } from './activeLocale'

export interface StatusView {
  label: string
  tone: Tone
  icon: UiIcon
  spin?: boolean
}

export const STATUS_VIEW: Record<DeploymentStatus, StatusView> = {
  building: {
    get label() {
      return translateShared('deploys:deployList.status.building', 'Building')
    },
    tone: 'info',
    icon: LoaderCircleGlassIcon,
    spin: true,
  },
  queued: {
    get label() {
      return translateShared('deploys:deployList.status.queued', 'Queued')
    },
    tone: 'neutral',
    icon: ClockGlassIcon,
  },
  ready: {
    get label() {
      return translateShared('deploys:deployList.status.ready', 'Ready')
    },
    tone: 'success',
    icon: CircleCheckGlassIcon,
  },
  failed: {
    get label() {
      return translateShared('deploys:deployList.status.failed', 'Failed')
    },
    tone: 'danger',
    icon: CircleXGlassIcon,
  },
  canceled: {
    get label() {
      return translateShared('deploys:deployList.status.canceled', 'Canceled')
    },
    tone: 'neutral',
    icon: BanGlassIcon,
  },
  held: {
    get label() {
      return translateShared('deploys:deployList.status.held', 'Held')
    },
    tone: 'warning',
    icon: CirclePauseGlassIcon,
  },
  awaiting_approval: {
    get label() {
      return translateShared(
        'deploys:deployList.status.awaiting_approval',
        'Awaiting approval',
      )
    },
    tone: 'warning',
    icon: GavelGlassIcon,
  },
  rolled_back: {
    get label() {
      return translateShared(
        'deploys:deployList.status.rolled_back',
        'Rolled back',
      )
    },
    tone: 'neutral',
    icon: UndoGlassIcon,
  },
  superseded: {
    get label() {
      return translateShared(
        'deploys:deployList.status.superseded',
        'Superseded',
      )
    },
    tone: 'neutral',
    icon: SkipForwardGlassIcon,
  },
  refused: {
    get label() {
      return translateShared('deploys:deployList.status.refused', 'Refused')
    },
    tone: 'warning',
    icon: BanGlassIcon,
  },
}

export function statusView(status: string): StatusView {
  return (
    STATUS_VIEW[status as DeploymentStatus] ?? {
      label: status,
      tone: 'neutral',
      icon: ClockGlassIcon,
    }
  )
}

export const TRIGGER_LABEL: Record<string, string> = {
  'git push': 'Git push',
  manual: 'Manual',
  rollback: 'Rollback',
  api: 'API',
  preview: 'Preview',
  schedule: 'Schedule',
  pipeline: 'Pipeline',
}

export function triggerLabel(trigger: string): string {
  return translateShared(
    `deploys:deployList.trigger.${trigger}`,
    TRIGGER_LABEL[trigger] ?? trigger,
  )
}

export function isInProgress(d: Deployment): boolean {
  return d.status === 'building' || d.status === 'queued'
}

export function shortSha(sha: string): string {
  return sha.slice(0, 7)
}

export function shortId(id: string): string {
  return id.slice(0, 8)
}

export function isProduction(env: string): boolean {
  const e = env.toLowerCase()
  return e === 'production' || e === 'prod'
}

export function isRollback(d: Deployment): boolean {
  return d.trigger === 'rollback' || d.rollback_of !== null
}

/** A redeploy re-ships an existing image: no commit, no branch, not a rollback. */
export function isRedeploy(d: Deployment): boolean {
  return (
    !isRollback(d) &&
    d.first_deploy !== true &&
    d.commit_sha === '' &&
    d.branch === ''
  )
}

export type RowKind =
  | 'building'
  | 'queued'
  | 'live'
  | 'failed'
  | 'rollback'
  | 'redeploy'
  | 'superseded'
  | 'standard'

export function rowKind(d: Deployment): RowKind {
  if (d.status === 'building') return 'building'
  if (d.status === 'queued') return 'queued'
  if (d.status === 'failed') return 'failed'
  if (d.status === 'superseded') return 'superseded'
  if (isRollback(d)) return 'rollback'
  if (d.is_live) return 'live'
  if (isRedeploy(d)) return 'redeploy'
  return 'standard'
}

/** Image without its registry path but with its tag, as the deploy list shows it. */
export function imageTag(image: string): string {
  return image.split('/').pop() ?? image
}

const SUBJECT_MAX = 120

/** First line of a commit message, capped. Squash merges carry the whole PR body after it. */
export function commitSubject(message: string): string {
  const first = message.split('\n', 1)[0]?.trim() ?? ''
  return first.length > SUBJECT_MAX
    ? `${first.slice(0, SUBJECT_MAX - 1)}…`
    : first
}

/** The left-hand headline: commit message, or what a redeploy or rollback did. */
export function headline(d: Deployment): string {
  if (isRollback(d)) {
    return d.rollback_of ? `Rollback to ${shortId(d.rollback_of)}` : 'Rollback'
  }
  if (d.commit_message) return commitSubject(d.commit_message)
  if (isRedeploy(d)) return `Redeploy of ${imageTag(d.image)}`
  if (d.first_deploy === true && d.commit_sha === '') {
    return `Deploy of ${imageTag(d.image)}`
  }
  return imageTag(d.image) || d.id
}

/** Whether the drawer should explain the row with a linked note. */
export function hasNote(d: Deployment): boolean {
  return (
    d.status === 'queued' || d.status === 'canceled' || d.superseded_by !== null
  )
}

/** "Queued #2, waiting for the running deploy" for a row still in the queue. */
export function queueLabel(d: Deployment): string {
  const place = d.queue_position !== null ? ` #${String(d.queue_position)}` : ''
  return d.wait_reason ? `Queued${place}, ${d.wait_reason}` : `Queued${place}`
}

/** The reason a non-happy row is in that state, so a status is never bare. */
export function subtitle(d: Deployment): string {
  switch (d.status) {
    case 'failed':
    case 'refused':
      return d.error_summary ?? d.reason
    case 'superseded':
      return d.superseded_by
        ? `Superseded by ${shortId(d.superseded_by)}, a newer deploy replaced it`
        : d.reason || 'A newer deploy replaced this one'
    case 'awaiting_approval':
      return d.reason || 'Waiting for approval'
    case 'queued':
      return queueLabel(d)
    case 'canceled':
      return [
        d.canceled_by ? `Canceled by ${d.canceled_by}` : 'Canceled',
        d.finished_at ? formatRelative(d.finished_at) : '',
      ]
        .filter(Boolean)
        .join(', ')
    case 'held':
      return d.reason
    default:
      return ''
  }
}

export function initials(name: string): string {
  const parts = name
    .trim()
    .split(/[\s._-]+/)
    .filter(Boolean)
  if (parts.length === 0) return '?'
  const a = parts[0]?.[0] ?? ''
  const b = parts[1]?.[0] ?? ''
  return (a + b).toUpperCase()
}

/** Elapsed or final duration in ms, ticking against `now` while in progress. */
export function durationMs(d: Deployment, now: number): number | null {
  if (d.duration_ms !== null) return d.duration_ms
  if (d.status === 'building') {
    const ms = now - new Date(d.started_at).getTime()
    return ms >= 0 ? ms : 0
  }
  return null
}

export function durationLabel(d: Deployment, now: number): string {
  const ms = durationMs(d, now)
  return ms === null ? '' : (formatDurationMs(ms) ?? '')
}

export function stepProgress(d: Deployment): string {
  const s = d.steps
  if (!s) return ''
  const total = s.done + s.running + s.failed
  return total > 0 ? `${String(s.done)}/${String(total)} steps` : ''
}

/** Digest-truthful ref: only a registry-verified digest is ever presented as `repo@sha256`. */
export function pinnedRef(d: Deployment): string {
  return d.image_ref.includes('@sha256:') ? d.image_ref : ''
}

export function rollbackImage(d: Deployment): string {
  return pinnedRef(d) || d.image
}

export const REDEPLOYABLE: DeploymentStatus[] = [
  'ready',
  'failed',
  'rolled_back',
  'superseded',
  'canceled',
  'refused',
]

export function canRedeploy(d: Deployment): boolean {
  return REDEPLOYABLE.includes(d.status) && d.image !== ''
}

export function canRollbackTo(d: Deployment): boolean {
  return (
    (d.status === 'ready' || d.status === 'rolled_back') &&
    !d.is_live &&
    d.image !== ''
  )
}

export function canCancel(d: Deployment): boolean {
  return isInProgress(d) || d.status === 'held'
}

export function stepPercent(d: Deployment): number | null {
  const s = d.steps
  if (!s) return null
  const total = s.done + s.running + s.failed
  return total > 0 ? Math.round((s.done / total) * 100) : null
}

export function formatFailureRate(rate: number | null): string {
  if (rate === null) return 'n/a'
  const pct = rate * 100
  return `${Number.isInteger(pct) ? String(pct) : pct.toFixed(1)}%`
}
