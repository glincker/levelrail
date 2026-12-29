import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { apiRequest, readSignal } from '../lib/apiRequest'
import type { DatabaseResource } from '../types/databaseDetail'
import {
  fetchBackupHistory,
  setBackupPinned,
  triggerBackup,
} from './backupHistory'
import { fetchDatabase } from './databases'

// GET /api/v1/unused-report (internal/api/unused_report.go). Read only.
export interface UnusedReport {
  idle_days: number
  apps: { name: string; idle_days: number; since: string }[]
  secrets: { kind: string; name: string; owner?: string; reason: string }[]
  routes: { domain: string; app?: string; reason: string }[]
  // null from a server that cannot check databases.
  databases: UnusedDatabase[] | null
  databases_kept: KeptDatabase[]
  databases_note: string
  // Leaves the databases out.
  total: number
  note: string
}

export interface UnusedDatabase {
  name: string
  engine: string
  version: string
  quiet_days: number
  backup_target_id?: string
  backup_schedule?: string
  why: string
  plan_id: string
}

export interface KeptDatabase {
  name: string
  uses: { code: string; detail: string }[]
}

export async function fetchUnusedReport(
  signal?: AbortSignal,
): Promise<UnusedReport> {
  const res = await fetch('/api/v1/unused-report', {
    signal: readSignal(signal),
  })
  if (!res.ok) throw new Error(`unused report: ${String(res.status)}`)
  const body = (await res.json()) as Partial<UnusedReport>
  return {
    idle_days: body.idle_days ?? 0,
    apps: body.apps ?? [],
    secrets: body.secrets ?? [],
    routes: body.routes ?? [],
    databases: body.databases ?? null,
    databases_kept: body.databases_kept ?? [],
    databases_note: body.databases_note ?? '',
    total: body.total ?? 0,
    note: body.note ?? '',
  }
}

export function unusedReportQueryOptions() {
  return queryOptions({
    queryKey: ['unused-report'] as const,
    queryFn: ({ signal }) => fetchUnusedReport(signal),
  })
}

export function useUnusedReport() {
  return useQuery(unusedReportQueryOptions())
}

// Same default as the CLI's "databases retire --timeout".
const BACKUP_TIMEOUT_MS = Number(
  import.meta.env.VITE_DB_RETIRE_BACKUP_TIMEOUT_MS ?? 1_800_000,
)
const BACKUP_POLL_MS = Number(import.meta.env.VITE_DB_RETIRE_POLL_MS ?? 3_000)

export type RetireStep = 'check' | 'backup' | 'pin' | 'stop'
export type DatabaseState = 'stopped' | 'running' | 'unknown'

export type RetireOutcome =
  | { kind: 'stopped'; backupId: string }
  | { kind: 'cancelled' }
  | { kind: 'changed'; detail: string }
  | {
      kind: 'notStopped'
      step: RetireStep
      cause: 'error' | 'timeout' | 'backupFailed' | 'notSuspended'
      detail: string
      backupId?: string
    }
  | { kind: 'unclear'; state: DatabaseState; backupId: string }

export async function readDatabaseState(name: string): Promise<DatabaseState> {
  try {
    return (await fetchDatabase(name)).suspended ? 'stopped' : 'running'
  } catch {
    return 'unknown'
  }
}

// A 4xx is the server refusing. Anything else may have acted before the answer was lost.
export function isRefusal(err: unknown): err is ApiError {
  return (
    err instanceof ApiError &&
    err.status >= 400 &&
    err.status < 500 &&
    err.status !== 408
  )
}

const message = (err: unknown) =>
  err instanceof Error ? err.message : String(err)

function pause(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    const done = () => {
      clearTimeout(timer)
      signal.removeEventListener('abort', done)
      resolve()
    }
    const timer = setTimeout(done, ms)
    signal.addEventListener('abort', done)
  })
}

// Mirrors "databases retire": read again, back up, pin, then stop with the server's own check.
export async function retireDatabase({
  database,
  targetId,
  signal,
  onStep,
}: {
  database: UnusedDatabase
  targetId: string
  signal: AbortSignal
  onStep: (step: RetireStep) => void
}): Promise<RetireOutcome> {
  const { name } = database
  let step: RetireStep = 'check'
  let backupId: string | undefined
  const failed = (
    cause: 'error' | 'timeout' | 'backupFailed' | 'notSuspended',
    detail = '',
  ): RetireOutcome => ({
    kind: 'notStopped',
    step,
    cause,
    detail,
    backupId,
  })
  const enter = (next: RetireStep) => {
    step = next
    onStep(next)
  }
  try {
    enter('check')
    const report = await fetchUnusedReport()
    if (signal.aborted) return { kind: 'cancelled' }
    const now = report.databases?.find((d) => d.name === name)
    if (report.databases_note || !now || now.plan_id !== database.plan_id) {
      const kept = report.databases_kept.find((k) => k.name === name)
      const uses = kept?.uses.map((u) => u.detail).join('; ') ?? ''
      const detail = report.databases_note === '' ? uses : report.databases_note
      return { kind: 'changed', detail }
    }

    enter('backup')
    const started = await triggerBackup(name, { target_id: targetId })
    backupId = started.id
    const deadline = Date.now() + BACKUP_TIMEOUT_MS
    let record = started
    for (;;) {
      if (signal.aborted) return { kind: 'cancelled' }
      try {
        const history = await fetchBackupHistory(name)
        record = history.find((h) => h.id === started.id) ?? record
      } catch (err) {
        // One lost read does not end the backup; the deadline still applies.
        if (isRefusal(err) && err.status !== 429) throw err
      }
      if (record.status === 'succeeded') break
      if (record.status === 'failed') {
        return failed('backupFailed', record.error)
      }
      if (Date.now() >= deadline) return failed('timeout')
      await pause(BACKUP_POLL_MS, signal)
    }
    if (signal.aborted) return { kind: 'cancelled' }

    enter('pin')
    await setBackupPinned(
      { ...record, resource_kind: 'database', database_name: name },
      true,
    )
    if (signal.aborted) return { kind: 'cancelled' }
  } catch (err) {
    return failed('error', message(err))
  }

  enter('stop')
  try {
    const stopped = await apiRequest<DatabaseResource>(
      `/api/v1/databases/${encodeURIComponent(name)}/stop`,
      {
        method: 'POST',
        body: { unused_plan_id: database.plan_id, backup_id: backupId },
        fallbackMessage: 'stop database failed',
      },
    )
    if (!stopped.suspended) return failed('notSuspended')
    return { kind: 'stopped', backupId }
  } catch (err) {
    if (isRefusal(err)) return failed('error', err.message)
    return { kind: 'unclear', state: await readDatabaseState(name), backupId }
  }
}

// ref: bc2e7e6c8173
