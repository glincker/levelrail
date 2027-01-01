import { formatDateTime } from '@/lib/formatDate'
import type { TFunction } from 'i18next'
import type { CertificateStatus } from '../queries/certificates'
import type {
  DeviceActivityItem,
  DeviceAuthRequest,
} from '../queries/deviceAuth'
import { announcementPlainText } from './announcementMarkdown'
import type { AttentionFeedItem } from '../queries/attentionFeed'
import type { DeployApprovalResource } from '../types/deployApproval'
import type { NodeResource } from '../types/nodeDetail'
import type { AttentionItem } from './attention'
import { failureCopy } from './attentionFailureCopy'
import {
  formatCountdown,
  liveDeviceRequests,
  msUntilExpiry,
  requesterLabel,
} from './deviceLogin'

type AttentionT = TFunction<'attention'>

// Items that wait on a person or an operator action and were previously
// only visible if you went looking: CLI logins, deploy approvals, stalled
// certificate renewals and nodes that joined but never connected.
export function buildWaitingItems({
  deviceLogins,
  resolvedLogins = [],
  approvals = [],
  certs = [],
  nodes = [],
  feed = [],
  now,
  t,
}: {
  deviceLogins?: DeviceAuthRequest[]
  resolvedLogins?: DeviceActivityItem[]
  approvals?: DeployApprovalResource[]
  certs?: CertificateStatus[]
  nodes?: NodeResource[]
  feed?: AttentionFeedItem[]
  now: number
  t: AttentionT
}): AttentionItem[] {
  const items: AttentionItem[] = []

  for (const r of liveDeviceRequests(deviceLogins, now)) {
    items.push({
      id: `device:${r.user_code}`,
      severity: 'warning',
      title: t('items.deviceLoginTitle', {
        name: requesterLabel(r) || t('deviceLogin.unknownDevice'),
      }),
      detail: t('items.deviceLoginDetail', {
        time: formatCountdown(msUntilExpiry(r, now)),
      }),
      target: { kind: 'route', to: '/settings/cli-access' },
      device: {
        state: 'waiting',
        deviceName: requesterLabel(r),
        requesterIp: r.requester_ip,
        at: r.created_at,
      },
    })
  }

  items.push(...resolvedLoginItems(resolvedLogins, t))

  for (const a of approvals) {
    items.push({
      id: `approval:${a.id}`,
      severity: 'warning',
      title: t('items.approvalTitle', { service: a.service_name }),
      detail: t('items.approvalDetail', {
        who: a.requested_by_name || a.requested_by,
      }),
      target: { kind: 'route', to: '/approvals' },
    })
  }

  for (const c of certs) {
    if (
      c.renewal !== 'stalled' ||
      c.status === 'expired' ||
      c.expiry_class !== 'incident'
    ) {
      continue
    }
    const date = c.not_after.slice(0, 10)
    const reason = c.acme_failure?.reason
    items.push({
      id: `cert-renewal:${c.domain}`,
      severity: 'warning',
      title: t('items.certRenewalTitle', { domain: c.domain }),
      detail: reason
        ? t('items.certRenewalFailure', { date, reason })
        : t('items.certRenewalDetail', { date }),
      target: { kind: 'domain', name: c.domain },
    })
  }

  for (const n of nodes) {
    const reenroll = reenrollItem(n, now, t)
    if (reenroll) items.push(reenroll)
    if (n.status_reason === 'enrolled_never_connected') {
      items.push({
        id: `node-enroll:${n.id}`,
        severity: 'warning',
        title: t('items.nodeEnrollTitle', { name: n.name }),
        detail: t('items.nodeEnrollDetail'),
        target: { kind: 'node', id: n.id },
      })
    }
  }

  items.push(...feedItems(feed, t))

  return items
}

const DAY_MS = 24 * 60 * 60 * 1000

// A node whose key an early beta made on the control plane. Severity
// follows the time left, mirroring internal/attention's nodeReenrollItem.
function reenrollItem(
  n: NodeResource,
  now: number,
  t: AttentionT,
): AttentionItem | null {
  const cert = n.cert
  if (!cert || cert.key_origin !== 'reenroll_required') return null
  const left = cert.not_after ? Date.parse(cert.not_after) - now : Infinity
  const date = shortDate(cert.not_after)
  let severity: AttentionItem['severity'] = 'info'
  if (left <= cert.critical_days * DAY_MS) severity = 'critical'
  else if (left <= cert.warning_days * DAY_MS) severity = 'warning'
  return {
    id: `node_reenroll:${n.id}`,
    severity,
    title: t('items.nodeReenrollTitle', { name: n.name }),
    detail:
      left <= 0
        ? t('items.nodeReenrollExpired', { date })
        : t('items.nodeReenrollDetail', { date }),
    target: { kind: 'path', to: `/nodes/${n.id}?reenroll=1` },
    class: severity === 'info' ? 'recommendation' : 'incident',
  }
}

