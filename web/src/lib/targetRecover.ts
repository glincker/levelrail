import { fetchApps } from '../queries/apps'
import { fetchBackupCoverage } from '../queries/backupCoverage'
import { fetchBackupHistory, triggerBackup } from '../queries/backupHistory'
import { testBackupTarget } from '../queries/backupTargets'
import {
  fetchComposeDbRuns,
  fetchComposeDbServices,
} from '../queries/composeDbBackups'
import {
  fetchVolumeBackupHistory,
  triggerVolumeBackup,
} from '../queries/volumeBackupHistory'
import { ApiError } from './apiError'
import { apiRequest } from './apiRequest'

const CONCURRENCY = Math.max(
  1,
  Number(import.meta.env.VITE_TARGET_RECOVER_CONCURRENCY) || 4,
)
const POLL_MS = Number(import.meta.env.VITE_TARGET_RECOVER_POLL_MS) || 2_000
const WAIT_LIMIT_MS =
  Number(import.meta.env.VITE_TARGET_RECOVER_TIMEOUT_MS) || 1_800_000

export interface RecoverItem {
  id: string
  kind: 'database' | 'volume' | 'compose'
  app: string
  name: string
}

/** Something that could not be read, so nothing is known about it. */
export interface Unchecked {
  kind: 'item' | 'compose' | 'composeApps'
  label: string
  detail: string
}

export type RecoverState =
  | 'waiting'
  | 'backingUp'
  | 'succeeded'
  | 'failed'
  | 'stillRunning'
  | 'alreadyRunning'
  | 'notNeeded'
  | 'notChecked'

export interface RecoverResult extends RecoverItem {
  state: RecoverState
  detail?: string
}

/** The target failed its test, so nothing may be started. */
export class TargetTestError extends Error {}

interface Attempt {
  id: string
  target_id: string
  status: string
  started_at: string
}

const errorText = (err: unknown) => (err instanceof Error ? err.message : '')

export const itemLabel = (item: RecoverItem) =>
  item.app ? `${item.app}/${item.name}` : item.name

async function testFirst(targetId: string): Promise<void> {
  try {
    await testBackupTarget(targetId)
  } catch (err) {
    throw new TargetTestError(errorText(err))
  }
}

async function pooled<T>(
  list: T[],
  shouldStop: () => boolean,
  work: (value: T) => Promise<void>,
): Promise<void> {
  const queue = [...list]
  const worker = async () => {
    for (let next = queue.shift(); next !== undefined; next = queue.shift()) {
      if (shouldStop()) return
      await work(next)
    }
  }
  await Promise.all(
    Array.from({ length: Math.min(CONCURRENCY, queue.length) }, worker),
  )
}

function history(item: RecoverItem): Promise<Attempt[]> {
  if (item.kind === 'volume') {
    return fetchVolumeBackupHistory(item.app, item.name, { limit: 50 })
  }
  if (item.kind === 'compose') return fetchComposeDbRuns(item.app, item.name)
  return fetchBackupHistory(item.name, { limit: 50 })
}

function trigger(item: RecoverItem, targetId: string): Promise<Attempt> {
  const req = { target_id: targetId }
  if (item.kind === 'volume') {
    return triggerVolumeBackup(item.app, item.name, req)
  }
  if (item.kind === 'database') return triggerBackup(item.name, req)
  return apiRequest<Attempt>(
    `/api/v1/apps/${encodeURIComponent(item.app)}/compose-db-services/${encodeURIComponent(item.name)}/backups`,
    { method: 'POST', body: req, fallbackMessage: 'start backup failed' },
  )
}

/** The latest row by start time, as the CLI's recover command reads it. */
export function newestAttempt<T extends Attempt>(rows: T[]): T | undefined {
  return rows.reduce<T | undefined>(
    (newest, r) => (!newest || r.started_at > newest.started_at ? r : newest),
    undefined,
  )
}

const failedOn = (last: Attempt | undefined, targetId: string) =>
  last?.status === 'failed' && last.target_id === targetId

