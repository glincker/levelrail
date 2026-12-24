// The one mapping from server data to upgrade state, shared by the Updates
// page, the top bar and the sidebar badge.
export type UpgradePhase =
  | 'idle'
  | 'upToDate'
  | 'available'
  | 'scheduled'
  | 'checking'
  | 'downloading'
  | 'backingUp'
  | 'restarting'
  | 'verifying'
  | 'done'
  | 'failed'
  | 'rolledBack'
  | 'checkFailed'
  | 'noReleases'
  | 'hostBinary'

export type UpgradeStage = 'download' | 'backup' | 'restart' | 'verify'

export const UPGRADE_STAGES: UpgradeStage[] = [
  'download',
  'backup',
  'restart',
  'verify',
]

// Unlisted steps (guard, checksum, signature, probe) are part of the download.
const STEP_STAGE: Record<string, UpgradeStage> = {
  backup: 'backup',
  migration_check: 'backup',
  stop: 'restart',
  swap: 'restart',
  start: 'restart',
  rollback: 'restart',
  health: 'verify',
  soak: 'verify',
}

const STAGE_PHASE: Record<UpgradeStage, UpgradePhase> = {
  download: 'downloading',
  backup: 'backingUp',
  restart: 'restarting',
  verify: 'verifying',
}

// A server that stops answering after these steps is restarting, not broken.
const RESTART_EXPECTED_AFTER = new Set([
  'backup',
  'migration_check',
  'stop',
  'swap',
  'start',
  'health',
  'soak',
  'rollback',
])

// Fallback for servers that send no can_cancel.
const CANCELLABLE_STEPS = new Set([
  '',
  'guard',
  'download',
  'verify_checksum',
  'verify_signature',
  'probe_binary',
  'migration_check',
  'backup',
])

export function stageOfStep(step: string): UpgradeStage {
  return STEP_STAGE[step] ?? 'download'
}

export function runningStage(step: string, unreachable: boolean): UpgradeStage {
  if (unreachable && RESTART_EXPECTED_AFTER.has(step)) {
    const stage = stageOfStep(step)
    return stage === 'verify' ? 'verify' : 'restart'
  }
  return stageOfStep(step)
}

export type AttemptEnd = 'succeeded' | 'failed' | 'rolled_back' | 'refused'

export interface UpgradePhaseInput {
  running?: boolean
  step?: string
  unreachable?: boolean
  /** Outcome of the finished attempt worth showing, if any. */
  outcome?: AttemptEnd
  checking?: boolean
  checkFailed?: boolean
  scheduleActive?: boolean
  hostBinaryEdge?: boolean
  latestVersion?: string | null
  updateAvailable?: boolean
}

export function deriveUpgradePhase(i: UpgradePhaseInput): UpgradePhase {
  if (i.running) {
    return STAGE_PHASE[runningStage(i.step ?? '', i.unreachable === true)]
  }
  if (i.outcome === 'succeeded') return 'done'
  if (i.outcome === 'rolled_back') return 'rolledBack'
  if (i.outcome) return 'failed'
  if (i.checking) return 'checking'
  if (i.checkFailed) return 'checkFailed'
  if (i.hostBinaryEdge) return 'hostBinary'
  if (i.scheduleActive) return 'scheduled'
  if (i.latestVersion === null) return 'noReleases'
  if (i.latestVersion === undefined) return 'idle'
  return i.updateAvailable ? 'available' : 'upToDate'
}

const RUN_PHASES = new Set<UpgradePhase>(Object.values(STAGE_PHASE))

export const isRunPhase = (p: UpgradePhase) => RUN_PHASES.has(p)

export type StageStatus = 'done' | 'current' | 'upcoming'

export function stageStatuses(
  stage: UpgradeStage,
): { id: UpgradeStage; status: StageStatus }[] {
  const at = UPGRADE_STAGES.indexOf(stage)
  return UPGRADE_STAGES.map((id, i) => ({
    id,
    status: i < at ? 'done' : i === at ? 'current' : 'upcoming',
  }))
}

/** Cancel is offered only while the server still allows it. */
export function canCancelRun(i: {
  step: string
  unreachable: boolean
  serverCanCancel?: boolean
}): boolean {
  if (i.unreachable) return false
  const stage = stageOfStep(i.step)
  if (stage === 'restart' || stage === 'verify') return false
  return i.serverCanCancel ?? CANCELLABLE_STEPS.has(i.step)
}

/** How long a quiet restart is normal: the server's own numbers, else the fallback. */
export function expectedQuietMs(
  stallSeconds: number | undefined,
  downtimeSeconds: number | undefined,
  fallbackMs: number,
): number {
  const s = Math.max(stallSeconds ?? 0, downtimeSeconds ?? 0)
  return s > 0 ? s * 1000 : fallbackMs
}
