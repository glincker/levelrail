import type { ReadinessReasonCode } from '../../types/backupReadiness'

export type ReadinessStep = 'schedule' | 'backup' | 'target' | 'drill'

// Ordered: each step is a prerequisite of the ones after it.
// Keep in step with readinessNext in cmd/levelrail-cli/backups_readiness.go.
const STEPS: [ReadinessStep, ReadinessReasonCode[]][] = [
  ['schedule', ['no_schedule']],
  ['backup', ['no_backup', 'attempt_failed', 'backup_stale', 'off_box_stale']],
  // A failed drill means restores are broken now, so it outranks where copies live.
  ['drill', ['drill_failed']],
  ['target', ['no_off_box', 'off_box_unknown', 'drill_unsupported']],
  ['drill', ['never_verified', 'verify_stale']],
]

export function nextStep(
  codes: ReadinessReasonCode[],
  hasTarget: boolean,
): ReadinessStep | null {
  if (codes.length === 0) return null
  if (!hasTarget) return 'target'
  const found = STEPS.find(([, match]) => codes.some((c) => match.includes(c)))
  return found ? found[0] : null
}

// ref: 4581c47bf842