// Expired and denied CLI logins stay visible for the server's window as
// informational items until the operator dismisses them. Approved ones
// need no action, so they only appear in the audit log.
function resolvedLoginItems(
  logins: DeviceActivityItem[],
  t: AttentionT,
): AttentionItem[] {
  const out: AttentionItem[] = []
  for (const l of logins) {
    if (l.dismissed || (l.state !== 'expired' && l.state !== 'denied')) {
      continue
    }
    const name = l.client_name || t('deviceLogin.unknownDevice')
    out.push({
      id: `device-resolved:${l.id}:${l.state}`,
      severity: 'info',
      title:
        l.state === 'expired'
          ? t('items.deviceExpiredTitle', { name })
          : t('items.deviceDeniedTitle', { name }),
      detail:
        l.state === 'expired'
          ? t('items.deviceExpiredDetail')
          : t('items.deviceDeniedDetail'),
      target: { kind: 'route', to: '/settings/cli-access' },
      device: {
        state: l.state,
        deviceName: name,
        requesterIp: l.requester_ip,
        at: l.expires_at,
        dismissKey: l.item_key,
        auditPath: l.audit_path,
      },
    })
  }
  return out
}

function shortDate(iso: string | undefined): string {
  return iso ? iso.slice(0, 10) : ''
}

