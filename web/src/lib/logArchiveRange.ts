import type { LogArchiveObject, LogArchiveObjectsPage } from '../types/storage'
import { ApiError, readErrorMessage } from './apiError'

// Mirrors `logs fetch --from --to --grep` (cmd/levelrail-cli/logs_archive_range.go).

const HOUR_MS = 3_600_000
const CHUNK_SUFFIX = '.ndjson.gz'
const MAX_TRIES = 5
const MAX_WAIT_MS = 60_000

// The whole file is built in memory, so the unpacked size is bounded.
export const RANGE_MAX_BYTES =
  Number(import.meta.env.VITE_LOG_RANGE_MAX_BYTES) || 100 * 1024 * 1024

export class RangeTooLargeError extends Error {}

export interface LogChunk {
  key: string
  startMs: number
}

export function archiveObjectsUrl(
  target: string,
  app: string,
  cursor = '',
): string {
  const q = new URLSearchParams({ target_id: target })
  if (app !== '') q.set('app', app)
  if (cursor !== '') q.set('cursor', cursor)
  return `/api/v1/log-archive/objects?${q.toString()}`
}

export function logArchiveDownloadUrl(target: string, key: string): string {
  return `/api/v1/log-archive/objects/download?target_id=${encodeURIComponent(target)}&key=${encodeURIComponent(key)}`
}

// A chunk is named by its first line in unix nanoseconds and never crosses an
// hour, so earlier chunks of the first hour are kept.
export function selectChunks(
  objects: LogArchiveObject[],
  fromMs: number,
  toMs: number,
): LogChunk[] {
  const first = Math.floor(fromMs / HOUR_MS) * HOUR_MS
  const byKey = new Map<string, LogChunk>()
  for (const { key } of objects) {
    const base = key.slice(key.lastIndexOf('/') + 1)
    if (!base.endsWith(CHUNK_SUFFIX)) continue
    const digits = base.slice(0, -CHUNK_SUFFIX.length)
    if (!/^\d+$/.test(digits)) continue
    const startMs = Number(digits.slice(0, -6))
    if (startMs >= first && startMs < toMs) byKey.set(key, { key, startMs })
  }
  return [...byKey.values()].sort(
    (a, b) => a.startMs - b.startMs || a.key.localeCompare(b.key),
  )
}

async function get(url: string, signal?: AbortSignal): Promise<Response> {
  for (let attempt = 1; ; attempt++) {
    const res = await fetch(url, { signal })
    if (res.ok) return res
    if (res.status !== 429 || attempt >= MAX_TRIES) {
      throw new ApiError(
        res.status,
        await readErrorMessage(res, `download logs failed: ${res.status}`),
      )
    }
    const seconds = Number(res.headers.get('Retry-After')) || 1
    await new Promise((done) =>
      setTimeout(done, Math.min(seconds * 1000, MAX_WAIT_MS)),
    )
  }
}

async function listAll(
  target: string,
  app: string,
  signal?: AbortSignal,
): Promise<LogArchiveObject[]> {
  const all: LogArchiveObject[] = []
  const seen = new Set<string>()
  let cursor = ''
  for (;;) {
    const res = await get(archiveObjectsUrl(target, app, cursor), signal)
    const page = (await res.json()) as LogArchiveObjectsPage
    all.push(...page.objects)
    if (!page.next) return all
    if (seen.has(page.next)) {
      throw new Error('the server listing does not end')
    }
    seen.add(page.next)
    cursor = page.next
  }
}

async function gunzip(data: ArrayBuffer, limit: number): Promise<string> {
  const stream = new DecompressionStream('gzip')
  const writer = stream.writable.getWriter()
  // A damaged object surfaces on the reader, so these rejections repeat it.
  writer.write(new Uint8Array(data)).catch(() => {})
  writer.close().catch(() => {})
  const reader = stream.readable.getReader()
  const decoder = new TextDecoder()
  let text = ''
  let size = 0
  for (;;) {
    const { done, value } = await reader.read()
    if (done) return text + decoder.decode()
    size += value.byteLength
    if (size > limit) {
      await reader.cancel()
      throw new RangeTooLargeError()
    }
    text += decoder.decode(value, { stream: true })
  }
}

interface RangeFilter {
  app: string
  fromMs: number
  toMs: number
  grep: string
}

export function matchingLines(text: string, f: RangeFilter): string[] {
  return text.split('\n').filter((line) => {
    if (line === '') return false
    const entry = JSON.parse(line) as {
      resource?: string
      ts?: string
      message?: string
    }
    const at = Date.parse(entry.ts ?? '')
    if (Number.isNaN(at)) throw new Error('a line has no valid time')
    return (
      entry.resource === `service:${f.app}` &&
      at >= f.fromMs &&
      at < f.toMs &&
      (entry.message ?? '').includes(f.grep)
    )
  })
}

export interface LogRangeResult {
  blob: Blob
  lines: number
}

// Any unreadable object fails the whole run, so a partial file is never saved.
export async function fetchLogRange(
  o: RangeFilter & {
    target: string
    maxBytes?: number
    signal?: AbortSignal
  },
): Promise<LogRangeResult> {
  const chunks = selectChunks(
    await listAll(o.target, o.app, o.signal),
    o.fromMs,
    o.toMs,
  )
  let budget = o.maxBytes ?? RANGE_MAX_BYTES
  const parts: string[] = []
  let lines = 0
  // Overlapping dumps store a line twice, only ever within one hour.
  const written = new Set<string>()
  let hour = Number.NaN
  for (const chunk of chunks) {
    const chunkHour = Math.floor(chunk.startMs / HOUR_MS)
    if (chunkHour !== hour) written.clear()
    hour = chunkHour
    const res = await get(logArchiveDownloadUrl(o.target, chunk.key), o.signal)
    const text = await gunzip(await res.arrayBuffer(), budget)
    budget -= text.length
    const fresh = matchingLines(text, o).filter((l) => !written.has(l))
    for (const line of fresh) written.add(line)
    if (fresh.length > 0) parts.push(`${fresh.join('\n')}\n`)
    lines += fresh.length
  }
  return { blob: new Blob(parts, { type: 'application/x-ndjson' }), lines }
}

// ref: cb621f5ca015
