// What one server's settings would change on another. Mirrors `nodes copy-settings`:
// nothing that exists only on the target is removed.
import type { NodeReservation } from '../../queries/nodeReservations'
import type { NodeThresholdValues } from '../../queries/nodeThresholds'
import type { NodeTaint } from '../../types/nodeMoves'

export interface CopyableSettings {
  labels: Record<string, string>
  thresholds: NodeThresholdValues
  reservations: NodeReservation[]
  taints: NodeTaint[]
}

export type CopySection = 'labels' | 'thresholds' | 'reservations' | 'taints'
export type CopySkip = 'machine' | 'autoscale' | 'pool' | 'noExecute'

export interface CopyRow {
  section: CopySection
  name: string
  before: string | null
  after: string
  skip?: CopySkip
}

export interface CopyPlan {
  rows: CopyRow[]
  // The full values to send, only for sections that change.
  labels?: Record<string, string>
  thresholds?: NodeThresholdValues
  reservations: NodeReservation[]
  taints?: NodeTaint[]
}

// Labels that describe or identify one machine.
const MACHINE_LABELS = new Set([
  'region',
  'zone',
  'provider',
  'cloud',
  'arch',
  'os',
  'hostname',
  'host',
  'gpu',
  'name',
  'ip',
  'address',
  'instance-id',
  'builder.owner',
  'builder.team',
  'build_runner',
])
// Opts a server into being destroyed when idle, so it is never copied.
const AUTOSCALE_LABEL = 'autoscale'
const POOL_LABEL = 'pool'
const POOL_UNTRUSTED = 'untrusted'

const THRESHOLD_KEYS = [
  'cpu_percent',
  'memory_percent',
  'disk_percent',
] as const

export const reservationText = (r: NodeReservation) =>
  `${r.cpu_milli}/${r.memory_bytes}`

function labelSkip(
  name: string,
  current: string | undefined,
): CopySkip | undefined {
  if (MACHINE_LABELS.has(name)) return 'machine'
  if (name === AUTOSCALE_LABEL) return 'autoscale'
  // A server that ran untrusted pipelines never moves to trusted builds this way.
  if (name === POOL_LABEL && current === POOL_UNTRUSTED) return 'pool'
  return undefined
}

export function planCopy(
  source: CopyableSettings,
  target: CopyableSettings,
  opts: { includeTaints: boolean; targetBusy: boolean },
): CopyPlan {
  const plan: CopyPlan = { rows: [], reservations: [] }

  const labels = { ...target.labels }
  for (const [name, value] of Object.entries(source.labels).sort()) {
    const current = target.labels[name]
    if (current === value) continue
    const skip = labelSkip(name, current)
    plan.rows.push({
      section: 'labels',
      name,
      before: current ?? null,
      after: value,
      skip,
    })
    if (!skip) {
      labels[name] = value
      plan.labels = labels
    }
  }

  const thresholds = { ...target.thresholds }
  for (const key of THRESHOLD_KEYS) {
    const value = source.thresholds[key]
    const current = target.thresholds[key]
    if (value === null || value === current) continue
    plan.rows.push({
      section: 'thresholds',
      name: key,
      before: current === null ? null : String(current),
      after: String(value),
    })
    thresholds[key] = value
    plan.thresholds = thresholds
  }

  for (const r of source.reservations) {
    const current = target.reservations.find((x) => x.purpose === r.purpose)
    const before = current ? reservationText(current) : null
    if (before === reservationText(r)) continue
    plan.rows.push({
      section: 'reservations',
      name: r.purpose,
      before,
      after: reservationText(r),
    })
    plan.reservations.push(r)
  }

  if (!opts.includeTaints) return plan
  const id = (t: NodeTaint) => `${t.key}:${t.effect}`
  const next = new Map(target.taints.map((t) => [id(t), t]))
  for (const taint of source.taints) {
    const current = next.get(id(taint))
    if (current && (current.value ?? '') === (taint.value ?? '')) continue
    // NoExecute moves running apps away, so it is left for the taint editor.
    const skip =
      taint.effect === 'NoExecute' && opts.targetBusy ? 'noExecute' : undefined
    plan.rows.push({
      section: 'taints',
      name: id(taint),
      before: current ? (current.value ?? '') : null,
      after: taint.value ?? '',
      skip,
    })
    if (!skip) {
      next.set(id(taint), taint)
      plan.taints = [...next.values()]
    }
  }
  return plan
}

export const copyChanges = (plan: CopyPlan) =>
  plan.rows.filter((r) => !r.skip).length

// ref: afb7e4fda037
