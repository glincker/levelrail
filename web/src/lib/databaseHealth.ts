import type { ReconcileCondition } from '../types/deploy'
import type { DatabaseResource } from '../types/databaseDetail'

export type HealthState =
  'healthy' | 'settingUp' | 'asleep' | 'stopped' | 'attention' | 'unknown'
export type PrimaryAction = 'connect' | 'start' | 'wake' | 'logs' | null

export interface DatabaseHealth {
  state: HealthState
  action: PrimaryAction
}

/** One operator-facing state derived only from fields the API already returns. */
export function databaseHealth(
  db: Pick<DatabaseResource, 'provision_state' | 'suspended' | 'sleeping'>,
  conditions: ReconcileCondition[],
): DatabaseHealth {
  if (db.provision_state === 'failed') {
    return { state: 'attention', action: 'logs' }
  }
  if (db.provision_state === 'pending') {
    return { state: 'settingUp', action: null }
  }
  if (db.sleeping) return { state: 'asleep', action: 'wake' }
  if (db.suspended) return { state: 'stopped', action: 'start' }
  if (conditions.some((c) => c.Status === 'False')) {
    return { state: 'attention', action: 'logs' }
  }
  // No conditions proves nothing either way.
  if (conditions.length === 0) return { state: 'unknown', action: null }
  if (conditions.some((c) => c.Status !== 'True')) {
    return { state: 'settingUp', action: null }
  }
  return { state: 'healthy', action: 'connect' }
}

/** The most recent condition transition; the API records no actor for databases. */
export function lastDatabaseChange(
  conditions: ReconcileCondition[],
): ReconcileCondition | undefined {
  // Go's zero time parses to a negative value and means never set.
  const at = (c: ReconcileCondition) => Date.parse(c.LastTransitionTime)
  return conditions.filter((c) => at(c) > 0).sort((a, b) => at(b) - at(a))[0]
}
