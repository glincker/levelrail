import type { ConfigRevision } from '../../queries/appConfigRevisions'
import type { DeployAttempt } from '../../types/deployAttempt'

export type TimePointKind = 'revision' | 'deploy' | 'rollback'

export interface TimePoint {
  at: string
  kind: TimePointKind
  // Deploy attempt id, set for deploy and deploy-rollback points.
  deployId?: string
}

// Snap targets for the slider: every config revision and deploy start, oldest
// first. Equal instants keep the revision so the label stays stable.
export function buildTimePoints(
  revisions: readonly ConfigRevision[],
  attempts: readonly DeployAttempt[],
): TimePoint[] {
  const all: TimePoint[] = [
    ...revisions.map((r) => ({
      at: r.at,
      kind: r.revert_of ? ('rollback' as const) : ('revision' as const),
    })),
    ...attempts.map((a) => ({
      at: a.started_at,
      kind:
        a.trigger === 'rollback' || a.source === 'auto_rollback'
          ? ('rollback' as const)
          : ('deploy' as const),
      deployId: a.id,
    })),
  ]
    .filter((p) => !Number.isNaN(Date.parse(p.at)))
    .sort((a, b) => Date.parse(a.at) - Date.parse(b.at))
  const out: TimePoint[] = []
  for (const p of all) {
    const last = out[out.length - 1]
    if (last && Date.parse(last.at) === Date.parse(p.at)) continue
    out.push(p)
  }
  return out
}

// ref: 1d795281a5db
