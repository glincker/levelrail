// /api/v1/databases/{name}/sleep (internal/api/database_sleep.go): stop a
// managed database and start it again.

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { pollMs } from '@/lib/pollTier'
import { databaseKeys } from './databases'
import { useApiMutation } from './useApiMutation'

export interface DatabaseSleepBlocker {
  code: string
  detail: string
}

export interface DatabaseSleep {
  name: string
  sleeping: boolean
  since?: string
  // Stopped by hand, which wake leaves alone.
  stopped: boolean
  last_wake_reason?: string
  eligible: boolean
  blockers: DatabaseSleepBlocker[]
}

export const databaseSleepKey = (name: string) =>
  [...databaseKeys.detail(name), 'sleep'] as const

function request(
  name: string,
  method: string,
  suffix: string,
  signal?: AbortSignal,
): Promise<DatabaseSleep> {
  return apiRequest<DatabaseSleep>(
    `/api/v1/databases/${encodeURIComponent(name)}/sleep${suffix}`,
    { method, fallbackMessage: 'database sleep request failed', signal },
  )
}

export function useDatabaseSleep(name: string) {
  return useQuery({
    queryKey: databaseSleepKey(name),
    queryFn: ({ signal }) => request(name, 'GET', '', signal),
    refetchInterval: pollMs('steady'),
    retry: false,
  })
}

export function useDatabaseSleepActions(name: string) {
  const queryClient = useQueryClient()
  const invalidate = [databaseKeys.all]
  // A refusal means the blockers shown are out of date.
  const onError = () => {
    void queryClient.invalidateQueries({ queryKey: databaseSleepKey(name) })
  }
  const sleep = useApiMutation<DatabaseSleep>({
    fn: () => request(name, 'POST', '/now'),
    invalidate,
    onError,
  })
  const wake = useApiMutation<DatabaseSleep>({
    fn: () => request(name, 'POST', '/wake'),
    invalidate,
    onError,
  })
  return { sleep, wake }
}

// ref: 533312da97a4
