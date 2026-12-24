// One request at a time over error groups picked for a status change, and its undo.
import type { ErrorStatus } from '../types/errorTracking'
import { ApiError } from './apiError'

export interface ErrorBulkItem {
  fingerprint: string
  title: string
  from: ErrorStatus
  to: ErrorStatus
  /** Read first and leave the group alone unless it still has `from`. */
  check: boolean
}

export type ErrorBulkState =
  'done' | 'changed' | 'gone' | 'refused' | 'unclear' | 'notSent'
export type ErrorBulkStop = 'auth' | 'forbidden' | 'limited'

export interface ErrorBulkResult {
  item: ErrorBulkItem
  state: ErrorBulkState
  message?: string
}

export interface ErrorBulkRequests {
  send: (fingerprint: string, status: ErrorStatus) => Promise<void>
  read: (fingerprint: string) => Promise<ErrorStatus>
}

export interface ErrorBulkRun {
  results: ErrorBulkResult[]
  stopped: ErrorBulkStop | null
}

interface Outcome {
  result: ErrorBulkResult
  stop: ErrorBulkStop | null
}

// A resolved group can come back on its own, so hiding it again needs a fresh read.
export function errorBulkItems(
  groups: { fingerprint: string; title: string; status: ErrorStatus }[],
  to: ErrorStatus,
): ErrorBulkItem[] {
  return groups
    .filter((g) => g.status !== to)
    .map((g) => ({
      fingerprint: g.fingerprint,
      title: g.title,
      from: g.status,
      to,
      check: g.status === 'resolved',
    }))
}

// Puts back the status each group had, only where this run's status still stands.
export function errorUndoItems(results: ErrorBulkResult[]): ErrorBulkItem[] {
  return results
    .filter((r) => r.state === 'done')
    .map(({ item }) => ({
      ...item,
      from: item.to,
      to: item.from,
      check: true,
    }))
}

// Every group needs the same ability, so one of these would repeat for all.
function stopFor(error: unknown): ErrorBulkStop | null {
  if (!(error instanceof ApiError)) return null
  if (error.status === 401) return 'auth'
  if (error.status === 403) return 'forbidden'
  return error.status === 429 ? 'limited' : null
}

function messageOf(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}

function isGone(error: unknown): boolean {
  return error instanceof ApiError && error.status === 404
}

async function one(
  item: ErrorBulkItem,
  requests: ErrorBulkRequests,
): Promise<Outcome> {
  const out = (
    state: ErrorBulkState,
    error?: unknown,
    stop: ErrorBulkStop | null = null,
  ): Outcome => ({
    result: {
      item,
      state,
      message: error === undefined ? undefined : messageOf(error),
    },
    stop,
  })
  if (item.check) {
    try {
      if ((await requests.read(item.fingerprint)) !== item.from) {
        return out('changed')
      }
    } catch (error) {
      if (isGone(error)) return out('gone')
      return out('notSent', error, stopFor(error))
    }
  }
  try {
    await requests.send(item.fingerprint, item.to)
    return out('done')
  } catch (error) {
    if (isGone(error)) return out('gone')
    if (error instanceof ApiError && error.status < 500) {
      return out('refused', error, stopFor(error))
    }
    // No clear answer: read again, never resend.
    try {
      if ((await requests.read(item.fingerprint)) === item.to) {
        return out('done')
      }
    } catch (readError) {
      return out('unclear', error, stopFor(readError))
    }
    return out('unclear', error)
  }
}

export async function runErrorBulk(
  items: ErrorBulkItem[],
  requests: ErrorBulkRequests,
  alive: () => boolean,
  onProgress: (processed: number) => void,
): Promise<ErrorBulkRun> {
  const results: ErrorBulkResult[] = []
  let stopped: ErrorBulkStop | null = null
  for (const item of items) {
    if (stopped || !alive()) {
      results.push({ item, state: 'notSent' })
      continue
    }
    const { result, stop } = await one(item, requests)
    results.push(result)
    stopped = stop
    onProgress(results.length)
  }
  return { results, stopped }
}

// ref: 86f31e0645e8
