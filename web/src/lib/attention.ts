import type { AppListEntry } from '../types/appDetail'
import type { NodeResource } from '../types/nodeDetail'
import type { CertificateStatus } from '../queries/certificates'
import type {
  DoctorAttentionReport,
  DoctorCheck,
} from '../queries/systemDoctor'
import type { IssueSilence } from '../queries/silences'
import type { DiskPressure } from './diskPressure'
import type { FailedDeploy } from '../queries/failedDeploys'
import type { AttentionFeedItem } from '../queries/attentionFeed'
import type { UpdateStatus } from '../queries/updates'
import { certExpiryLabel } from './certStatus'
import { formatAge, formatBytes } from './format'
import { nodeAgentAttentionItems } from './nodeAgentAttention'
import { translateShared } from './activeLocale'
import { statusText } from './statusText'

// A named certificate opens its domain; wildcards have no page of their own.
export function domainPath(name?: string): string {
  return name && !name.startsWith('*')
    ? `/domains/${encodeURIComponent(name)}`
    : '/domains'
}

// A database health row opens the database itself, not the system page.
function doctorTarget(
  check: Pick<DoctorCheck, 'code' | 'resources'>,
): AttentionTarget {
  const names = check.resources ?? []
  if (check.code !== 'database_alerts' || names.length === 0) {
    return { kind: 'system' }
  }
  const only = names.length === 1 ? names[0] : undefined
  return {
    kind: 'path',
    to: only ? `/databases/${encodeURIComponent(only)}` : '/databases',
  }
}

/** What the feed reads from a failing app, so the shell can load just that. */
export type FailingApp = Pick<AppListEntry, 'name' | 'status'>

// [current key, legacy key]. The Status page once saved silences under the
// check code, so both stay honoured while new ones use the name.
export function doctorSilenceKeys(
  check: Pick<DoctorCheck, 'name' | 'code'>,
): [string, string] {
  return [`doctor:${check.name}`, `doctor:${check.code}`]
}

// Same predicate shape, but an id also counts as silenced when one of its
// item's legacy ids is. Every list and count must go through this.
export function silencedWithLegacy(
  items: { id: string; legacyIds?: string[] }[],
  isSnoozed: (id: string) => boolean,
): (id: string) => boolean {
  const legacy = new Map(items.map((i) => [i.id, i.legacyIds ?? []]))
  return (id) =>
    isSnoozed(id) || (legacy.get(id) ?? []).some((l) => isSnoozed(l))
}

// Rewrites a legacy-keyed silence to its item's current id so lists that
// match by issue_key show it once.
export function canonicalSilences(
  items: { id: string; legacyIds?: string[] }[],
  silences: IssueSilence[],
): IssueSilence[] {
  const toCurrent = new Map<string, string>()
  for (const i of items)
    for (const l of i.legacyIds ?? []) toCurrent.set(l, i.id)
  return silences.map((s) => {
    const key = toCurrent.get(s.issue_key)
    return key ? { ...s, issue_key: key } : s
  })
}

export type AttentionSeverity = 'critical' | 'warning' | 'info'

// An incident is broken or about to break and needs action; a
// recommendation is setup or hardening advice. Only incidents reach the
// dashboard and the header chip.
export type AttentionClass = 'incident' | 'recommendation'

export type AttentionTarget =
  | { kind: 'app'; name: string }
  | { kind: 'deploy'; app: string; image: string; lastGoodImage?: string }
  | { kind: 'node'; id: string }
  | { kind: 'domain'; name?: string }
  | { kind: 'system' }
  | { kind: 'route'; to: '/settings/cli-access' | '/approvals' }
  | { kind: 'path'; to: string }

// What the Status page and the top banner need to label a CLI login and to
// let the operator dismiss it once it is no longer waiting.
export interface AttentionDeviceMeta {
  state: 'waiting' | 'expired' | 'denied' | 'approved'
  deviceName: string
  requesterIp: string
  at: string
  dismissKey?: string
  auditPath?: string
}