// One i18n pair per feed kind, so a new server source shows its own copy
// and falls back to the server's English line when a key is missing.
function feedItems(feed: AttentionFeedItem[], t: AttentionT): AttentionItem[] {
  return feed.map((f) => {
    const p = f.params ?? {}
    const name = p.name ?? f.subject
    const base = {
      id: f.id,
      kind: f.kind,
      severity: f.severity,
      action: f.action,
      class: f.class,
      target: { kind: 'path', to: f.link } as const,
    }
    switch (f.kind) {
      case 'token_expiring':
      case 'token_expired':
      case 'token_expired_in_use':
        return { ...base, ...tokenCopy(f, p, name, t) }
      case 'announcement':
        return {
          ...base,
          title: f.title || f.subject,
          detail: announcementPlainText(f.detail),
        }
      case 'git_connection_reauth':
        return {
          ...base,
          title: t('items.gitReauthTitle', { name }),
          detail: t('items.gitReauthDetail'),
        }
      case 'token_grace_sweep_failing':
        return {
          ...base,
          title: t('items.tokenGraceSweepTitle'),
          detail: t('items.tokenGraceSweepDetail'),
        }
      case 'git_token_expiring':
        return {
          ...base,
          title: t('items.gitTokenExpiringTitle', { name }),
          detail: p.at
            ? t('items.gitTokenExpiringDetail', { date: shortDate(p.at) })
            : f.detail,
        }
      case 'scheduled_task_failing':
        return {
          ...base,
          title: t('items.taskFailingTitle', { name: p.app ?? f.subject }),
          detail: t('items.taskFailingDetail', {
            task: p.name ?? '',
            count: Number.parseInt(p.failures ?? '1', 10) || 1,
          }),
          task: {
            app: p.app ?? f.subject,
            id: p.task_id ?? '',
            canRun: p.can_run === 'true',
          },
        }
      case 'backup_target_failing':
        return {
          ...base,
          title: t('items.backupTargetTitle', { name }),
          detail: t('items.backupTargetDetail'),
        }
      case 'notification_channel_failing':
        return {
          ...base,
          title: t('items.channelFailingTitle', { name }),
          detail: t('items.channelFailingDetail', {
            count: Number.parseInt(p.count ?? '1', 10) || 1,
          }),
        }
      case 'pipeline_approval':
        return {
          ...base,
          title: t('items.pipelineApprovalTitle', { name }),
          detail: t('items.pipelineApprovalDetail', {
            pipeline: p.pipeline ?? '',
            number: p.number ?? '',
          }),
        }
      case 'service_backup_failed':
      case 'database_major_upgrade_failed':
      case 'event_webhook_dead':
      case 'webhook_rejected':
        return { ...base, ...failureCopy(f.kind, f.subject, p, t) }
      case 'webhook_silent':
        return {
          ...base,
          title: t('items.webhookSilentTitle', { name: p.app ?? f.subject }),
          detail: t('items.webhookSilentDetail'),
        }
      case 'lb_backend_down':
        return {
          ...base,
          title: t('items.lbBackendDownTitle', { name: p.app ?? f.subject }),
          detail: f.detail,
        }
      case 'restore_failed':
        return {
          ...base,
          title: t('items.restoreFailedTitle', { name }),
          detail: f.detail,
        }
      case 'move_failed':
        return {
          ...base,
          title: t('items.moveFailedTitle', { name }),
          detail: f.detail,
        }
      case 'redis_memory_high':
        return {
          ...base,
          title: t('items.redisMemoryTitle', {
            name: p.database ?? f.subject,
          }),
          detail: f.detail,
        }
      case 'reclaim_limit_oom':
        return {
          ...base,
          title: t('items.reclaimOomTitle', { name: p.app ?? f.subject }),
          detail: t('items.reclaimOomDetail'),
        }
      case 'sandbox_expiring':
        return {
          ...base,
          title: t('items.sandboxExpiringTitle', { name }),
          detail: p.at
            ? t('items.sandboxExpiringDetail', {
                at: formatDateTime(new Date(p.at)),
              })
            : f.detail,
        }
      case 'webhook_inbox_expiring':
        return {
          ...base,
          title: t('items.webhookExpiringTitle', {
            name: p.app ?? f.subject,
            count: Number.parseInt(p.count ?? '1', 10) || 1,
          }),
          detail: p.at
            ? t('items.webhookExpiringDetail', {
                at: formatDateTime(new Date(p.at)),
              })
            : f.detail,
        }
      case 'database_params_staged': {
        return {
          ...base,
          title: t('items.paramsStagedTitle', {
            name: p.database ?? f.subject,
          }),
          detail: p.at
            ? t('items.paramsStagedDetail', { date: shortDate(p.at) })
            : f.detail,
        }
      }
      case 'plugin_down':
        return {
          ...base,
          title: t('items.pluginDownTitle', { name }),
          detail: t('items.pluginDownDetail'),
        }
      case 'plugin_key_untrusted':
        return {
          ...base,
          title: t('items.pluginKeyTitle', { name }),
          detail: t('items.pluginKeyDetail'),
        }
      case 'plugin_source_failing':
        return {
          ...base,
          title: t('items.pluginSourceTitle', { name }),
          detail: p.saved_at
            ? t('items.pluginSourceSavedDetail', {
                at: formatDateTime(new Date(p.saved_at)),
              })
            : t('items.pluginSourceDetail'),
        }
      case 'plugin_updates':
        return {
          ...base,
          title: t('items.pluginUpdatesTitle'),
          detail: t('items.pluginUpdatesDetail', { names: p.names ?? '' }),
        }
      case 'db_password_rotation':
        return {
          ...base,
          title: t('items.dbRotationTitle', { name }),
          detail: t(`items.dbRotation.${p.reason ?? 'failed'}`, {
            defaultValue: f.detail,
          }),
        }
      case 'sql_schedule_paused':
        return {
          ...base,
          title: t('items.sqlPausedTitle', { database: p.database ?? '' }),
          detail:
            p.reason === 'unsure'
              ? t('items.sqlPausedUnsure', { name })
              : t('items.sqlPausedAccess', { name }),
        }
      case 'sql_schedule_failing':
        return {
          ...base,
          title: t('items.sqlFailingTitle', { database: p.database ?? '' }),
          detail: t('items.sqlFailingDetail', {
            name,
            count: Number.parseInt(p.failures ?? '1', 10) || 1,
          }),
        }
      case 'data_copy':
        return {
          ...base,
          title:
            p.state === 'failed'
              ? t('items.dataCopyFailedTitle', { name })
              : t('items.dataCopyStalledTitle', { name }),
          detail: p.reason
            ? t('items.dataCopyReason', { reason: p.reason })
            : f.detail,
          copy: {
            state: p.state === 'failed' ? 'failed' : 'stalled',
            hint: p.hint,
            technical: p.technical,
            code: p.code,
            database: name,
            dismissKey: f.id,
          },
        }
      case 'backup_overdue':
        return {
          ...base,
          title: t('items.backupOverdueTitle', { name }),
          detail: p.since
            ? t('items.backupOverdueDetail', { date: shortDate(p.since) })
            : f.detail,
        }
      case 'cloud_drive_reconnect':
        return {
          ...base,
          title: t('items.cloudReconnectTitle', { name }),
          detail: t('items.cloudReconnectDetail'),
        }
      case 'backup_retention_removed':
        return {
          ...base,
          title: t('items.retentionRemovedTitle', {
            name,
            count: Number.parseInt(p.count ?? '1', 10) || 1,
          }),
          detail: [
            p.daily || p.weekly || p.monthly
              ? t('items.retentionTiers', {
                  daily: p.daily ?? '0',
                  weekly: p.weekly ?? '0',
                  monthly: p.monthly ?? '0',
                })
              : '',
            p.keep ? t('items.retentionKeep', { keep: p.keep }) : '',
            p.before
              ? t('items.retentionBefore', { date: shortDate(p.before) })
              : '',
          ]
            .filter(Boolean)
            .join(' '),
        }
      case 'invites':
        return {
          ...base,
          title: t('items.invitesTitle'),
          detail: t('items.invitesDetail', {
            pending: p.pending ?? '0',
            expired: p.expired ?? '0',
          }),
        }
      case 'login_code':
        return {
          ...base,
          title: t('items.loginCodeTitle', {
            ip: p.ip ?? f.subject,
            count: Number.parseInt(p.count ?? '1', 10) || 1,
          }),
          detail: t('items.loginCodeDetail', { agent: p.user_agent ?? '' }),
        }
      case 'login_approval':
        return {
          ...base,
          title: t('items.loginApprovalTitle', { ip: p.ip ?? f.subject }),
          detail: t('items.loginApprovalDetail', { agent: p.user_agent ?? '' }),
        }
      case 'login_anomaly':
        return {
          ...base,
          title: t('items.loginAnomalyTitle', {
            count: p.count ?? '',
            subject: p.subject ?? f.subject,
          }),
          detail: t('items.loginAnomalyDetail'),
        }
      case 'account_flagged':
        return {
          ...base,
          title: t('items.accountFlaggedTitle', { name }),
          detail: t('items.accountFlaggedDetail'),
        }
      case 'token_unused':
        return {
          ...base,
          title: t('items.tokenUnusedTitle', { name }),
          detail: t('items.tokenUnusedDetail', { date: shortDate(p.at) }),
        }
      case 'db_security_updates':
        return {
          ...base,
          title: t('items.dbSecurityTitle', {
            count: Number.parseInt(p.count ?? '1', 10) || 1,
          }),
          detail: t('items.dbSecurityDetail', { names: p.names ?? '' }),
        }
      case 'db_eol':
        return {
          ...base,
          title: t('items.dbEolTitle', { name }),
          detail: t('items.dbEolDetail', {
            engine: p.engine ?? '',
            version: p.version ?? '',
            eol: shortDate(p.eol),
          }),
        }
      case 'resource_advice':
        return p.count
          ? {
              ...base,
              title: t('items.resourceAdviceSummaryTitle', {
                count: Number.parseInt(p.count, 10) || 1,
              }),
              detail: t('items.resourceAdviceSummaryDetail'),
            }
          : { ...base, title: f.title || f.subject, detail: f.detail }
      case 'db_upgrade_failed':
        return {
          ...base,
          title: t('items.dbUpgradeFailedTitle', { name }),
          detail: t('items.dbUpgradeFailedDetail', { reason: p.reason ?? '' }),
        }
      case 'docker_guard':
        return { ...base, ...dockerGuardCopy(p, t) }
      case 'host_pressure':
        return {
          ...base,
          title: t(
            p.state === 'critical'
              ? 'items.hostPressureCriticalTitle'
              : 'items.hostPressureWarnTitle',
          ),
          detail: f.detail,
        }
      case 'deploy_interrupted':
        return {
          ...base,
          title: t('items.interruptedTitle', { name: p.app ?? f.subject }),
          detail: t('items.interruptedDetail'),
        }
      case 'build_queue_paused':
        return {
          ...base,
          title: t(
            p.state === 'draining'
              ? 'items.buildQueueDrainingTitle'
              : 'items.buildQueuePausedTitle',
          ),
          detail: f.detail,
        }
      case 'unclean_restart': {
        const count = Number.parseInt(p.count ?? '1', 10) || 1
        const detail = t('items.uncleanRestartDetail', { count })
        return {
          ...base,
          title: t('items.uncleanRestartTitle'),
          detail:
            p.oom_likely === 'true'
              ? `${detail} ${t('items.uncleanRestartOom')}`
              : detail,
        }
      }
      case 'backup_paused':
        return {
          ...base,
          title: t('items.backupPausedTitle', { name: f.subject }),
          detail: p.since
            ? t('items.backupPausedSince', { date: shortDate(p.since) })
            : t('items.backupPausedNever'),
        }
      case 'monitor_paused':
        return {
          ...base,
          title: t('items.monitorPausedTitle', { name }),
          detail: t('items.monitorPausedDetail', { date: shortDate(p.since) }),
        }
      case 'task_disabled': {
        const task = { task: name, date: shortDate(p.since) }
        return {
          ...base,
          title: t('items.taskDisabledTitle', { name: p.app ?? f.subject }),
          detail:
            p.ran === 'true'
              ? t('items.taskDisabledDetail', task)
              : t('items.taskDisabledNever', task),
        }
      }
      default:
        return { ...base, title: f.title || f.subject, detail: f.detail }
    }
  })
}

