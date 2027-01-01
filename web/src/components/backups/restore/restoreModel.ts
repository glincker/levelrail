import type { BackupHistoryRecord } from '../../../types/backupHistory'
import type { CoverageRow } from '../../../types/backupCoverage'

export type RestoreGoalId = 'copy' | 'table' | 'elsewhere' | 'replace'

/** hasBackup is true when there is something to restore from. */
export function hasBackup(row: CoverageRow): boolean {
  return row.backup_count > 0 || Boolean(row.last_backup_id)
}

// Safest first; replace is last and never the default.
export function goalsFor(row: CoverageRow): RestoreGoalId[] {
  if (row.kind === 'volume') return ['copy', 'elsewhere', 'replace']
  return row.engine === 'postgres'
    ? ['copy', 'table', 'replace']
    : ['copy', 'replace']
}

export interface BackupDayGroup {
  day: string
  backups: BackupHistoryRecord[]
}

function localDay(iso: string): string {
  const d = new Date(iso)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${String(d.getFullYear())}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

/** groupByDay keeps only restorable backups, newest day and time first. */
export function groupByDay(history: BackupHistoryRecord[]): BackupDayGroup[] {
  const good = history
    .filter((b) => b.status === 'succeeded')
    .sort((a, b) => Date.parse(b.started_at) - Date.parse(a.started_at))
  const groups: BackupDayGroup[] = []
  for (const backup of good) {
    const day = localDay(backup.started_at)
    const last = groups.at(-1)
    if (last?.day === day) last.backups.push(backup)
    else groups.push({ day, backups: [backup] })
  }
  return groups
}

// ref: d9e8831101bf
