import type { InboxEntry } from './inboxEntries'
import type { Ability } from '../types/token'
import { alertScope } from '../components/inbox/alertScope'

export type AlertFixLabelKey =
  'fixRestart' | 'fixDeploy' | 'fixCert' | 'fixNode'

export type AlertFix =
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
      to: '/apps/$name/deploys' | '/domains/certificates' | '/nodes/$id'
      params?: { name: string; id?: never } | { id: string; name?: never }
      label: AlertFixLabelKey
      destructive: false
      ability: null
    }

// Rule kinds where a restart is the usual remedy for a firing app alert.
const RESTART_KINDS = new Set(['crashloop', 'app_unhealthy'])
const NODE_KINDS = new Set([
  'node_offline',
  'node_disk_space',
  'node_cpu',
  'node_memory',
])

/** The one likely remedy for a firing alert, or null when the cause is unclear. */
export function alertFix(entry: InboxEntry): AlertFix | null {
  const scope = alertScope(entry)
  const kind = entry.ruleKind
  if (!scope || !kind) return null
  if (RESTART_KINDS.has(kind) && scope.app && !scope.app.includes(':')) {
    return {
      kind: 'action',
      run: 'restartApp',
      app: scope.app,
      label: 'fixRestart',
      destructive: true,
      ability: 'write',
    }
  }
  if (kind === 'deploy_failed' && scope.app && !scope.app.includes(':')) {
    return {
      kind: 'link',
      to: '/apps/$name/deploys',
      params: { name: scope.app },
      label: 'fixDeploy',
      destructive: false,
      ability: null,
    }
  }
  if (kind === 'cert_expiry') {
    return {
      kind: 'link',
      to: '/domains/certificates',
      label: 'fixCert',
      destructive: false,
      ability: null,
    }
  }
  if (NODE_KINDS.has(kind) && scope.node) {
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
