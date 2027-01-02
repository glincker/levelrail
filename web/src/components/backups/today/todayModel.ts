import type { BackupCoverage, CoverageRow } from '../../../types/backupCoverage'
import { rowKey, rowLabel } from '../coverageHelpers'

export type ResourceStatus =
  | 'failing'
  | 'unprotected'
  | 'noBackup'
  | 'untested'
  | 'stale'
  | 'localOnly'
  | 'proven'

const RANK: Record<ResourceStatus, number> = {
  failing: 0,
  unprotected: 1,
  noBackup: 2,
  untested: 3,
  stale: 4,
  localOnly: 5,
  proven: 6,
}

export function resourceStatus(row: CoverageRow): ResourceStatus {
  if (row.state === 'failing' || row.proof_state === 'failing') return 'failing'
  if (row.state === 'unprotected') return 'unprotected'
  if (row.backup_count === 0) return 'noBackup'
  if (row.proof_state === 'not_applicable') return 'localOnly'
  if (row.proof_state === 'stale') return 'stale'
  if (row.proof_state === 'proven') return 'proven'
  // Without proof_state only a verified row may claim proof.
  if (!row.proof_state && row.state === 'verified') return 'proven'
  return 'untested'
}

/** worstFirst orders by status, then by name. Scratch resources sink last. */
export function worstFirst(rows: CoverageRow[]): CoverageRow[] {
  return [...rows].sort(
    (a, b) =>
      Number(a.scratch ?? false) - Number(b.scratch ?? false) ||
      RANK[resourceStatus(a)] - RANK[resourceStatus(b)] ||
      rowLabel(a).localeCompare(rowLabel(b)),
  )
}

export interface Verdict {
  total: number
  proven: number
  /** The worst status that is not proven, with how many share it. */
  worst: { status: Exclude<ResourceStatus, 'proven'>; count: number } | null
}

export function verdict(rows: CoverageRow[]): Verdict {
  const counts = new Map<ResourceStatus, number>()
  for (const row of rows) {
    if (row.scratch) continue
    const s = resourceStatus(row)
    counts.set(s, (counts.get(s) ?? 0) + 1)
  }
  let total = 0
  let worst: Verdict['worst'] = null
  for (const [status, count] of counts) {
    total += count
    if (status === 'proven') continue
    if (!worst || RANK[status] < RANK[worst.status]) worst = { status, count }
  }
  return { total, proven: counts.get('proven') ?? 0, worst }
}

export type NextAction =
  | { kind: 'failing' | 'protect' | 'backupNow'; row: CoverageRow }
  | { kind: 'test'; backupIds: string[] }
  | { kind: 'controlPlane' | 'sameDisk' | 'key' }

export const MAX_NEXT_ACTIONS = 3

export function nextActionKey(a: NextAction): string {
  return 'row' in a ? `${a.kind}:${rowKey(a.row)}` : a.kind
}

/** resourcesOn counts the resources with a schedule or a copy on a target. */
export function resourcesOn(rows: CoverageRow[], targetId: string): number {
  return rows.filter(
    (r) =>
      r.target_id === targetId ||
      r.places?.some(
        (p) => p.target_id === targetId && p.status === 'succeeded',
      ),
  ).length
}

/** nextActions lists every open job, most urgent first. */
export function nextActions(
  data: BackupCoverage,
  refused: ReadonlySet<string> = new Set(),
): NextAction[] {
  const rows = worstFirst(data.resources.filter((r) => !r.scratch))
  const of = (s: ResourceStatus) => rows.filter((r) => resourceStatus(r) === s)
  const out: NextAction[] = [
    ...of('failing').map((row) => ({ kind: 'failing' as const, row })),
    ...of('unprotected').map((row) => ({ kind: 'protect' as const, row })),
    ...of('noBackup')
      .filter((row) => row.target_id)
      .map((row) => ({ kind: 'backupNow' as const, row })),
  ]
  if (data.gaps?.some((g) => g.kind === 'control_plane'))
    out.push({ kind: 'controlPlane' })
  if (data.same_disk) out.push({ kind: 'sameDisk' })
  // The server refuses restore tests on these targets.
  const backupIds = [...of('untested'), ...of('stale')].flatMap((r) =>
    r.last_backup_id && !refused.has(r.target_id ?? '')
      ? [r.last_backup_id]
      : [],
  )
  if (backupIds.length > 0) out.push({ kind: 'test', backupIds })
  if (data.encryption.enabled && !data.encryption.key_stored_off_box)
    out.push({ kind: 'key' })
  return out
}

/** canBackUpNow is true when a resource is scheduled somewhere and can run on demand. */
export function canBackUpNow(row: CoverageRow): boolean {
  return !row.scratch && row.primary_action !== 'protect' && !!row.target_id
}

// ref: feb41a29dadb
