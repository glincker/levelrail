// Reading an import file and planning what it would change in a function's key-value store.

export const KV_EXPORT_FORMAT = 'levelrail.function-kv/1'
/** The most keys one list call returns; a longer store cannot be listed whole. */
export const KV_LIST_PAGE = 500

export interface KVFileEntry {
  key: string
  value: string
  ttl_seconds?: number
}

export type KVFileProblem = 'utf8' | 'json' | 'shape' | 'notText' | 'duplicate'

export class KVFileError extends Error {
  problem: KVFileProblem
  key: string
  constructor(problem: KVFileProblem, key = '') {
    super(problem)
    this.problem = problem
    this.key = key
  }
}

export interface KVLimitsInfo {
  max_key_bytes: number
  max_value_bytes: number
  max_keys: number
  max_total_bytes: number
  max_ttl_seconds: number
}

export interface KVStored {
  value: string
  expires_at?: string
}

export type KVAction = 'new' | 'changed' | 'unchanged' | 'tooLarge' | 'refused'

export interface KVPlanRow {
  entry: KVFileEntry
  action: KVAction
  size: number
  old?: KVStored
}

export interface KVPlan {
  rows: KVPlanRow[]
  blocked: 'keys' | 'bytes' | null
  limit: number
}

const byteLength = (s: string) => new TextEncoder().encode(s).length

// JSON.parse keeps the last of two equal keys in silence, so object files are scanned once more.
function topLevelKeys(text: string): string[] {
  const keys: string[] = []
  const token = /"(?:[^"\\]|\\.)*"|[{}[\]]/g
  const colon = /\s*:/y
  let depth = 0
  for (let m = token.exec(text); m; m = token.exec(text)) {
    const s = m[0]
    if (s === '{' || s === '[') depth++
    else if (s === '}' || s === ']') depth--
    else if (depth === 1) {
      colon.lastIndex = token.lastIndex
      if (colon.test(text)) keys.push(JSON.parse(s) as string)
    }
  }
  return keys
}

const isObject = (v: unknown): v is Record<string, unknown> =>
  typeof v === 'object' && v !== null && !Array.isArray(v)

function listEntry(item: unknown): KVFileEntry {
  if (!isObject(item) || typeof item.key !== 'string') {
    throw new KVFileError('shape')
  }
  const { key, value, ttl_seconds: ttl, ...rest } = item
  if (Object.keys(rest).length > 0) throw new KVFileError('shape', key)
  if (typeof value !== 'string') throw new KVFileError('notText', key)
  if (ttl === undefined) return { key, value }
  if (typeof ttl !== 'number' || !Number.isInteger(ttl)) {
    throw new KVFileError('shape', key)
  }
  return { key, value, ttl_seconds: ttl }
}

/** Accepts an export file, an object of key to value, or a list of {key, value, ttl_seconds}. */
export function parseKVFile(data: ArrayBuffer): KVFileEntry[] {
  let text: string
  try {
    text = new TextDecoder('utf-8', { fatal: true }).decode(data)
  } catch {
    throw new KVFileError('utf8')
  }
  let doc: unknown
  try {
    doc = JSON.parse(text)
  } catch {
    throw new KVFileError('json')
  }
  let entries: KVFileEntry[]
  if (Array.isArray(doc)) {
    entries = doc.map(listEntry)
  } else if (isObject(doc)) {
    const seenNames = new Set<string>()
    for (const k of topLevelKeys(text)) {
      if (seenNames.has(k)) throw new KVFileError('duplicate', k)
      seenNames.add(k)
    }
    if (doc.format === KV_EXPORT_FORMAT && Array.isArray(doc.keys)) {
      entries = doc.keys.map(listEntry)
    } else {
      entries = Object.entries(doc).map(([key, value]) => {
        if (typeof value !== 'string') throw new KVFileError('notText', key)
        return { key, value }
      })
    }
  } else {
    throw new KVFileError('shape')
  }
  const seen = new Set<string>()
  for (const e of entries) {
    if (seen.has(e.key)) throw new KVFileError('duplicate', e.key)
    seen.add(e.key)
  }
  return entries
}

/** True when the entry would pass the server's limits, so its stored value is worth reading. */
export function entryRefusal(
  e: KVFileEntry,
  limits: KVLimitsInfo,
): 'tooLarge' | 'refused' | null {
  const keyBytes = byteLength(e.key)
  if (keyBytes === 0 || keyBytes > limits.max_key_bytes) return 'refused'
  if (byteLength(e.value) > limits.max_value_bytes) return 'tooLarge'
  const ttl = e.ttl_seconds ?? 0
  if (ttl < 0 || ttl > limits.max_ttl_seconds) return 'refused'
  return null
}

export function planKVImport(
  entries: KVFileEntry[],
  stored: ReadonlyMap<string, KVStored>,
  usage: { count: number; bytes: number; limits: KVLimitsInfo },
  replace: boolean,
): KVPlan {
  let keys = usage.count
  let bytes = usage.bytes
  const rows = entries.map((entry): KVPlanRow => {
    const size = byteLength(entry.value)
    const refusal = entryRefusal(entry, usage.limits)
    if (refusal) return { entry, action: refusal, size }
    const old = stored.get(entry.key)
    if (!old) {
      keys++
      bytes += byteLength(entry.key) + size
      return { entry, action: 'new', size }
    }
    const same =
      old.value === entry.value &&
      Boolean(old.expires_at) === (entry.ttl_seconds ?? 0) > 0
    if (same) return { entry, action: 'unchanged', size, old }
    if (replace) bytes += size - byteLength(old.value)
    return { entry, action: 'changed', size, old }
  })
  const { max_keys: maxKeys, max_total_bytes: maxBytes } = usage.limits
  if (maxKeys > 0 && keys > maxKeys) {
    return { rows, blocked: 'keys', limit: maxKeys }
  }
  if (maxBytes > 0 && bytes > maxBytes) {
    return { rows, blocked: 'bytes', limit: maxBytes }
  }
  return { rows, blocked: null, limit: 0 }
}

export function rowsToWrite(plan: KVPlan, replace: boolean): KVPlanRow[] {
  if (plan.blocked) return []
  return plan.rows.filter(
    (r) => r.action === 'new' || (replace && r.action === 'changed'),
  )
}

// ref: 510666883353