export interface AttentionItem {
  id: string
  // Server feed kind, used to pick a kind-specific icon.
  kind?: string
  severity: AttentionSeverity
  title: string
  detail: string
  target: AttentionTarget
  device?: AttentionDeviceMeta
  // Plain next step from the server feed, shown beside the link.
  action?: string
  // Missing means incident, the safe default for a new source.
  class?: AttentionClass
  // Older silence ids that still count for this item (saved before a key change).
  legacyIds?: string[]
  // Id of the item that reports this same failure.
  coveredBy?: string
  copy?: AttentionCopyMeta
  // Set when the server named the cause; the title already carries it.
  fix?: { label: string; to: string }
  // A failing scheduled task, for running it again in place.
  task?: { app: string; id: string; canRun: boolean }
}

// A data copy item: the failure in plain words, the raw error on request,
// and the key a dismissal is remembered under (one copy attempt).
export interface AttentionCopyMeta {
  state: 'failed' | 'stalled'
  hint?: string
  technical?: string
  // Server failure class (ssl, auth, dns...), the root cause a group shares.
  code?: string
  // The managed database the copy targets, for an in-place retry.
  database?: string
  dismissKey: string
}

export function attentionClassOf(item: AttentionItem): AttentionClass {
  return item.class ?? 'incident'
}

// Condition messages can be a whole error chain, so lists show the first line.
const MAX_DETAIL_LENGTH = 160

function briefLine(message: string): string {
  const line = message.trim().split('\n')[0] ?? ''
  return line.length > MAX_DETAIL_LENGTH
    ? `${line.slice(0, MAX_DETAIL_LENGTH)}...`
    : line
}

/** Drops repeats whose covering item is shown, so muting that one brings them back. */
export function dropCovered(
  items: AttentionItem[],
  isSnoozed: (id: string) => boolean,
): AttentionItem[] {
  const listed = new Set(items.map((i) => i.id))
  return items.filter(
    (i) => !i.coveredBy || !listed.has(i.coveredBy) || isSnoozed(i.coveredBy),
  )
}

/** Marks the data dir disk item when the local node's disk item says at least as much. */
export function coverDisk(
  items: AttentionItem[],
  feed: AttentionFeedItem[] = [],
): AttentionItem[] {
  return items.map((i) => {
    if (i.id !== 'disk') return i
    const node = feed.find(
      (f) =>
        f.kind === 'node_capacity' &&
        f.subject === 'local' &&
        f.params?.cause === 'disk' &&
        (f.severity === 'critical' || i.severity !== 'critical'),
    )
    return node ? { ...i, coveredBy: node.id } : i
  })
}

function tr(
  key: string,
  defaultValue: string,
  values?: Record<string, string>,
): string {
  return translateShared(`attentionList:${key}`, defaultValue, values)
}

