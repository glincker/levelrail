export type RestoreProofState = 'never' | 'stale' | 'failed' | 'fresh'

export interface RestoreProofApp {
  name: string
  backupCount: number
  lastDrillAt?: string | null
  lastDrillStatus?: 'passed' | 'failed' | null
}

export interface RestoreProofEntry {
  app: string
  ageHours: number | null
  state: RestoreProofState
}

export interface RestoreProofSummary {
  worst: RestoreProofEntry | null
  counts: Record<RestoreProofState, number>
}

function envHours(raw: unknown, fallback: number): number {
  const n = Number(raw)
  return Number.isFinite(n) && n > 0 ? n : fallback
}

// The only place the stale threshold is read; the posture data carries no such setting.
export const RESTORE_PROOF_STALE_HOURS = envHours(
  import.meta.env.VITE_RESTORE_PROOF_STALE_HOURS,
  168,
)

const RANK: Record<RestoreProofState, number> = {
  never: 0,
  failed: 1,
  stale: 2,
  fresh: 3,
}

function ageOf(iso: string | null | undefined, now: number): number | null {
  if (!iso) return null
  const then = new Date(iso).getTime()
  if (Number.isNaN(then)) return null
  return Math.max(0, (now - then) / 3_600_000)
}

function classify(
  app: RestoreProofApp,
  now: number,
  staleHours: number,
): RestoreProofEntry {
  const ageHours = ageOf(app.lastDrillAt, now)
  if (ageHours === null)
    return { app: app.name, ageHours: null, state: 'never' }
  if (app.lastDrillStatus === 'failed') {
    return { app: app.name, ageHours, state: 'failed' }
  }
  return {
    app: app.name,
    ageHours,
    state: ageHours > staleHours ? 'stale' : 'fresh',
  }
}

/** restoreTestSummary ranks apps by restore proof: never tested, failed, stale, fresh. */
export function restoreTestSummary(
  apps: RestoreProofApp[],
  now: number,
  staleHours: number = RESTORE_PROOF_STALE_HOURS,
): RestoreProofSummary {
  const counts: Record<RestoreProofState, number> = {
    never: 0,
    failed: 0,
    stale: 0,
    fresh: 0,
  }
  let worst: RestoreProofEntry | null = null
  for (const app of apps) {
    if (app.backupCount <= 0) continue
    const entry = classify(app, now, staleHours)
    counts[entry.state] += 1
    if (!worst) {
      worst = entry
      continue
    }
    const diff = RANK[entry.state] - RANK[worst.state]
    const older = (entry.ageHours ?? 0) > (worst.ageHours ?? 0)
    if (diff < 0 || (diff === 0 && older)) worst = entry
  }
  return { worst, counts }
}

// ref: 65925a34c26a
