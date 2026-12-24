import type { FailedDeploy } from '../queries/failedDeploys'
import type { AttentionFeedItem } from '../queries/attentionFeed'
import type { InboxItem, InboxState } from '../queries/inbox'
import type { SelfUpgradeAttempt } from '../queries/selfUpgrade'
import type { SignInApprovalRequest } from '../queries/signIn'
import type { DeployApprovalResource } from '../types/deployApproval'
import type { PreviewEnvironment } from '../types/previewEnvironment'
import { previewsNeedingYou } from './previewAttention'

export type InboxKind = 'alert' | 'approval' | 'deploy' | 'upgrade'

export const INBOX_KINDS: InboxKind[] = [
  'alert',
  'approval',
  'deploy',
  'upgrade',
]

export type InboxAction =
  | { type: 'deployApproval'; approvalId: string }
  | { type: 'signIn'; approvalId: string }
  | {
      type: 'retryDeploy'
      app: string
      image: string
      lastGoodImage?: string
    }
  | { type: 'link'; to: string }

export interface InboxEntry {
  id: string
  kind: InboxKind
  severity: 'critical' | 'warning' | 'info'
  title: string
  detail: string
  at?: string
  href: string
  read: boolean
  archived: boolean
  deletable: boolean
  resolved: boolean
  groupKey?: string
  /** The alert rule kind, set for alert rows so a fix can be mapped. */
  ruleKind?: string
  action?: InboxAction
  // What the row's logo is drawn from; each is set only when the source has it.
  app?: string
  image?: string
  database?: string
}

export interface InboxSources {
  alerts?: InboxItem[]
  failedDeploys?: FailedDeploy[]
  approvals?: DeployApprovalResource[]
  signIns?: SignInApprovalRequest[]
  feed?: AttentionFeedItem[]
  upgrades?: SelfUpgradeAttempt[]
  previews?: PreviewEnvironment[]
  state?: InboxState
  t: (key: string, opts?: Record<string, string>) => string
}

// Feed kinds that belong in the inbox; ids match internal/attention's kind:subject.
const FEED_KINDS: Record<string, InboxKind> = {
  db_upgrade_failed: 'upgrade',
}

export function buildInboxEntries(src: InboxSources): InboxEntry[] {
  const read = new Set(src.state?.read_ids ?? [])
  const archived = new Set(src.state?.archived_ids ?? [])
  const out: InboxEntry[] = []
  const mark = (
    e: Omit<InboxEntry, 'read' | 'archived' | 'deletable' | 'resolved'> & {
      resolved?: boolean
    },
    isRead = false,
  ) =>
    out.push({
      ...e,
      resolved: e.resolved ?? false,
      read: isRead || read.has(e.id),
      archived: archived.has(e.id),
      deletable: e.kind === 'alert',
    })

  for (const a of src.alerts ?? []) {
    // Some platform-wide alerts record the resource sentinel as the app.
    const app =
      a.resource_id === 'platform' && a.app === a.resource_id
        ? undefined
        : a.app || undefined
    mark(
      {
        id: a.id,
        kind: 'alert',
        severity: a.severity ?? 'warning',
        title: `${a.rule_name} ${src.t(`event.${a.event}`)}`,
        detail: a.detail ?? '',
        at: a.at,
        href: app ? `/apps/${app}/alerts` : '/alerts',
        app,
        resolved: a.resolved,
        ruleKind: a.rule_kind,
        groupKey: [
          a.rule_id,
          app ?? '',
          a.node ?? '',
          a.resource_id ?? '',
          a.event,
        ].join('|'),
      },
      a.read,
    )
  }
  for (const a of src.approvals ?? []) {
    mark({
      id: `approval:${a.id}`,
      kind: 'approval',
      severity: 'warning',
      title: src.t('page.entry.approvalTitle', { app: a.service_name }),
      detail: src.t('page.entry.approvalDetail', {
        action: a.action,
        image: a.image,
        who: a.requested_by_name || a.requested_by,
      }),
      at: a.created_at,
      href: '/approvals',
      app: a.service_name,
      image: a.image,
      action: { type: 'deployApproval', approvalId: a.id },
    })
  }
  for (const s of src.signIns ?? []) {
    mark({
      id: `signin:${s.id}`,
      kind: 'approval',
      severity: 'warning',
      title: src.t('page.entry.signInTitle', { ip: s.requester_ip }),
      detail: s.user_agent,
      at: s.created_at,
      href: '/security',
      action: { type: 'signIn', approvalId: s.id },
    })
  }
  for (const d of src.failedDeploys ?? []) {
    mark({
      id: `deploy:${d.id}`,
      kind: 'deploy',
      severity: 'critical',
      title: src.t('page.entry.deployTitle', { app: d.service_name }),
      detail: d.error ?? '',
      at: d.finished_at ?? d.started_at,
      href: `/apps/${d.service_name}/deploys`,
      app: d.service_name,
      image: d.image,
      action: d.image
        ? {
            type: 'retryDeploy',
            app: d.service_name,
            image: d.image,
            lastGoodImage: d.last_good_image,
          }
        : { type: 'link', to: `/apps/${d.service_name}/deploys` },
    })
  }
  for (const n of previewsNeedingYou(src.previews ?? [])) {
    const vars = {
      app: n.preview.app_name,
      number: String(n.preview.pr_number),
      branch: n.preview.branch,
    }
    const failed = n.kind === 'failed'
    mark({
      id: n.id,
      kind: failed ? 'deploy' : 'approval',
      severity: failed ? 'critical' : 'warning',
      title: src.t(
        failed
          ? 'page.entry.previewFailedTitle'
          : 'page.entry.previewApprovalTitle',
        vars,
      ),
      detail: src.t('page.entry.previewDetail', vars),
      at: n.preview.updated_at,
      href: n.href,
      app: n.preview.app_name,
      action: { type: 'link', to: n.href },
    })
  }
  for (const u of src.upgrades ?? []) {
    if (u.outcome !== 'succeeded') continue
    mark({
      id: `upgrade:${u.id}`,
      kind: 'upgrade',
      severity: 'info',
      title: src.t('page.entry.upgradeSucceeded', { version: u.to_version }),
      detail: src.t('page.entry.upgradeDetail', {
        from: u.from_version,
        to: u.to_version,
      }),
      at: u.finished_at || u.started_at,
      href: '/settings/updates',
      resolved: true,
      action: { type: 'link', to: '/settings/updates' },
    })
  }
  for (const f of src.feed ?? []) {
    const kind = FEED_KINDS[f.kind]
    if (!kind) continue
    mark({
      id: f.id,
      kind,
      severity: f.severity,
      title: f.title,
      detail: f.detail,
      href: f.link,
      database: f.kind === 'db_upgrade_failed' ? f.subject : undefined,
      action: { type: 'link', to: f.link },
    })
  }
  return out.sort((a, b) => (b.at ?? '').localeCompare(a.at ?? ''))
}

export interface InboxFilters {
  unreadOnly: boolean
  kind: InboxKind | 'all'
  archived: boolean
}

export function filterInboxEntries(
  entries: InboxEntry[],
  f: InboxFilters,
): InboxEntry[] {
  return entries.filter(
    (e) =>
      e.archived === f.archived &&
      (!f.unreadOnly || !e.read) &&
      (f.kind === 'all' || e.kind === f.kind),
  )
}

export function inboxUnread(entries: InboxEntry[]): number {
  return entries.filter((e) => !e.read && !e.archived).length
}
