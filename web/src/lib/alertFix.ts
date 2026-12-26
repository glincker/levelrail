import type { InboxEntry } from './inboxEntries'
import type { Ability } from '../types/token'
import { alertScope, isFiringAlert } from '../components/inbox/alertScope'

export type AlertFixLabelKey =
  'fixRestart' | 'fixDeploy' | 'fixCert' | 'fixNode' | 'fixAlerts'

export type AlertFix =
  | {
      kind: 'run'
      run: 'backupDatabase' | 'runTask'
      app: string
      ruleId: string
      destructive: false
      ability: Ability
    }
  | {
      kind: 'action'
      run: 'restartApp'
      app: string
      label: AlertFixLabelKey
      destructive: boolean
      ability: Ability
    }
  | {
      kind: 'link'
      to:
        | '/apps/$name/deploys'
        | '/domains/certificates'
        | '/nodes/$id'
        | '/alerts'
      params?: { name: string; id?: never } | { id: string; name?: never }
      label: AlertFixLabelKey
      destructive: false
      ability: null
    }

// Rule kinds where a restart is the usual remedy for a firing app alert.
const RESTART_KINDS = new Set(['crashloop', 'app_unhealthy'])
const BACKUP_KINDS = new Set([
  'backup_failed',
  'backup_missing',
  'database_backup_failing',
  'database_backup_missing',
  'database_backup_stale',
])
const NODE_KINDS = new Set([
  'node_offline',
  'node_disk_space',
  'node_cpu',
  'node_memory',
])

/** The one likely remedy for a firing alert, or null when the cause is unclear. */
export function alertFix(entry: InboxEntry): AlertFix | null {
  const kind = entry.ruleKind
  if (!kind || !isFiringAlert(entry)) return null
  if (kind === 'cert_expiry') {
    return {
      kind: 'link',
      to: '/domains/certificates',
      label: 'fixCert',
      destructive: false,
      ability: null,
    }
  }

  const scope = alertScope(entry)
  const resource = entry.groupKey?.split('|')[3]
  const restart = RESTART_KINDS.has(kind)
  if (restart || kind === 'deploy_failed') {
    const app = scope?.app
    if (resource === 'platform' && !app) {
      return {
        kind: 'link',
        to: '/alerts',
        label: 'fixAlerts',
        destructive: false,
        ability: null,
      }
    }
    if (!app || app.includes(':')) return null
    if (restart) {
      return {
        kind: 'action',
        run: 'restartApp',
        app,
        label: 'fixRestart',
        destructive: true,
        ability: 'write',
      }
    }
    return {
      kind: 'link',
      to: '/apps/$name/deploys',
      params: { name: app },
      label: 'fixDeploy',
      destructive: false,
      ability: null,
    }
  }
  const backup = BACKUP_KINDS.has(kind)
  if (backup || kind === 'scheduled_task_failure') {
    const app = scope?.app
    // Platform wide rules name no app, so their rule cannot be read.
    if (!scope || !app || app.includes(':')) return null
    return {
      kind: 'run',
      run: backup ? 'backupDatabase' : 'runTask',
      app,
      ruleId: scope.ruleId,
      destructive: false,
      ability: backup ? 'write:sensitive' : 'root',
    }
  }
  if (NODE_KINDS.has(kind) && scope?.node) {
    return {
      kind: 'link',
      to: '/nodes/$id',
      params: { id: scope.node },
      label: 'fixNode',
      destructive: false,
      ability: null,
    }
  }
  return null
}

// ref: 23bbeea37749
