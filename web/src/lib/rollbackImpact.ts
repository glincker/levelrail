import type { DeployCompare } from '../types/deployCompare'

export interface RollbackFieldChange {
  field: string
  now: string
  after: string
}

export interface RollbackImpact {
  image: { now: string; after: string } | null
  configRestored: boolean
  restored: RollbackFieldChange[]
  keptFields: string[]
  envDropped: string[]
  envRestored: string[]
  envReverted: string[]
}

// Mirrors internal/deploy RestoreSnapshot: these snapshot fields are put back by a rollback.
const RESTORED_PREFIXES = [
  'port',
  'strategy',
  'replicas',
  'labels',
  'resources.',
  'health.',
]
// Domains, volumes and host ports stay current because rolling them back can cut traffic or data.
const KEPT_FIELDS = ['domains', 'volumes', 'host_port', 'bind_address']

function isRestored(field: string): boolean {
  return RESTORED_PREFIXES.some((p) =>
    p.endsWith('.') ? field.startsWith(p) : field === p,
  )
}

// Mirrors snapshotRecorded: an attempt from before snapshots restores no config.
function snapshotRecorded(side: DeployCompare['from']): boolean {
  return (
    (side.env?.length ?? 0) > 0 ||
    Boolean(side.port) ||
    Boolean(side.health) ||
    Boolean(side.replicas) ||
    Boolean(side.strategy) ||
    Boolean(side.resources)
  )
}

/** rollbackImpact reads a compare of (target, current) as what a rollback to target would change on the live app. */
export function rollbackImpact(compare: DeployCompare): RollbackImpact {
  const configRestored = snapshotRecorded(compare.from)
  const changes = compare.changes ?? []
  const imageChange = changes.find((c) => c.field === 'image')
  const envChanges = configRestored ? (compare.env_changes ?? []) : []
  // Only literal keys are rewritten; secret and database refs stay as they are now.
  const literal = envChanges.filter((c) => c.kind === 'literal')
  return {
    image: imageChange
      ? { now: imageChange.to, after: imageChange.from }
      : null,
    configRestored,
    restored: configRestored
      ? changes
          .filter((c) => isRestored(c.field))
          .map((c) => ({ field: c.field, now: c.to, after: c.from }))
      : [],
    keptFields: changes
      .map((c) => c.field)
      .filter((f) => KEPT_FIELDS.includes(f)),
    envDropped: literal.filter((c) => c.status === 'added').map((c) => c.key),
    envRestored: literal
      .filter((c) => c.status === 'removed')
      .map((c) => c.key),
    envReverted: literal
      .filter((c) => c.status === 'changed')
      .map((c) => c.key),
  }
}
