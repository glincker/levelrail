// Work a control plane restart would end (internal/api/running_work.go), and
// the two ways to upgrade while there is some.

import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { updatesKeys, type UpdatePreflight } from './updates'
import { useApiMutation } from './useApiMutation'

export type RunningWorkKind =
  | 'volume_move'
  | 'restore'
  | 'clone'
  | 'backup'
  | 'data_import'
  | 'database_upgrade'
  | 'server_move'

export interface RunningWorkItem {
  kind: RunningWorkKind
  resource_type: 'app' | 'database'
  name: string
  started_at: string
  resumes?: boolean
}

export interface RunningWork {
  items: RunningWorkItem[] | null
  hidden: number
  keys: string[] | null
}

const RUNNING_WORK_POLL_MS = 10_000

export function isHeldByRunningWork(pre: UpdatePreflight | undefined): boolean {
  return Boolean(
    (pre?.checks ?? []).some(
      (c) => c.code === 'running_work' && c.status === 'fail',
    ),
  )
}

export function runningWorkQueryOptions() {
  return queryOptions({
    queryKey: [...updatesKeys.all, 'running-work'] as const,
    queryFn: async (): Promise<RunningWork> => {
      const res = await fetch('/api/v1/updates/running-work')
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `fetch running work: ${res.status}`),
        )
      }
      return (await res.json()) as RunningWork
    },
    refetchInterval: RUNNING_WORK_POLL_MS,
    staleTime: 5_000,
  })
}

export function useUpgradeAnyway() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (input: {
      target: string
      ack: string[]
      cut_off: string[]
      skip_backup?: boolean
    }): Promise<void> => {
      const res = await fetch('/api/v1/updates/self-upgrade', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ ...input, upgrade_anyway: true }),
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `start upgrade: ${res.status}`),
        )
      }
    },
    invalidate: [updatesKeys.all],
    invalidateOnError: [updatesKeys.all],
  })
}

// ref: d3494b0065e1