const TOKEN_LIST_SHOWN = 5

// The server folds token expiry into one row per kind with `count` and
// `names` (internal/api/attention_tokens.go). A row with a single `name`
// and `at` is the older per-token shape and keeps its dated copy.
function tokenCopy(
  f: AttentionFeedItem,
  p: Record<string, string>,
  name: string,
  t: AttentionT,
): { title: string; detail: string } {
  const expired = f.kind === 'token_expired'
  if (p.names === undefined) {
    return expired
      ? {
          title: t('items.tokenExpiredTitle', { name }),
          detail: t('items.tokenExpiredDetail', { date: shortDate(p.at) }),
        }
      : {
          title: t('items.tokenExpiringTitle', { name }),
          detail: t('items.tokenExpiringDetail', { date: shortDate(p.at) }),
        }
  }
  const all = p.names.split(',').filter(Boolean)
  const count = Number.parseInt(p.count ?? '', 10) || all.length || 1
  const shown = all.slice(0, TOKEN_LIST_SHOWN).join(', ')
  const more = count - Math.min(all.length, TOKEN_LIST_SHOWN)
  const names = more > 0 ? `${shown} +${more}` : shown
  const label = all[0] ?? name
  const single = count === 1
  if (f.kind === 'token_expired_in_use') {
    return {
      title: single
        ? t('items.tokenExpiredInUseTitle', { name: label })
        : t('items.tokensExpiredInUseTitle', { count }),
      detail: t('items.tokenGroupExpiredInUseDetail', { names }),
    }
  }
  if (expired) {
    return {
      title: single
        ? t('items.tokenExpiredTitle', { name: label })
        : t('items.tokensExpiredTitle', { count }),
      detail: t('items.tokenGroupExpiredDetail', { names }),
    }
  }
  return {
    title: single
      ? t('items.tokenExpiringTitle', { name: label })
      : t('items.tokensExpiringTitle', { count }),
    detail: t('items.tokenGroupExpiringDetail', { names }),
  }
}

