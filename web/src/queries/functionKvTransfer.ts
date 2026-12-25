// Export and import of a function's key-value store, over the same endpoints as the single key editor.

import { ApiError, readErrorMessage } from '../lib/apiError'
import {
  entryRefusal,
  KV_EXPORT_FORMAT,
  KV_LIST_PAGE,
  parseKVFile,
  rowsToWrite,
  type KVFileEntry,
  type KVPlan,
  type KVPlanRow,
  type KVStored,
} from '../lib/functionKvTransfer'
import { fetchKVValue, kvKeys, type KVList } from './functionKv'
import { useApiMutation } from './useApiMutation'

const base = (name: string) =>
  `/api/v1/functions/${encodeURIComponent(name)}/kv`

async function listPage(name: string, prefix: string): Promise<KVList> {
  const res = await fetch(
    `${base(name)}?limit=${KV_LIST_PAGE}&prefix=${encodeURIComponent(prefix)}`,
  )
  if (!res.ok) {
    throw new ApiError(res.status, await readErrorMessage(res, 'list keys'))
  }
  return (await res.json()) as KVList
}

export interface KVExportRequest {
  prefix: string
  /** Aborted when the dialog closes, so nothing is downloaded after that. */
  signal: AbortSignal
}

async function readStored(name: string, key: string) {
  try {
    return await fetchKVValue(name, key)
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) return null
    throw err
  }
}

const statusOf = (err: unknown) => (err instanceof ApiError ? err.status : 0)
const stopsRun = (status: number) =>
  status === 401 || status === 403 || status === 429

export class KVTooManyToExport extends Error {
  count: number
  constructor(count: number) {
    super('too many keys')
    this.count = count
  }
}

export class KVStoreOff extends Error {}

export interface KVExportResult {
  json: string
  exported: number
  skipped: string[]
}

export function useExportKV(name: string) {
  return useApiMutation<KVExportResult, KVExportRequest>({
    fn: async ({ prefix, signal }) => {
      const list = await listPage(name, prefix)
      if (
        list.keys.length >= KV_LIST_PAGE &&
        (prefix !== '' || list.count > list.keys.length)
      ) {
        throw new KVTooManyToExport(list.count)
      }
      const keys: KVFileEntry[] = []
      const skipped: string[] = []
      const encoder = new TextEncoder()
      for (const { key } of list.keys) {
        // The server's prefix match ignores letter case.
        if (!key.startsWith(prefix)) continue
        signal.throwIfAborted()
        const v = await readStored(name, key)
        // A size mismatch means the value is not text and arrived damaged.
        if (!v || encoder.encode(v.value).length !== v.size) {
          skipped.push(key)
          continue
        }
        if (!v.expires_at) {
          keys.push({ key, value: v.value })
          continue
        }
        const left = Math.floor((Date.parse(v.expires_at) - Date.now()) / 1000)
        if (left > 0) keys.push({ key, value: v.value, ttl_seconds: left })
        else skipped.push(key)
      }
      signal.throwIfAborted()
      const doc = {
        format: KV_EXPORT_FORMAT,
        function: name,
        exported_at: new Date().toISOString(),
        keys,
        skipped: skipped.map((key) => ({ key })),
      }
      return {
        json: `${JSON.stringify(doc, null, 2)}\n`,
        exported: keys.length,
        skipped,
      }
    },
    invalidate: [],
  })
}

export interface KVImportSource {
  entries: KVFileEntry[]
  stored: Map<string, KVStored>
  usage: KVList
}

/** Reads the file and the current values it would meet; writes nothing. */
export function useReadKVImport(name: string) {
  return useApiMutation<KVImportSource, File>({
    fn: async (file) => {
      const entries = parseKVFile(await file.arrayBuffer())
      const usage = await listPage(name, '')
      if (!usage.enabled) throw new KVStoreOff()
      const listed = new Set(usage.keys.map((k) => k.key))
      const complete = usage.keys.length >= usage.count
      const stored = new Map<string, KVStored>()
      for (const e of entries) {
        if (entryRefusal(e, usage.limits)) continue
        if (complete && !listed.has(e.key)) continue
        const v = await readStored(name, e.key)
        if (v) stored.set(e.key, v)
      }
      return { entries, stored, usage }
    },
    invalidate: [],
  })
}

export type KVWriteStatus = 'stored' | 'skipped' | 'failed' | 'unconfirmed'

export interface KVWriteResult {
  key: string
  status: KVWriteStatus
  reason?: string
}

export interface KVImportOutcome {
  results: KVWriteResult[]
  stopped: string | null
  notSent: number
}

async function stillAsPlanned(
  name: string,
  row: KVPlanRow,
  absent: ReadonlySet<string> | null,
): Promise<boolean> {
  if (!row.old && absent) return !absent.has(row.entry.key)
  const now = await readStored(name, row.entry.key)
  if (!row.old) return now === null
  return (
    now !== null &&
    now.value === row.old.value &&
    Boolean(now.expires_at) === Boolean(row.old.expires_at)
  )
}

async function writeRow(name: string, entry: KVFileEntry): Promise<void> {
  const res = await fetch(`${base(name)}/value`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      key: entry.key,
      value: entry.value,
      ttl_seconds: entry.ttl_seconds ?? 0,
    }),
  })
  if (!res.ok) {
    throw new ApiError(res.status, await readErrorMessage(res, 'save key'))
  }
}

// Each write is sent once; an unclear answer is settled by reading the key back.
async function applyImport(
  name: string,
  rows: KVPlanRow[],
): Promise<KVImportOutcome> {
  const results: KVWriteResult[] = []
  const message = (err: unknown) =>
    err instanceof Error ? err.message : String(err)
  const stop = (stopped: string, done: number): KVImportOutcome => ({
    results,
    stopped,
    notSent: rows.length - done,
  })
  let absent: Set<string> | null = null
  try {
    const list = await listPage(name, '')
    if (list.keys.length >= list.count) {
      absent = new Set(list.keys.map((k) => k.key))
    }
  } catch (err) {
    return stop(message(err), 0)
  }
  for (const [i, row] of rows.entries()) {
    const { key } = row.entry
    try {
      if (!(await stillAsPlanned(name, row, absent))) {
        results.push({ key, status: 'skipped' })
        continue
      }
    } catch (err) {
      return stop(message(err), i)
    }
    try {
      await writeRow(name, row.entry)
      results.push({ key, status: 'stored' })
    } catch (err) {
      const status = statusOf(err)
      const unclear =
        status === 0 || (status >= 500 && status !== 501 && status !== 507)
      if (!unclear) {
        results.push({ key, status: 'failed', reason: message(err) })
        if (stopsRun(status) || status === 501 || status === 507) {
          return stop(message(err), i + 1)
        }
        continue
      }
      const back = await readStored(name, key).catch(() => null)
      if (
        back?.value === row.entry.value &&
        Boolean(back.expires_at) === (row.entry.ttl_seconds ?? 0) > 0
      ) {
        results.push({ key, status: 'stored' })
        continue
      }
      results.push({ key, status: 'unconfirmed', reason: message(err) })
      return stop(message(err), i + 1)
    }
  }
  return { results, stopped: null, notSent: 0 }
}

export function useApplyKVImport(name: string) {
  return useApiMutation<KVImportOutcome, { plan: KVPlan; replace: boolean }>({
    fn: ({ plan, replace }) => applyImport(name, rowsToWrite(plan, replace)),
    invalidate: [kvKeys.all(name)],
  })
}

// ref: 55a14cf5700d
