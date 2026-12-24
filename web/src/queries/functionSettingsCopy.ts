// Copies one function's limits to others, over the settings and app endpoints.

import { ApiError, readErrorMessage } from '../lib/apiError'
import {
  settingChanges,
  settingValue,
  swapRefuses,
  type CopyBlock,
  type CopyChange,
  type CopyField,
  type CopyPlanRow,
} from '../lib/functionSettingsCopy'
import { appKeys } from './apps'
import { functionControlKeys, type FunctionSettings } from './functionControls'
import { useApiMutation } from './useApiMutation'

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `request failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

const settingsPath = (name: string) =>
  `/api/v1/functions/${encodeURIComponent(name)}/settings`
const appPath = (name: string) => `/api/v1/apps/${encodeURIComponent(name)}`

const put = (body: object): RequestInit => ({
  method: 'PUT',
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify(body),
})

const readSettings = (name: string) =>
  request<FunctionSettings>(settingsPath(name))

const statusOf = (err: unknown) => (err instanceof ApiError ? err.status : 0)
const stopsRun = (status: number) =>
  status === 401 || status === 403 || status === 429
const message = (err: unknown) =>
  err instanceof Error ? err.message : String(err)

interface AppInfo {
  environment_id?: string
  resources?: { swap_memory_bytes?: number }
}

async function memoryBlock(
  name: string,
  memory: number,
): Promise<CopyBlock | null> {
  const app = await request<AppInfo>(appPath(name))
  if (swapRefuses(app.resources?.swap_memory_bytes, memory)) return 'swap'
  try {
    const p = await request<{ protected: boolean }>(
      `${appPath(name)}/protection`,
    )
    if (p.protected) return 'protected'
  } catch (err) {
    if (statusOf(err) !== 501) throw err
  }
  if (!app.environment_id) return null
  try {
    const envs = await request<{ id: string; protected: boolean }[]>(
      '/api/v1/environments',
    )
    const env = envs.find((e) => e.id === app.environment_id)
    return env?.protected ? 'environment' : null
  } catch (err) {
    // Without access to environments the server still refuses the write itself.
    const status = statusOf(err)
    if (status === 0 || status === 401 || status === 429) throw err
    return null
  }
}

const memoryChange = (changes: CopyChange[]) =>
  changes.find((c) => c.field === 'memory')?.to

export function useCopyPlan(source: string) {
  return useApiMutation<
    CopyPlanRow[],
    { targets: string[]; fields: CopyField[] }
  >({
    fn: async ({ targets, fields }) => {
      const from = await readSettings(source)
      const rows: CopyPlanRow[] = []
      for (const name of targets) {
        try {
          const changes = settingChanges(from, await readSettings(name), fields)
          const memory = memoryChange(changes)
          const blocked =
            memory === undefined ? null : await memoryBlock(name, memory)
          rows.push(
            blocked ? { name, changes: [], blocked } : { name, changes },
          )
        } catch (err) {
          const status = statusOf(err)
          if (status === 0 || stopsRun(status)) throw err
          rows.push({ name, changes: [], error: message(err) })
        }
      }
      return rows
    },
    invalidate: [],
  })
}

export type CopyStatus =
  'updated' | 'skipped' | 'failed' | 'unconfirmed' | 'notSent'

export interface CopyResult {
  name: string
  status: CopyStatus
  reason?: string
  blocked?: CopyBlock
  /** What did reach the server when the function is only half changed. */
  saved?: CopyField[]
}

const matches = (
  s: FunctionSettings,
  changes: CopyChange[],
  side: 'from' | 'to',
) => changes.every((c) => settingValue(s, c.field) === c[side])

class HalfSaved extends Error {
  saved: CopyField[]
  constructor(cause: unknown, saved: CopyField[]) {
    super(message(cause), { cause })
    this.saved = saved
  }
}

// Memory goes first, as the write a server can refuse. It lives on the app, whose resources are replaced whole.
async function writeChanges(name: string, changes: CopyChange[]) {
  const value = (field: CopyField) => changes.find((c) => c.field === field)?.to
  const timeout = value('timeout')
  const concurrency = value('concurrency')
  const memory = value('memory')
  if (memory !== undefined) {
    const app = await request<{ resources?: object }>(appPath(name))
    await request(
      appPath(name),
      put({ resources: { ...app.resources, memory_bytes: memory } }),
    )
  }
  if (timeout === undefined && concurrency === undefined) return
  try {
    await request(
      settingsPath(name),
      put({
        request_timeout_seconds: timeout,
        max_concurrency: concurrency,
      }),
    )
  } catch (err) {
    if (memory === undefined) throw err
    throw new HalfSaved(err, ['memory'])
  }
}

async function copyOne(
  row: CopyPlanRow,
): Promise<{ result: CopyResult; stop: boolean }> {
  const { name, changes } = row
  const done = (
    status: CopyStatus,
    extra: Partial<CopyResult> = {},
    stop = false,
  ) => ({ result: { name, status, ...extra }, stop })
  try {
    if (!matches(await readSettings(name), changes, 'from')) {
      return done('skipped')
    }
    const memory = memoryChange(changes)
    if (memory !== undefined) {
      const blocked = await memoryBlock(name, memory)
      if (blocked) return done('skipped', { blocked })
    }
  } catch (err) {
    const status = statusOf(err)
    return done(
      'failed',
      { reason: message(err) },
      status === 0 || stopsRun(status),
    )
  }
  try {
    await writeChanges(name, changes)
    return done('updated')
  } catch (thrown) {
    const half = thrown instanceof HalfSaved ? thrown : null
    const err = half ? half.cause : thrown
    const extra = { reason: message(err), saved: half?.saved }
    const status = statusOf(err)
    if (status !== 0 && (status < 500 || status === 501)) {
      return done('failed', extra, stopsRun(status))
    }
    const back = await readSettings(name).catch(() => null)
    if (back && matches(back, changes, 'to')) return done('updated')
    return done('unconfirmed', extra, true)
  }
}

export function useApplyCopy() {
  return useApiMutation<CopyResult[], CopyPlanRow[]>({
    fn: async (rows) => {
      const results: CopyResult[] = []
      let stopped = false
      for (const row of rows) {
        if (row.changes.length === 0) continue
        if (stopped) {
          results.push({ name: row.name, status: 'notSent' })
          continue
        }
        const { result, stop } = await copyOne(row)
        results.push(result)
        stopped = stop
      }
      return results
    },
    invalidate: (rows) =>
      rows.flatMap((r) => [
        functionControlKeys.settings(r.name),
        appKeys.detail(r.name),
      ]),
  })
}

// ref: 952b7d4f62fa
