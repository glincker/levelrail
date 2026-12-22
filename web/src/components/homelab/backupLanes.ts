import type {
  BackupCoverage,
  CoverageRow,
  CoverageState,
  CoverageTarget,
} from '../../types/backupCoverage'
import type { BackupTarget } from '../../types/backupTarget'
import type { NetworkShare } from '../../types/networkShare'
import type { NasLevel } from '../nas/nasModel'

export type LaneIssue =
  'failing' | 'failingNas' | 'neverRan' | 'sameDisk' | 'unprotected' | 'unused'

/** One destination and everything that is copied to it. No target means nowhere. */
export interface Lane {
  id: string
  name?: string
  provider?: string
  /** Host of the NAS behind a share target. */
  host?: string
  place?: string
  rows: CoverageRow[]
  issue?: LaneIssue
  lastAt?: string
}

export const ISSUE_LEVEL: Record<LaneIssue, NasLevel> = {
  failing: 'critical',
  failingNas: 'critical',
  neverRan: 'warning',
  sameDisk: 'warning',
  unprotected: 'warning',
  unused: 'unknown',
}

const STATE_RANK: Record<CoverageState, number> = {
  failing: 0,
  unprotected: 1,
  never_ran: 2,
  unverified: 3,
  verified: 4,
}

const usesTarget = (row: CoverageRow, id: string) =>
  row.target_id === id || (row.places ?? []).some((p) => p.target_id === id)

function targetIssue(
  rows: CoverageRow[],
  provider: string,
  hostLevel?: NasLevel,
): LaneIssue | undefined {
  if (rows.length === 0) return 'unused'
  if (rows.some((r) => r.state === 'failing')) return 'failing'
  if (hostLevel === 'critical') return 'failingNas'
  if (rows.some((r) => r.state === 'never_ran')) return 'neverRan'
  return provider === 'local' ? 'sameDisk' : undefined
}

export function buildLanes({
  coverage,
  targets,
  shares,
  levelOf,
}: {
  coverage: BackupCoverage
  targets: BackupTarget[]
  shares: NetworkShare[]
  levelOf: (host: string) => NasLevel | undefined
}): Lane[] {
  const sorted = [...coverage.resources].sort(
    (a, z) => STATE_RANK[a.state] - STATE_RANK[z.state],
  )
  const lanes = coverage.targets.map((t): Lane => {
    const detail = targets.find((x) => x.id === t.id)
    const share = shares.find((s) => s.id === detail?.share_id)
    const host = share?.host.trim().toLowerCase()
    const rows = sorted.filter((r) => usesTarget(r, t.id))
    return {
      id: t.id,
      name: t.name,
      provider: t.provider,
      host,
      place: [share?.name, detail?.bucket].filter(Boolean).join('/'),
      rows,
      issue: targetIssue(rows, t.provider, host ? levelOf(host) : undefined),
      lastAt: rows
        .flatMap((r) => (r.last_backup_at ? [r.last_backup_at] : []))
        .sort()
        .at(-1),
    }
  })
  // Scratch data is left out on purpose by its owner, so it is not a gap.
  const bare = sorted.filter((r) => r.state === 'unprotected' && !r.scratch)
  return bare.length > 0
    ? [{ id: 'nowhere', rows: bare, issue: 'unprotected' }, ...lanes]
    : lanes
}

/** Sound destinations first, since the protect dialog preselects the first one. */
export function soundTargetsFirst(
  targets: CoverageTarget[],
  lanes: Lane[],
): CoverageTarget[] {
  const rank = (id: string) => {
    const issue = lanes.find((l) => l.id === id)?.issue
    return issue === undefined || issue === 'unused' ? 0 : 1
  }
  return [...targets].sort((a, z) => rank(a.id) - rank(z.id))
}

/** Issues to count in a page verdict. A failing NAS is already counted as a device. */
export function laneSeverities(lanes: Lane[]): ('critical' | 'warning')[] {
  return lanes.flatMap((l) => {
    if (!l.issue || l.issue === 'unused' || l.issue === 'failingNas') return []
    return [ISSUE_LEVEL[l.issue] === 'critical' ? 'critical' : 'warning']
  })
}

// ref: 579139e421cf
