// Queue an async function call and follow its delivery attempts (internal/api/function_triggers.go).

import { useQuery } from '@tanstack/react-query'
import { pollMs } from '@/lib/pollTier'
import { useApiMutation } from './useApiMutation'
import {
  request,
  triggerKeys,
  type FunctionInvocation,
} from './functionTriggers'
import { readSignal } from '../lib/apiRequest'

export interface AsyncCallInput {
  method: string
  path: string
  body: string
  content_type: string
}

// The list route is newest first and this is its largest page.
const FOLLOW_PAGE = 200

export function useEnqueueInvocation(name: string) {
  return useApiMutation({
    fn: (input: AsyncCallInput) =>
      request<FunctionInvocation>(
        `/api/v1/functions/${encodeURIComponent(name)}/invocations`,
        'queue function call',
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(input),
        },
      ),
    invalidate: [triggerKeys.all],
  })
}

/** Null once the call has left the queue history. Polls until it settles. */
export function useFollowInvocation(name: string, id: string) {
  return useQuery({
    queryKey: triggerKeys.call(name, id),
    queryFn: async ({ signal }) => {
      const { invocations } = await request<{
        invocations: FunctionInvocation[]
      }>(
        `/api/v1/function-invocations?function=${encodeURIComponent(name)}&limit=${FOLLOW_PAGE}`,
        'follow function call',
        { signal: readSignal(signal) },
      )
      return invocations.find((inv) => inv.id === id) ?? null
    },
    refetchInterval: (query) => {
      const inv = query.state.data
      const settled =
        inv === null || inv?.status === 'done' || inv?.status === 'dead'
      return settled ? false : pollMs('live')
    },
  })
}

// ref: 1b42c016332c
