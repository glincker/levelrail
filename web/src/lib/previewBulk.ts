// One request at a time over ticked previews: extend, stop or remove.
import {
  fetchPreviewsOverview,
  type PreviewsOverviewData,
} from '../queries/previewsOverview'
import { teardownPreviewEnvironment } from '../queries/previewEnvironments'
import type { PreviewEnvironment } from '../types/previewEnvironment'
import { ApiError, readErrorMessage } from './apiError'

export const EXTEND_HOURS = 24

export type PreviewBulkAction = 'extend' | 'stop' | 'remove'
export type PreviewBulkState =
  'done' | 'gone' | 'partial' | 'refused' | 'unclear' | 'notSent'
export type PreviewBulkStop = 'auth' | 'forbidden' | 'limited'

export interface PreviewBulkResult {
  id: string
  state: PreviewBulkState
  message?: string
  expiresAt?: string
}

export interface PreviewBulkRun {
  results: PreviewBulkResult[]
  stopped: PreviewBulkStop | null
  /** The list after the run, null when it could not be read. */
  after: PreviewsOverviewData | null
}

interface Step {
  result: PreviewBulkResult
  stop: PreviewBulkStop | null
}

// The server only stops a running or failed preview that is not stopped yet.
export function canStop(p: PreviewEnvironment): boolean {
  return (p.status === 'active' || p.status === 'failed') && !p.stopped
}

export function nextOldest(
  previews: PreviewEnvironment[],
  ticked: ReadonlySet<string>,
): PreviewEnvironment | undefined {
  return previews
    .filter((p) => !ticked.has(p.preview_app_id))
    .sort((a, b) => Date.parse(a.created_at) - Date.parse(b.created_at))[0]
}

function stopFor(error: unknown): PreviewBulkStop | null {
  if (!(error instanceof ApiError)) return null
  if (error.status === 401) return 'auth'
  if (error.status === 403) return 'forbidden'
  return error.status === 429 ? 'limited' : null
}

async function post(
  p: PreviewEnvironment,
  verb: 'extend' | 'stop',
): Promise<PreviewEnvironment> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(p.app_name)}/previews/${p.pr_number}/${verb}`,
    verb === 'extend'
      ? {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ hours: EXTEND_HOURS }),
        }
      : { method: 'POST' },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${verb} preview failed: ${res.status}`),
    )
  }
  return (await res.json()) as PreviewEnvironment
}

async function readRow(id: string): Promise<PreviewEnvironment | undefined> {
  const data = await fetchPreviewsOverview()
  return data.previews.find((p) => p.preview_app_id === id)
}

// A removal can succeed only in part, so the list decides whether it is gone.
async function remove(p: PreviewEnvironment): Promise<Step> {
  const id = p.preview_app_id
  await teardownPreviewEnvironment(p.app_name, p.pr_number)
  try {
    const row = await readRow(id)
    return {
      result: row
        ? { id, state: 'partial', message: row.status_reason }
        : { id, state: 'done' },
      stop: null,
    }
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error)
    return { result: { id, state: 'unclear', message }, stop: stopFor(error) }
  }
}

// No clear answer: read again, never resend.
async function reread(
  action: PreviewBulkAction,
  p: PreviewEnvironment,
  message: string,
): Promise<Step> {
  const id = p.preview_app_id
  const unclear: PreviewBulkResult = { id, state: 'unclear', message }
  try {
    const row = await readRow(id)
    if (!row) return { result: { id, state: 'gone' }, stop: null }
    if (action === 'stop' && row.stopped) {
      return { result: { id, state: 'done' }, stop: null }
    }
    // A push moves the expiry too, so only an unchanged row proves the extend.
    if (
      action === 'extend' &&
      row.updated_at === p.updated_at &&
      Date.parse(row.expires_at ?? '') > Date.parse(p.expires_at ?? '')
    ) {
      return {
        result: { id, state: 'done', expiresAt: row.expires_at },
        stop: null,
      }
    }
    return { result: unclear, stop: null }
  } catch (error) {
    return { result: unclear, stop: stopFor(error) }
  }
}

async function one(
  action: PreviewBulkAction,
  p: PreviewEnvironment,
): Promise<Step> {
  const id = p.preview_app_id
  try {
    if (action === 'remove') return await remove(p)
    const out = await post(p, action)
    return {
      result: {
        id,
        state: 'done',
        expiresAt: action === 'extend' ? out.expires_at : undefined,
      },
      stop: null,
    }
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error)
    if (error instanceof ApiError && error.status < 500) {
      const state = error.status === 404 ? 'gone' : 'refused'
      return { result: { id, state, message }, stop: stopFor(error) }
    }
    return reread(action, p, message)
  }
}

export async function runPreviewBulk(
  action: PreviewBulkAction,
  items: PreviewEnvironment[],
  alive: () => boolean,
  onProgress: (sent: number) => void,
): Promise<PreviewBulkRun> {
  const results: PreviewBulkResult[] = []
  let stopped: PreviewBulkStop | null = null
  for (const item of items) {
    if (stopped || !alive()) {
      results.push({ id: item.preview_app_id, state: 'notSent' })
      continue
    }
    const { result, stop } = await one(action, item)
    results.push(result)
    stopped = stop
    onProgress(results.length)
  }
  let after: PreviewsOverviewData | null = null
  if (alive()) {
    try {
      after = await fetchPreviewsOverview()
    } catch {
      after = null
    }
  }
  return { results, stopped, after }
}

// ref: 4f823fe41374
