// App moves and volume restores a control plane restart cut off. Never
// suspense and never retried: the pages around them must not wait for them.

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { appKeys } from './apps'
import { useApiMutation } from './useApiMutation'

export type InterruptedAction = 'start' | 'finish' | 'put_back' | 'again'

export type InterruptedItem = {
  id: string
  kind: 'move' | 'volume_restore'
  app: string
  volume?: string
  step?: string
  from_node?: string
  to_node?: string
  state: string
  /** The server's own English sentence, used when a state has no text here. */
  summary: string
  was_stopped: boolean
  copy_volume?: string
  copy_taken_at?: string
  other_copies?: string[] | null
  started_at: string
  actions: { action: InterruptedAction; text: string; risk?: string }[] | null
  plan_hash?: string
}

export type InterruptedRun = {
  id: string
  item: string
  action: InterruptedAction
  state: 'running' | 'done' | 'failed'
  message?: string
}

export type InterruptedWork = {
  app: string
  items: InterruptedItem[] | null
  busy: boolean
  run?: InterruptedRun
}

export type InterruptedDecision = {
  item: InterruptedItem
  action: InterruptedAction
  leaveStopped: boolean
}

const RUN_POLL_MS = 2000

export const interruptedWorkKeys = {
  all: ['interruptedWork'] as const,
  list: () => ['interruptedWork', 'list'] as const,
  app: (app: string) => ['interruptedWork', 'app', app] as const,
}

const appPath = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/interrupted-work`

export function useInterruptedList(enabled: boolean) {
  return useQuery({
    queryKey: interruptedWorkKeys.list(),
    queryFn: ({ signal }) =>
      apiRequest<{ items: InterruptedItem[] | null }>(
        '/api/v1/recovery/interrupted',
        {
          fallbackMessage: 'failed to list cut off moves and restores',
          signal,
        },
      ),
    retry: false,
    enabled,
  })
}

export function useInterruptedWork(app: string, enabled = true) {
  return useQuery({
    queryKey: interruptedWorkKeys.app(app),
    queryFn: ({ signal }) =>
      apiRequest<InterruptedWork>(appPath(app), {
        fallbackMessage: `failed to read the cut off work of ${app}`,
        signal,
      }),
    retry: false,
    enabled,
    refetchInterval: (query) =>
      query.state.data?.run?.state === 'running' ? RUN_POLL_MS : false,
  })
}

/** Confirms exactly the item that was shown. */
export function useResolveInterrupted(app: string) {
  return useApiMutation<{ run: InterruptedRun }, InterruptedDecision>({
    fn: ({ item, action, leaveStopped }) =>
      apiRequest<{ run: InterruptedRun }>(appPath(app), {
        method: 'POST',
        body: {
          id: item.id,
          action,
          plan_hash: item.plan_hash ?? '',
          leave_stopped: leaveStopped,
        },
        fallbackMessage: 'failed to finish the cut off work',
      }),
    invalidate: [interruptedWorkKeys.app(app)],
    // The dialog shows the error where the button is.
    meta: { errorToast: false },
  })
}

/** Everything a finished run changed. */
export function useRefreshAfterRun(app: string) {
  const client = useQueryClient()
  return () => {
    void client.invalidateQueries({ queryKey: interruptedWorkKeys.all })
    void client.invalidateQueries({ queryKey: appKeys.detail(app) })
  }
}

// ref: be6ca86fbac4
