import type {
  RecoveryRehearsal,
  RehearsalReason,
} from '../queries/controlPlaneDr'

export type RehearsalFix = 'destination' | 'key' | 'backup' | 'gaps' | 'update'

const FIXES: Partial<Record<RehearsalReason, RehearsalFix>> = {
  not_configured: 'destination',
  no_backup: 'backup',
  backup_damaged: 'backup',
  drill_key_missing: 'key',
  drill_key_wrong: 'key',
  resources_blocked: 'gaps',
  newer_schema: 'update',
}

// Old reports have no reason and newer servers may send unknown ones: neither gets a button.
export function rehearsalFix(
  reason: string | undefined,
): RehearsalFix | undefined {
  return reason === undefined ? undefined : FIXES[reason as RehearsalReason]
}

export function formatSpan(seconds: number): string {
  const s = Math.max(0, Math.round(seconds))
  const parts: string[] = []
  const days = Math.floor(s / 86_400)
  const hours = Math.floor((s % 86_400) / 3_600)
  const minutes = Math.floor((s % 3_600) / 60)
  if (days > 0) parts.push(`${days}d`)
  if (hours > 0) parts.push(`${hours}h`)
  if (days === 0 && minutes > 0) parts.push(`${minutes}m`)
  if (days === 0 && hours === 0 && (s % 60 > 0 || parts.length === 0)) {
    parts.push(`${s % 60}s`)
  }
  return parts.join(' ')
}

/** Finished runs, oldest first, for the chart. An interrupted run measured nothing. */
export function measuredRuns(history: RecoveryRehearsal[]) {
  return history
    .filter((r) => r.state === 'passed' || r.state === 'failed')
    .reverse()
}

// ref: 0c21bccc1972
