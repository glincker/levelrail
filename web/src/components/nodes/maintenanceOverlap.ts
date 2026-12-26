import type { NodeMaintenanceWindow } from '../../queries/nodeMaintenance'

const WEEK_MS = 7 * 24 * 60 * 60 * 1000

export interface CandidateWindow {
  start: number
  end: number
  weekly: boolean
}

// A weekly window recurs forward only, so only later occurrences can collide.
function collides(a: CandidateWindow, b: CandidateWindow): boolean {
  if (a.weekly && b.weekly) {
    const gap = (((b.start - a.start) % WEEK_MS) + WEEK_MS) % WEEK_MS
    return gap < a.end - a.start || WEEK_MS - gap < b.end - b.start
  }
  if (a.weekly) return collides(b, a)
  const skip = b.weekly
    ? Math.max(0, Math.floor((a.start - b.end) / WEEK_MS) + 1)
    : 0
  return a.start < b.end + skip * WEEK_MS && b.start + skip * WEEK_MS < a.end
}

/** Ids of the other servers with a window at the same time as the one being scheduled. */
export function overlappingNodeIds(
  candidate: CandidateWindow,
  windows: readonly NodeMaintenanceWindow[],
  nodeId: string,
): string[] {
  if (!(candidate.end > candidate.start)) return []
  const ids = windows
    .filter(
      (w) =>
        w.node_id !== nodeId &&
        collides(candidate, {
          start: Date.parse(w.starts_at),
          end: Date.parse(w.ends_at),
          weekly: w.weekly,
        }),
    )
    .map((w) => w.node_id)
  return [...new Set(ids)]
}

// ref: 5bbeceedc504
