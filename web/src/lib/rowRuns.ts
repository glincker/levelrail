import type { QueryClient } from '@tanstack/react-query'
import type { TFunction } from 'i18next'
import { toast } from '@/components/ui/toast'
import { attentionFeedKeys } from '../queries/attentionFeed'
import {
  backupHistoryKeys,
  fetchBackupHistory,
  triggerBackup,
} from '../queries/backupHistory'
import {
  backupProtectionKeys,
  fetchBackupDrills,
  startBackupDrill,
} from '../queries/backupProtection'
import { fetchDatabase } from '../queries/databases'
import {
  fetchJobRun,
  runScheduledTaskNow,
  scheduledTaskKeys,
} from '../queries/scheduledTasks'

const POLL_MS = Number(import.meta.env.VITE_ROW_RUN_POLL_MS) || 3_000
const WAIT_MS = Number(import.meta.env.VITE_ROW_RUN_WAIT_MS) || 15 * 60_000

export type RowRunKind = 'backup-now' | 'drill-now'

const MISSING_POLLS = Number(import.meta.env.VITE_ROW_RUN_MISSING_POLLS) || 5

interface Outcome {
  ok: boolean
  error?: string
}

// The server never wrote a record for this run, so it cannot finish.
const MISSING = 'missing'
type Poll = Outcome | typeof MISSING | undefined

/** How one run ended. 'busy' means it was already running, 'slow' that it had not finished in time. */
export interface RunResult {
  state: 'done' | 'failed' | 'slow' | 'busy'
  error?: string
}

function resultOf(outcome: Outcome): RunResult {
  return outcome.ok
    ? { state: 'done' }
    : { state: 'failed', error: outcome.error }
}

const running = new Set<string>()

// Reads only the record this run created, never the previous run's status.
async function follow(
  read: () => Promise<Poll>,
  notRecorded: string,
): Promise<Outcome | undefined> {
  let missing = 0
  const deadline = Date.now() + WAIT_MS
  while (Date.now() < deadline) {
    await new Promise((resolve) => setTimeout(resolve, POLL_MS))
    // A failed poll is not a failed run, so keep waiting.
    const outcome = await read().catch(() => undefined)
    if (outcome === MISSING) {
      missing += 1
      if (missing >= MISSING_POLLS) return { ok: false, error: notRecorded }
    } else if (outcome) return outcome
  }
  return undefined
}

async function startBackup(name: string, t: TFunction<'dashboard'>) {
  const target = (await fetchDatabase(name)).backup_target_id
  if (!target) throw new Error(t('problems.run.noTarget', { name }))
  const { id } = await triggerBackup(name, { target_id: target })
  return async (): Promise<Poll> => {
    const record = (await fetchBackupHistory(name)).find((r) => r.id === id)
    if (!record) return MISSING
    if (record.status === 'running') return undefined
    return { ok: record.status === 'succeeded', error: record.error }
  }
}

async function startDrill(name: string, t: TFunction<'dashboard'>) {
  const latest = (await fetchBackupHistory(name)).find(
    (r) => r.status === 'succeeded',
  )
  if (!latest) throw new Error(t('problems.run.noBackup', { name }))
  const { id } = await startBackupDrill(latest.id)
  return async (): Promise<Poll> => {
    const drills = await fetchBackupDrills({ database: name, limit: 20 })
    const drill = drills.find((d) => d.id === id)
    if (!drill) return MISSING
    if (drill.status === 'running') return undefined
    return { ok: drill.status === 'passed', error: drill.error }
  }
}

/** Runs a dashboard row's backup or restore drill and reports how this run ended. */
export async function runRowAction(
  kind: RowRunKind,
  name: string,
  queryClient: QueryClient,
  t: TFunction<'dashboard'>,
): Promise<RunResult> {
  const key = `${kind}:${name}`
  if (running.has(key)) return { state: 'busy' }
  running.add(key)
  const prefix = kind === 'backup-now' ? 'backup' : 'drill'
  const progress = toast.add({
    title: t(`problems.run.${prefix}Started`, { name }),
    type: 'loading',
    timeout: 0,
  })
  try {
    const start = kind === 'backup-now' ? startBackup : startDrill
    const outcome = await follow(
      await start(name, t),
      t('problems.run.notRecorded'),
    )
    if (!outcome) {
      toast.add({ title: t('problems.run.slow', { name }), type: 'info' })
      return { state: 'slow' }
    }
    toast.add(
      outcome.ok
        ? {
            title: t(`problems.run.${prefix}Done`, { name }),
            type: 'success',
          }
        : {
            title: t(`problems.run.${prefix}Failed`, {
              name,
              error: outcome.error ?? '',
            }),
            type: 'error',
          },
    )
    return resultOf(outcome)
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error)
    toast.add({ title: message, type: 'error' })
    return { state: 'failed', error: message }
  } finally {
    running.delete(key)
    toast.close(progress)
    for (const queryKey of [
      attentionFeedKeys.all,
      backupHistoryKeys.list(name),
      backupProtectionKeys.all,
    ]) {
      void queryClient.invalidateQueries({ queryKey })
    }
  }
}

/** Runs a failing scheduled task once and reports how this run ended. */
export async function runTaskAction(
  app: string,
  taskId: string,
  queryClient: QueryClient,
  t: TFunction<'dashboard'>,
): Promise<RunResult> {
  const key = `run-task:${taskId}`
  if (running.has(key)) return { state: 'busy' }
  running.add(key)
  const name = app
  const progress = toast.add({
    title: t('problems.run.taskStarted', { name }),
    type: 'loading',
    timeout: 0,
  })
  try {
    const { run_id: runId } = await runScheduledTaskNow(app, taskId)
    if (!runId) {
      toast.add({ title: t('problems.run.slow', { name }), type: 'info' })
      return { state: 'slow' }
    }
    const outcome = await follow(async () => {
      const run = await fetchJobRun(app, taskId, runId)
      if (run.status === 'running') return undefined
      return {
        ok: run.status === 'success',
        error: run.message || run.status,
      }
    }, t('problems.run.notRecorded'))
    if (!outcome) {
      toast.add({ title: t('problems.run.slow', { name }), type: 'info' })
      return { state: 'slow' }
    }
    toast.add(
      outcome.ok
        ? { title: t('problems.run.taskDone', { name }), type: 'success' }
        : {
            title: t('problems.run.taskFailed', {
              name,
              error: outcome.error ?? '',
            }),
            type: 'error',
          },
    )
    return resultOf(outcome)
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error)
    toast.add({ title: message, type: 'error' })
    return { state: 'failed', error: message }
  } finally {
    running.delete(key)
    toast.close(progress)
    for (const queryKey of [
      attentionFeedKeys.all,
      scheduledTaskKeys.all(app),
    ]) {
      void queryClient.invalidateQueries({ queryKey })
    }
  }
}

// ref: c4e5f0a4e0ef
