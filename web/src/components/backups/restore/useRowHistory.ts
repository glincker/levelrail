import { useQuery } from '@tanstack/react-query'
import { backupHistoryListQueryOptions } from '../../../queries/backupHistory'
import { volumeBackupHistoryListQueryOptions } from '../../../queries/volumeBackupHistory'
import type { BackupHistoryRecord } from '../../../types/backupHistory'
import type { CoverageRow } from '../../../types/backupCoverage'

const RUNNING_POLL_MS = 3_000

const pollWhileRunning = (query: {
  state: { data?: BackupHistoryRecord[] }
}) => (query.state.data?.[0]?.status === 'running' ? RUNNING_POLL_MS : false)

/** useRowHistory reads one resource's backups, and only the kind it is. */
export function useRowHistory(row: CoverageRow) {
  const isDatabase = row.kind === 'database'
  const database = useQuery({
    ...backupHistoryListQueryOptions(row.name),
    enabled: isDatabase,
    refetchInterval: pollWhileRunning,
  })
  const volume = useQuery({
    ...volumeBackupHistoryListQueryOptions(row.app_name ?? '', row.name),
    enabled: !isDatabase,
    refetchInterval: pollWhileRunning,
  })
  return isDatabase ? database : volume
}

// ref: f77645139383
