import {
  restoreTestSummary,
  type RestoreProofState,
} from '../../lib/restoreTestSummary'
import type { CoverageRow } from '../../types/backupCoverage'
import { rowLabel } from './coverageHelpers'

export type ProofTileState = RestoreProofState | 'off_server' | 'no_backup'

export interface ProofTile {
  key: string
  label: string
  state: ProofTileState
  lastDrillAt?: string
  backupId?: string
}

const ORDER: Record<ProofTileState, number> = {
  no_backup: 0,
  failed: 1,
  never: 2,
  stale: 3,
  off_server: 4,
  fresh: 5,
}

/** proofTiles lists every non-scratch resource, the least restorable first. */
export function proofTiles(
  rows: CoverageRow[],
  refused: ReadonlySet<string>,
  now: number,
): ProofTile[] {
  return rows
    .filter((r) => !r.scratch)
    .map((r) => {
      const label = rowLabel(r)
      const { worst } = restoreTestSummary(
        [
          {
            name: label,
            backupCount: r.backup_count,
            lastDrillAt: r.last_drill_at,
            lastDrillStatus: r.last_drill_status,
          },
        ],
        now,
      )
      const state: ProofTileState = !worst
        ? 'no_backup'
        : refused.has(r.target_id ?? '')
          ? 'off_server'
          : worst.state
      return {
        key: `${r.kind}/${label}`,
        label,
        state,
        lastDrillAt: r.last_drill_at,
        backupId: r.last_backup_id,
      }
    })
    .sort((a, b) => ORDER[a.state] - ORDER[b.state])
}

// ref: 4350333f0fe1
