// One request at a time over ticked submissions: mark spam, unmark, or delete.
import { ApiError } from './apiError'

export type FormBulkAction = 'spam' | 'unspam' | 'delete'
export type FormBulkState = 'done' | 'gone' | 'refused' | 'unclear' | 'notSent'
export type FormBulkStop = 'auth' | 'forbidden' | 'limited'

export interface FormBulkResult {
  id: number
  state: FormBulkState
  message?: string
}

export interface FormBulkRequests {
  send: (id: number) => Promise<void>
  /** The submission as the server has it now, null when it is not there. */
  read: (id: number) => Promise<{ spam: boolean } | null>
}

export interface FormBulkRun {
  results: FormBulkResult[]
  stopped: FormBulkStop | null
}

// Every submission needs the same ability, so one of these would repeat for all.
function stopFor(error: unknown): FormBulkStop | null {
  if (!(error instanceof ApiError)) return null
  if (error.status === 401) return 'auth'
  if (error.status === 403) return 'forbidden'
  return error.status === 429 ? 'limited' : null
}

async function one(
  action: FormBulkAction,
  id: number,
  requests: FormBulkRequests,
): Promise<{ result: FormBulkResult; stop: FormBulkStop | null }> {
  try {
    await requests.send(id)
    return { result: { id, state: 'done' }, stop: null }
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error)
    if (error instanceof ApiError && error.status < 500) {
      const state =
        action === 'delete' && error.status === 404 ? 'gone' : 'refused'
      return { result: { id, state, message }, stop: stopFor(error) }
    }
    // No clear answer: read again, never resend.
    try {
      const now = await requests.read(id)
      if (action === 'delete') {
        if (!now) return { result: { id, state: 'gone' }, stop: null }
      } else if (now && now.spam === (action === 'spam')) {
        return { result: { id, state: 'done' }, stop: null }
      }
    } catch (readError) {
      return {
        result: { id, state: 'unclear', message },
        stop: stopFor(readError),
      }
    }
    return { result: { id, state: 'unclear', message }, stop: null }
  }
}

export async function runFormBulk(
  action: FormBulkAction,
  ids: number[],
  requests: FormBulkRequests,
  alive: () => boolean,
  onProgress: (sent: number) => void,
): Promise<FormBulkRun> {
  const results: FormBulkResult[] = []
  let stopped: FormBulkStop | null = null
  for (const id of ids) {
    if (stopped || !alive()) {
      results.push({ id, state: 'notSent' })
      continue
    }
    const { result, stop } = await one(action, id, requests)
    results.push(result)
    stopped = stop
    onProgress(results.length)
  }
  return { results, stopped }
}

// ref: af8103a8070c
