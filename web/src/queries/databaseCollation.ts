import { useEffect } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { databaseKeys } from './databases'
import { useApiMutation } from './useApiMutation'

const RUNNING_POLL_INTERVAL_MS = 3_000

export type CollationState = 'ok' | 'changed' | 'unknown' | 'unreadable'

export interface CollationIndex {
  database: string
  schema: string
  table: string
  index: string
  bytes: number
  blocking: boolean
  leftover?: boolean
}

export interface CollationProblem {
  kind: string
  database: string
  message: string
}

export interface CollationRun {
  id: string
  status: 'running' | 'succeeded' | 'incomplete' | 'canceled' | 'failed'
  error?: string
  stopping: boolean
  total: number
  done: number
  current?: string
  problems?: CollationProblem[]
}

export interface CollationCheck {
  database: string
  state: CollationState
  indexes: number
  bytes: number
  blocking: number
  leftovers: number
  free_bytes: number
  need_bytes: number
  read_copies: number
  databases: {
    name: string
    state: CollationState
    recorded?: string
    actual?: string
    indexes: number
  }[]
  rebuild: CollationIndex[]
  unusable?: CollationIndex[]
  truncated: boolean
  can_rebuild: boolean
  refused_code?: string
  refused?: string
  plan_hash: string
  may_act: boolean
  run?: CollationRun
}

const base = (name: string) =>
  `/api/v1/databases/${encodeURIComponent(name)}/collation`

export const databaseCollationKeys = {
  check: (name: string) => [...databaseKeys.detail(name), 'collation'] as const,
  run: (name: string) =>
    [...databaseKeys.detail(name), 'collation-run'] as const,
}

// Reads the live server, so it is only asked for when the page opens or the reader wants it.
export function useCollationCheck(name: string) {
  return useQuery({
    queryKey: databaseCollationKeys.check(name),
    queryFn: ({ signal }) =>
      apiRequest<CollationCheck>(base(name), {
        signal,
        fallbackMessage: 'check text indexes failed',
      }),
    refetchOnWindowFocus: false,
    retry: false,
  })
}

// Follows the server's run, whoever started it. The check is read again once it ends.
export function useCollationRun(name: string) {
  const queryClient = useQueryClient()
  const query = useQuery({
    queryKey: databaseCollationKeys.run(name),
    queryFn: async ({ signal }) =>
      (
        await apiRequest<{ run: CollationRun | null }>(`${base(name)}/run`, {
          fallbackMessage: 'read index rebuild failed',
          signal,
        })
      ).run ?? null,
    retry: false,
    refetchInterval: (q) =>
      q.state.data?.status === 'running' ? RUNNING_POLL_INTERVAL_MS : false,
  })
  const ended =
    query.data && query.data.status !== 'running' ? query.data.id : null
  useEffect(() => {
    if (ended === null) return
    void queryClient.invalidateQueries({
      queryKey: databaseCollationKeys.check(name),
    })
  }, [ended, name, queryClient])
  return query
}

export function useStartCollationRebuild(name: string) {
  return useApiMutation({
    meta: { errorToast: false },
    invalidate: [databaseCollationKeys.run(name)],
    fn: (body: {
      plan_hash: string
      confirm: string
      allow_blocking: boolean
      remove_leftovers: boolean
    }) =>
      apiRequest<CollationRun>(`${base(name)}/rebuild`, {
        method: 'POST',
        body,
        fallbackMessage: 'rebuild indexes failed',
      }),
  })
}

export function useStopCollationRebuild(name: string) {
  return useApiMutation({
    meta: { errorToast: false },
    invalidate: [databaseCollationKeys.run(name)],
    fn: (runId: string) =>
      apiRequest<CollationRun>(`${base(name)}/stop`, {
        method: 'POST',
        body: { run_id: runId },
        fallbackMessage: 'stop index rebuild failed',
      }),
  })
}

// ref: 6bf6fb86185e
