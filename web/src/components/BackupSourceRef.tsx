import { formatDate } from '../lib/format'
import type { BackupHistoryRecord } from '../types/backupHistory'

// A restore row names its backup by time; the raw id stays for matching logs.
export function BackupSourceRef({
  id,
  backups,
}: {
  id: string
  backups?: BackupHistoryRecord[]
}) {
  const startedAt = backups?.find((b) => b.id === id)?.started_at
  return (
    <span className="flex flex-col text-muted-foreground">
      {startedAt ? <span>{formatDate(startedAt, '-')}</span> : null}
      <span className="font-mono text-xs break-all">{id}</span>
    </span>
  )
}