// The guard item has four shapes: a host-level audit finding, a plain audit
// finding, the all-clear offer and an enforce-mode denial.
function dockerGuardCopy(
  p: Record<string, string>,
  t: AttentionT,
): { title: string; detail: string } {
  const count = Number.parseInt(p.would_deny ?? '0', 10) || 0
  const window = p.window ?? ''
  if (p.mode === 'enforce') {
    return {
      title: t('items.dockerGuardDeniedTitle', {
        count: Number.parseInt(p.denied ?? '0', 10) || 0,
      }),
      detail: t('items.dockerGuardDeniedDetail', { rule: p.top_rule ?? '' }),
    }
  }
  if (count === 0) {
    return {
      title: t('items.dockerGuardReadyTitle'),
      detail: t('items.dockerGuardReadyDetail', { window }),
    }
  }
  if (p.risk === 'high') {
    const more = Number.parseInt(p.more ?? '0', 10) || 0
    const detail = t('items.dockerGuardHighDetail', {
      rule: p.top_rule ?? '',
      date: shortDate(p.last_seen),
      window,
    })
    return {
      title: t('items.dockerGuardHighTitle'),
      detail:
        more > 0
          ? `${detail} ${t('items.dockerGuardMore', { count: more })}`
          : detail,
    }
  }
  return {
    title: t('items.dockerGuardWouldDenyTitle', { count }),
    detail: t('items.dockerGuardWouldDenyDetail', {
      rule: p.top_rule ?? '',
      date: shortDate(p.last_seen),
      window,
    }),
  }
}

const WAITING_ID_PREFIXES = [
  'device:',
  'approval:',
  'login_code:',
  'login_approval:',
]

// Critical first, then items waiting on a person ahead of the rest. The
// sort is stable, so ties keep their source order.
export function rankAttentionItems(items: AttentionItem[]): AttentionItem[] {
  const waits = (i: AttentionItem) =>
    WAITING_ID_PREFIXES.some((p) => i.id.startsWith(p)) ? 0 : 1
  const rank = (i: AttentionItem) =>
    i.severity === 'critical' ? 0 : i.severity === 'info' ? 2 : 1
  return [...items].sort((a, b) => rank(a) - rank(b) || waits(a) - waits(b))
}