export function buildAttentionItems({
  apps = [],
  nodes = [],
  certs = [],
  doctor,
  disk,
  failedDeploys = [],
  updates,
}: {
  apps?: FailingApp[]
  nodes?: NodeResource[]
  certs?: CertificateStatus[]
  doctor?: DoctorAttentionReport
  disk?: DiskPressure
  failedDeploys?: FailedDeploy[]
  updates?: UpdateStatus
}): AttentionItem[] {
  const items: AttentionItem[] = []

  if (disk && disk.level !== 'ok') {
    items.push({
      id: 'disk',
      severity: disk.level === 'critical' ? 'critical' : 'warning',
      title:
        disk.level === 'critical'
          ? tr('diskFull', 'Disk almost full')
          : tr('diskLow', 'Disk space is low'),
      detail: tr(
        'diskDetail',
        '{{free}} free ({{percent}}%), {{reclaimable}} reclaimable',
        {
          free: formatBytes(disk.freeBytes),
          percent: disk.freePercent.toFixed(1),
          reclaimable: formatBytes(disk.reclaimableBytes),
        },
      ),
      target: { kind: 'system' },
    })
  }

  for (const app of apps) {
    if (app.status.variant === 'destructive') {
      const { cause, fix, fix_target, message, label, reason } = app.status
      const sameDeploy = failedDeploys.some(
        (d) =>
          d.service_name === app.name &&
          ((!!reason && reason === d.reason) ||
            (!!message && !!d.error?.includes(message))),
      )
      items.push({
        coveredBy: sameDeploy ? `deploy:${app.name}` : undefined,
        id: `app:${app.name}`,
        severity: 'critical',
        title: cause ? `${app.name}: ${cause}` : app.name,
        detail:
          cause && message
            ? briefLine(message)
            : label === 'Attention needed'
              ? tr(
                  'conditionFailing',
                  'A health or deploy condition is failing. Open the app to see which one.',
                )
              : tr('statusLine', 'Status: {{status}}', {
                  status: statusText(label),
                }),
        target: { kind: 'app', name: app.name },
        fix: fix
          ? {
              label: fix,
              to: `/apps/${app.name}/${fix_target ?? 'overview'}`,
            }
          : undefined,
      })
    }
  }

  for (const d of failedDeploys) {
    items.push({
      id: `deploy:${d.service_name}`,
      severity: 'critical',
      title: tr('deployFailed', 'Deploy of {{app}} failed', {
        app: d.service_name,
      }),
      detail: tr('deployDetail', '{{error}} ({{age}})', {
        error: d.error || tr('noError', 'No error recorded'),
        age: formatAge(d.finished_at ?? d.started_at),
      }),
      target: {
        kind: 'deploy',
        app: d.service_name,
        image: d.image,
        lastGoodImage: d.last_good_image,
      },
    })
  }

  for (const node of nodes) {
    if (node.status === 'offline') {
      items.push({
        id: `node:${node.id}`,
        severity: 'critical',
        title: tr('nodeOffline', 'Node {{name}} is offline', {
          name: node.name,
        }),
        detail: node.last_seen_at
          ? tr('lastSeen', 'Last seen {{age}}', {
              age: formatAge(node.last_seen_at),
            })
          : tr('neverReported', 'Never reported in'),
        target: { kind: 'node', id: node.id },
      })
    }
    items.push(...nodeAgentAttentionItems(node))
  }

  for (const cert of certs) {
    if (cert.status === 'healthy' || cert.expiry_class !== 'incident') {
      continue
    }
    const expired = cert.status === 'expired'
    items.push({
      id: `cert:${cert.domain}`,
      severity: expired ? 'critical' : 'warning',
      title: expired
        ? tr('certExpired', 'Certificate for {{domain}} has expired', {
            domain: cert.domain,
          })
        : tr('certExpiring', 'Certificate for {{domain}} expires soon', {
            domain: cert.domain,
          }),
      detail: cert.acme_failure?.reason
        ? tr('lastCaError', '{{expiry}}. Last CA error: {{reason}}', {
            expiry: certExpiryLabel(cert.not_after),
            reason: cert.acme_failure.reason,
          })
        : certExpiryLabel(cert.not_after),
      target: { kind: 'domain', name: cert.domain },
    })
  }

  for (const check of doctor?.checks ?? []) {
    if (check.status === 'fail' || check.status === 'warn') {
      items.push({
        // Same id the Doctor page and the server silence count use.
        id: doctorSilenceKeys(check)[0],
        legacyIds: doctorSilenceKeys(check).slice(1),
        severity: check.status === 'fail' ? 'critical' : 'warning',
        title:
          check.status === 'fail'
            ? tr('failedCheck', 'Failed check: {{name}}', { name: check.name })
            : check.name,
        detail: check.message,
        target: doctorTarget(check),
        class:
          check.class ??
          (check.status === 'fail' ? 'incident' : 'recommendation'),
      })
    }
  }

  if (updates?.update_available) {
    items.push({
      id: 'update',
      severity: 'warning',
      title: tr('updateAvailable', 'A new version is available'),
      detail: updates.latest_version
        ? tr('updateDetail', '{{latest}} (running {{current}})', {
            latest: updates.latest_version,
            current: updates.current_version,
          })
        : tr('running', 'running {{current}}', {
            current: updates.current_version,
          }),
      target: { kind: 'system' },
      class: 'recommendation',
    })
  }

  return items.sort(
    (a, b) =>
      Number(b.severity === 'critical') - Number(a.severity === 'critical'),
  )
}
