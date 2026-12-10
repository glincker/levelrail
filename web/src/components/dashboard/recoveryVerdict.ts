import type { ControlPlaneDr } from '../../queries/controlPlaneDr'
import type { RehydrateReport } from '../../queries/rehydrate'
import type { ResilienceReport } from '../../queries/resilience'
import type {
  BackupReadiness,
  ReadinessReasonCode,
  ReadinessResource,
  ReadinessVerdict,
} from '../../types/backupReadiness'

export type RecoveryState = 'ready' | 'gaps' | 'not_setup' | 'unknown'
export type RecoverySource =
  'readiness' | 'dr' | 'resilience' | 'rehydrate' | 'access'
export type ResourceFix = 'fix' | 'open' | 'offBox' | 'key'

export type RecoveryGap = { rank: number } & (
  | {
      kind: 'resource'
      resource: ReadinessResource
      reason?: { code: ReadinessReasonCode; text: string }
      fix: ResourceFix
    }
  | { kind: 'dr'; code: string; text: string }
  | { kind: 'resilience'; scenario: string }
  | { kind: 'rehydrate'; failed: number; blocked: number }
)

export interface RecoveryInput {
  readiness?: BackupReadiness
  dr?: ControlPlaneDr
  resilience?: ResilienceReport
  rehydrate?: RehydrateReport | null
  unchecked: RecoverySource[]
}

const RANK: Record<ReadinessVerdict, number> = {
  not_ready: 3,
  at_risk: 2,
  unknown: 1,
  ready: 0,
}

const DR_RANK: Record<string, number> = {
  master_key_missing: 3,
  not_configured: 3,
  disabled: 3,
  never_backed_up: 3,
  backup_failed: 3,
  drill_failed: 3,
  escrow_missing: 3,
  drill_partial: 1,
}

const FIXABLE: ReadinessReasonCode[] = [
  'no_schedule',
  'never_verified',
  'verify_stale',
  'verify_time_unknown',
]
const OFF_BOX: ReadinessReasonCode[] = [
  'no_off_box',
  'off_box_stale',
  'off_box_unknown',
  'copy_failed',
  'copy_lagging',
]

function resourceGap(resource: ReadinessResource): RecoveryGap {
  const rank = RANK[resource.verdict]
  const reason =
    resource.reasons.find(
      (r) => r.verdict !== undefined && RANK[r.verdict] === rank,
    ) ?? resource.reasons[0]
  let fix: ResourceFix = 'open'
  if (
    resource.reasons.some((r) => r.code === 'no_schedule') ||
    (reason && FIXABLE.includes(reason.code))
  )
    fix = 'fix'
  else if (reason && OFF_BOX.includes(reason.code)) fix = 'offBox'
  else if (reason?.code === 'key_unconfirmed') fix = 'key'
  return { kind: 'resource', rank, resource, reason, fix }
}

function drGaps(dr: ControlPlaneDr): RecoveryGap[] {
  const gap = (code: string, text = ''): RecoveryGap => ({
    kind: 'dr',
    code,
    text,
    rank: DR_RANK[code] ?? 2,
  })
  const missingKey = dr.warnings
    .filter((w) => w.code === 'master_key_missing')
    .map((w) => gap(w.code, w.message))
  if (!dr.configured) return [...missingKey, gap('not_configured')]
  if (!dr.enabled) return [...missingKey, gap('disabled')]
  const out = dr.warnings.map((w) => gap(w.code, w.message))
  const has = (...codes: string[]) =>
    dr.warnings.some((w) => codes.includes(w.code))
  if (!dr.last_backup_at) out.push(gap('never_backed_up'))
  if (!dr.checklist.drill_passed && !has('no_drill', 'drill_failed'))
    out.push(gap('no_drill'))
  if (
    !dr.checklist.escrow_acknowledged &&
    !has('escrow_missing', 'escrow_unacknowledged')
  )
    out.push(gap('escrow_unacknowledged'))
  return out
}

// Nothing protected anywhere, as opposed to protected with holes.
function nothingSetUp(readiness: BackupReadiness, dr: ControlPlaneDr) {
  return (
    !dr.configured &&
    readiness.resources.length > 0 &&
    readiness.resources.every((r) => {
      const codes = r.reasons.map((x) => x.code)
      return codes.includes('no_backup') && codes.includes('no_schedule')
    })
  )
}

export type RecoveryRow = [RecoveryGap, ...RecoveryGap[]]

// Gaps fixed by the same control share one row, so no button repeats.
export function groupGaps(gaps: RecoveryGap[]): RecoveryRow[] {
  const rows = new Map<string, RecoveryRow>()
  gaps.forEach((gap, i) => {
    let key = String(i)
    if (gap.kind === 'dr') key = 'dr'
    else if (gap.kind === 'resource' && gap.fix !== 'open')
      key = `${gap.fix}:${gap.reason?.code ?? ''}`
    const row = rows.get(key)
    if (row) row.push(gap)
    else rows.set(key, [gap])
  })
  return [...rows.values()]
}

export function deriveRecovery(input: RecoveryInput) {
  const { readiness, dr, resilience, rehydrate } = input
  const unchecked = [...input.unchecked]
  const gaps: RecoveryGap[] = []

  if (readiness) {
    gaps.push(
      ...readiness.resources
        .filter((r) => r.verdict !== 'ready')
        .map(resourceGap),
    )
  }
  if (dr) gaps.push(...drGaps(dr))
  for (const r of resilience?.latest ?? []) {
    if (r.status === 'failed')
      gaps.push({ kind: 'resilience', scenario: r.scenario, rank: 2 })
  }
  if (rehydrate) {
    const { failed, blocked } = rehydrate.summary
    if (failed > 0 || blocked > 0 || rehydrate.state === 'failed')
      gaps.push({ kind: 'rehydrate', failed, blocked, rank: 3 })
    else if (rehydrate.state === 'running') unchecked.push('rehydrate')
  }
  gaps.sort((a, b) => b.rank - a.rank)

  // Only a fully read, server-confirmed ready may show as ready.
  const proven =
    unchecked.length === 0 &&
    readiness?.verdict === 'ready' &&
    dr !== undefined &&
    resilience !== undefined
  let state: RecoveryState = proven ? 'ready' : 'unknown'
  if (gaps.length > 0) state = 'gaps'
  if (readiness && dr && nothingSetUp(readiness, dr)) state = 'not_setup'
  return { state, gaps, unchecked }
}

// ref: e59dc44b3aee
