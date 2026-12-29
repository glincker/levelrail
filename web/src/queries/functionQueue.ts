// Per function queue status and actions (internal/api/function_queue.go).

import { useQuery } from '@tanstack/react-query'
import { pollMs } from '@/lib/pollTier'
import { request, triggerKeys } from './functionTriggers'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export type FunctionQueueHold =
  'stopped' | 'spend_limit' | 'server_offline' | 'deploying' | 'timeouts'

export interface FunctionQueue {
  function: string
  waiting: number
  running: number
  given_up: number
  retryable: number
  given_up_last_day: number
  hold?: FunctionQueueHold
  oldest_waiting_at?: string
  next_probe_at?: string
  last_give_up_note?: string
  up_to_id?: string
  held_max: number
}

export type FunctionQueueAction =
  | { verb: 'release' | 'skip' }
  | { verb: 'retry'; count: number }
  | { verb: 'drop'; up_to_id: string; waiting: number }

const queuePath = (name: string) =>
  `/api/v1/functions/${encodeURIComponent(name)}/queue`

export function useFunctionQueue(name: string) {
  return useQuery({
    queryKey: [...triggerKeys.all, 'queue', name],
    queryFn: ({ signal }) =>
      request<FunctionQueue>(queuePath(name), 'fetch function queue', {
        signal: readSignal(signal),
      }),
    refetchInterval: pollMs('active'),
  })
}

export function useFunctionQueueAction(name: string) {
  return useApiMutation({
    fn: ({ verb, ...body }: FunctionQueueAction) =>
      request<{ calls: number; left?: number }>(
        `${queuePath(name)}/${verb}`,
        `${verb} function queue`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        },
      ),
    invalidate: [triggerKeys.all],
  })
}

// ref: 04af4c08d6ac
