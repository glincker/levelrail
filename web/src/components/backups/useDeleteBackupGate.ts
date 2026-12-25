import { useState } from 'react'
import { useQueries, useQuery } from '@tanstack/react-query'
import { backupCoverageQueryOptions } from '../../queries/backupCoverage'
import {
  backupHistoryListQueryOptions,
  triggerBackup,
} from '../../queries/backupHistory'
import {
  triggerVolumeBackup,
  volumeBackupHistoryListQueryOptions,
} from '../../queries/volumeBackupHistory'
import type {
  BackupHistoryRecord,
  BackupStatus,
} from '../../types/backupHistory'

const POLL_MS = 3_000

export type DeleteBackupResource =
  | { kind: 'database'; name: string }
  | { kind: 'volume'; app: string; name: string }

export type DeleteBackupStatus = 'idle' | 'running' | 'succeeded' | 'failed'

interface Attempt {
  resource: DeleteBackupResource
  record?: BackupHistoryRecord
  error?: string
}

// A canceled backup left no copy, so it must block the delete like a failed one.
function endedWithoutCopy(status: BackupStatus | undefined): boolean {
  return status === 'failed' || status === 'canceled'
}

function historyOptions(resource: DeleteBackupResource) {
  return resource.kind === 'database'
    ? backupHistoryListQueryOptions(resource.name)
    : volumeBackupHistoryListQueryOptions(resource.app, resource.name)
}

/** useDeleteBackupGate takes a copy before a delete and blocks the delete while it runs, or after it fails until the user waives it. */
export function useDeleteBackupGate(
  owner: string,
  resources: DeleteBackupResource[],
  enabled: boolean,
) {
  const coverage = useQuery({ ...backupCoverageQueryOptions(), enabled })
  const [outcome, setRun] = useState<{ owner: string; attempts: Attempt[] }>({
    owner,
    attempts: [],
  })
  // A dialog reused for another resource must not inherit its outcome.
  const attempts = outcome.owner === owner ? outcome.attempts : []
  const [starting, setStarting] = useState(false)
  const [waived, setWaived] = useState(false)

  const started = attempts.flatMap((a) => (a.record ? [a] : []))
  const histories = useQueries({
    queries: started.map((a) => ({
      ...historyOptions(a.resource),
      refetchInterval: (query: { state: { data?: BackupHistoryRecord[] } }) => {
        const now =
          query.state.data?.find((r) => r.id === a.record?.id) ?? a.record
        return now?.status === 'running' ? POLL_MS : false
      },
    })),
  })
  const latest = started.map(
    (a, i) =>
      histories[i]?.data?.find((r) => r.id === a.record?.id) ?? a.record,
  )

  const failure =
    attempts.find((a) => a.error)?.error ??
    latest.find((r) => endedWithoutCopy(r?.status))?.error ??
    null
  const failed =
    attempts.some((a) => a.error) ||
    latest.some((r) => endedWithoutCopy(r?.status))
  let status: DeleteBackupStatus = 'idle'
  if (starting || latest.some((r) => r?.status === 'running'))
    status = 'running'
  else if (failed) status = 'failed'
  else if (attempts.length > 0) status = 'succeeded'

  const rows = resources.map((resource) =>
    coverage.data?.resources.find(
      (row) =>
        row.kind === resource.kind &&
        row.name === resource.name &&
        (resource.kind === 'database' || row.app_name === resource.app),
    ),
  )
  const times = rows.map((row) => row?.last_backup_at)
  // The oldest copy is the honest one; any resource without a copy means none.
  const lastBackupAt = times.every((at): at is string => Boolean(at))
    ? [...times].sort()[0]
    : undefined
  const fallback = coverage.data?.targets[0]?.id

  async function run() {
    if (!fallback) return
    setStarting(true)
    setWaived(false)
    setRun({ owner, attempts: [] })
    const next = await Promise.all(
      resources.map(async (resource, i): Promise<Attempt> => {
        const req = { target_id: rows[i]?.target_id || fallback }
        try {
          const record =
            resource.kind === 'database'
              ? await triggerBackup(resource.name, req)
              : await triggerVolumeBackup(resource.app, resource.name, req)
          return { resource, record }
        } catch (err) {
          return {
            resource,
            error: err instanceof Error ? err.message : String(err),
          }
        }
      }),
    )
    setRun({ owner, attempts: next })
    setStarting(false)
  }

  return {
    visible: resources.length > 0 && coverage.data !== undefined,
    hasTarget: Boolean(fallback),
    lastBackupAt,
    status,
    failure,
    waived,
    setWaived,
    run,
    blocked: status === 'running' || (status === 'failed' && !waived),
  }
}

export type DeleteBackupGate = ReturnType<typeof useDeleteBackupGate>
