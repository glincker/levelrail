// GET /api/v1/recovery, and the run that reruns its rows through existing routes.
import { readSignal } from '../lib/apiRequest'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import {
  recoveryUrl,
  rerunRequest,
  runRecovery,
  type Recovery,
  type RecoveryItem,
  type RecoveryQuery,
  type RunOptions,
  type StopReason,
} from '../lib/outageRecovery'
import { useApiMutation } from './useApiMutation'
import { withKeyedInit } from '../lib/idempotencyKey'

export const outageRecoveryKey = (query: RecoveryQuery | null) =>
  ['outage-recovery', query] as const

async function check(res: Response, what: string): Promise<Response> {
  if (res.ok) return res
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `${what} failed: ${String(res.status)}`),
  )
}

export async function fetchRecovery(
  query: RecoveryQuery,
  signal?: AbortSignal,
): Promise<Recovery> {
  const res = await fetch(recoveryUrl(query), { signal: readSignal(signal) })
  return (await (await check(res, 'read failures')).json()) as Recovery
}

// The body of a 2xx is not read: a parse error must not look like no answer.
async function sendRerun(item: RecoveryItem): Promise<void> {
  const request = rerunRequest(item)
  if (!request) throw new ApiError(400, item.name)
  const init: RequestInit = {
    method: 'POST',
    headers: request.body ? { 'Content-Type': 'application/json' } : undefined,
    body: request.body ? JSON.stringify(request.body) : undefined,
  }
  await withKeyedInit(request.path, init, async (keyed) => {
    await check(await fetch(request.path, keyed), 'rerun')
  })
}

// The window must not move under the reader, so only an explicit action re-reads.
export function useRecovery(query: RecoveryQuery | null) {
  return useQuery({
    queryKey: outageRecoveryKey(query),
    queryFn: ({ signal }) => fetchRecovery(query ?? { since: '24h' }, signal),
    enabled: query !== null,
    gcTime: 0,
    staleTime: Infinity,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })
}

/** Reads the window shown once more, keeping the same start and end. */
export function useCheckRecovery(query: RecoveryQuery | null) {
  const queryClient = useQueryClient()
  return useApiMutation<Recovery, Recovery>({
    fn: (shown) =>
      fetchRecovery({
        since: shown.since,
        until: shown.until,
        app: query?.app,
      }),
    invalidate: [],
    onSuccess: (data) => {
      queryClient.setQueryData(outageRecoveryKey(query), data)
    },
  })
}

type RunVars = Omit<RunOptions, 'requests'> & { items: RecoveryItem[] }

// Nothing is invalidated: a refetch would move the window being worked on.
export function useRecoveryRun(onEnd: (stopped: StopReason | null) => void) {
  return useApiMutation<StopReason | null, RunVars>({
    fn: ({ items, ...options }) =>
      runRecovery(items, {
        ...options,
        requests: { read: fetchRecovery, send: sendRerun },
      }),
    invalidate: [],
    onSuccess: onEnd,
  })
}

// ref: 74a81c291fcd