async function listResources(
  shouldStop: () => boolean,
): Promise<{ items: RecoverItem[]; unchecked: Unchecked[] }> {
  const item = (
    kind: RecoverItem['kind'],
    app: string,
    name: string,
  ): RecoverItem => ({
    id: `${kind}:${app ? `${app}/` : ''}${name}`,
    kind,
    app,
    name,
  })
  const coverage = await fetchBackupCoverage()
  const items = coverage.resources.map((r) =>
    r.kind === 'volume'
      ? item('volume', r.app_name ?? '', r.name)
      : item('database', '', r.name),
  )
  const unchecked: Unchecked[] = []
  let apps: { name: string }[]
  try {
    apps = await fetchApps()
  } catch (err) {
    unchecked.push({ kind: 'composeApps', label: '', detail: errorText(err) })
    return { items, unchecked }
  }
  // 501 means this control plane has no compose backups at all.
  let unsupported = false
  await pooled(
    apps,
    () => unsupported || shouldStop(),
    async (app) => {
      try {
        const services = await fetchComposeDbServices(app.name)
        items.push(...services.map((s) => item('compose', app.name, s.service)))
      } catch (err) {
        if (err instanceof ApiError && err.status === 501) {
          unsupported = true
          return
        }
        unchecked.push({
          kind: 'compose',
          label: app.name,
          detail: errorText(err),
        })
      }
    },
  )
  return { items, unchecked }
}

/** Tests the target, then finds what has a newest backup that failed on it. */
export async function findFailedBackups(
  targetId: string,
  shouldStop: () => boolean,
): Promise<{ items: RecoverItem[]; unchecked: Unchecked[] }> {
  await testFirst(targetId)
  const { items, unchecked } = await listResources(shouldStop)
  const failed: RecoverItem[] = []
  await pooled(items, shouldStop, async (item) => {
    try {
      if (failedOn(newestAttempt(await history(item)), targetId)) {
        failed.push(item)
      }
    } catch (err) {
      unchecked.push({
        kind: 'item',
        label: itemLabel(item),
        detail: errorText(err),
      })
    }
  })
  failed.sort((a, b) => a.id.localeCompare(b.id))
  unchecked.sort((a, b) => a.label.localeCompare(b.label))
  return { items: failed, unchecked }
}

function transient(err: unknown): boolean {
  return !(
    err instanceof ApiError &&
    err.status < 500 &&
    err.status !== 408 &&
    err.status !== 429
  )
}

async function waitFor(
  item: RecoverItem,
  id: string,
  shouldStop: () => boolean,
): Promise<Pick<RecoverResult, 'state' | 'detail'>> {
  const deadline = Date.now() + WAIT_LIMIT_MS
  for (;;) {
    try {
      const row = (await history(item)).find((r) => r.id === id)
      if (row && row.status !== 'running') {
        return { state: row.status === 'succeeded' ? 'succeeded' : 'failed' }
      }
    } catch (err) {
      if (!transient(err) || Date.now() >= deadline) {
        return { state: 'notChecked', detail: errorText(err) }
      }
    }
    if (shouldStop() || Date.now() >= deadline) return { state: 'stillRunning' }
    await new Promise((resolve) => setTimeout(resolve, POLL_MS))
  }
}

async function recoverOne(
  item: RecoverItem,
  targetId: string,
  onStart: () => void,
  shouldStop: () => boolean,
): Promise<Pick<RecoverResult, 'state' | 'detail'>> {
  // Read again right before starting: a second run must not double a backup.
  let last: Attempt | undefined
  try {
    last = newestAttempt(await history(item))
  } catch (err) {
    return { state: 'notChecked', detail: errorText(err) }
  }
  if (last?.status === 'running') return { state: 'alreadyRunning' }
  if (!failedOn(last, targetId)) return { state: 'notNeeded' }
  if (shouldStop()) return { state: 'waiting' }
  onStart()
  try {
    const started = await trigger(item, targetId)
    return await waitFor(item, started.id, shouldStop)
  } catch (err) {
    return { state: 'failed', detail: errorText(err) }
  }
}

/** Tests the target, then backs the items up one at a time. */
export async function runRecover(
  targetId: string,
  items: RecoverItem[],
  onChange: (results: RecoverResult[]) => void,
  shouldStop: () => boolean,
): Promise<RecoverResult[]> {
  await testFirst(targetId)
  let results: RecoverResult[] = items.map((i) => ({ ...i, state: 'waiting' }))
  const set = (next: RecoverResult) => {
    results = results.map((r) => (r.id === next.id ? next : r))
    onChange(results)
  }
  onChange(results)
  for (const item of items) {
    if (shouldStop()) break
    const done = await recoverOne(
      item,
      targetId,
      () => {
        set({ ...item, state: 'backingUp' })
      },
      shouldStop,
    )
    set({ ...item, ...done })
  }
  return results
}

// ref: f4e3ca8ab2b8
