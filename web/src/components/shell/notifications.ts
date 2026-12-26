import type { ActivityEvent } from '../../queries/activity'
import type { FailedDeploy } from '../../queries/failedDeploys'
import type { DeployApprovalResource } from '../../types/deployApproval'
import { formatAge } from '../../lib/format'
import { previewsNeedingYou } from '../../lib/previewAttention'
import type { PreviewEnvironment } from '../../types/previewEnvironment'
import {
  attentionClassOf,
  domainPath,
  type AttentionItem,
} from '../../lib/attention'

export type NotificationGroup =
  'deploys' | 'alerts' | 'approvals' | 'system' | 'setup'

export const GROUP_ORDER: NotificationGroup[] = [
  'approvals',
  'deploys',
  'alerts',
  'system',
  'setup',
]

export const GROUP_LABELS: Record<NotificationGroup, string> = {
  approvals: 'Approvals',
  deploys: 'Deploys',
  alerts: 'Alerts',
  system: 'System',
  setup: 'Pending setup and hardening',
}

export interface ShellNotification {
  id: string
  group: NotificationGroup
  severity: 'critical' | 'warning' | 'info'
  title: string
  detail: string
  href: string
  // Set on informational items the operator can clear for themselves.
  dismissKey?: string
  // Set on setup and hardening items: the id the snooze store keys on.
  snoozeId?: string
}

// Deploy failures and approvals already have their own sources above, so
// the attention feed only contributes the rest.
const OWN_SOURCE_PREFIXES = ['deploy:', 'approval:']

export function hrefForTarget(target: AttentionItem['target']): string {
  switch (target.kind) {
    case 'app':
      return `/apps/${target.name}`
    case 'deploy':
      return `/apps/${target.app}/deploys`
    case 'node':
      return `/nodes/${target.id}`
    case 'domain':
      return domainPath(target.name)
    case 'route':
    case 'path':
      return target.to
    case 'system':
      return '/settings/system-status'
  }
}

function groupForAttention(i: AttentionItem): NotificationGroup {
  if (i.id.startsWith('device')) return 'approvals'
  if (attentionClassOf(i) === 'recommendation' && i.severity !== 'info') {
    return 'setup'
  }
  return 'system'
}

export function notificationsFromAttention(
  items: AttentionItem[],
): ShellNotification[] {
  return items
    .filter((i) => !OWN_SOURCE_PREFIXES.some((p) => i.id.startsWith(p)))
    .map((i) => ({
      id: `attention:${i.id}`,
      group: groupForAttention(i),
      snoozeId:
        attentionClassOf(i) === 'recommendation' && i.severity !== 'info'
          ? i.id
          : undefined,
      dismissKey: i.device?.dismissKey,
      severity: i.severity,
      title: i.title,
      detail: i.detail,
      href:
        i.target.kind === 'route' && i.id.startsWith('device:')
          ? `${i.target.to}?user_code=${encodeURIComponent(i.id.slice('device:'.length))}`
          : hrefForTarget(i.target),
    }))
}

export function buildNotifications(src: {
  failedDeploys?: FailedDeploy[]
  approvals?: DeployApprovalResource[]
  activity?: ActivityEvent[]
  attention?: AttentionItem[]
  previews?: PreviewEnvironment[]
  t?: (key: string, opts?: Record<string, string>) => string
}): ShellNotification[] {
  const out: ShellNotification[] = []
  out.push(...notificationsFromAttention(src.attention ?? []))
  for (const a of src.approvals ?? []) {
    out.push({
      id: `approval:${a.id}`,
      group: 'approvals',
      severity: 'warning',
      title: `${a.service_name} awaits approval`,
      detail: `Requested by ${a.requested_by_name || a.requested_by}`,
      href: '/approvals',
    })
  }
  for (const d of src.failedDeploys ?? []) {
    out.push({
      id: `deploy:${d.id}`,
      group: 'deploys',
      severity: 'critical',
      title: `Deploy of ${d.service_name} failed`,
      detail: formatAge(d.finished_at ?? d.started_at),
      href: `/deploy-events/${d.id}`,
    })
  }
  const t = src.t
  if (t) {
    for (const n of previewsNeedingYou(src.previews ?? [])) {
      const vars = {
        app: n.preview.app_name,
        number: String(n.preview.pr_number),
        branch: n.preview.branch,
      }
      const failed = n.kind === 'failed'
      out.push({
        id: n.id,
        group: failed ? 'deploys' : 'approvals',
        severity: failed ? 'critical' : 'warning',
        title: t(
          failed
            ? 'page.entry.previewFailedTitle'
            : 'page.entry.previewApprovalTitle',
          vars,
        ),
        detail: t('page.entry.previewDetail', vars),
        href: n.href,
      })
    }
  }
  for (const e of src.activity ?? []) {
    out.push({
      id: `system:${e.id}`,
      group: 'system',
      severity: e.severity,
      title: e.title,
      detail: e.detail,
      href: e.href,
    })
  }
  return out
}

export function groupNotifications(
  list: ShellNotification[],
): { group: NotificationGroup; label: string; items: ShellNotification[] }[] {
  return GROUP_ORDER.flatMap((group) => {
    const items = list.filter((n) => n.group === group)
    return items.length > 0
      ? [{ group, label: GROUP_LABELS[group], items }]
      : []
  })
}

export function unreadCount(
  list: ShellNotification[],
  read: ReadonlySet<string>,
): number {
  return list.filter((n) => n.group !== 'setup' && !read.has(n.id)).length
}

const MAX_READ_IDS = 200

export function markAllRead(
  read: ReadonlySet<string>,
  list: ShellNotification[],
): string[] {
  return [...new Set([...list.map((n) => n.id), ...read])].slice(
    0,
    MAX_READ_IDS,
  )
}
