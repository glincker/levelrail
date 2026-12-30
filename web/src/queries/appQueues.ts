import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { envNumber } from '../lib/shellLive'
import type {
  QueueDatabase,
  QueueFailureList,
  QueueHistory,
} from '../types/appQueues'

const DEFAULT_POLL_MS = 10_000
const DEFAULT_BACKOFF_MS = 60_000
const DEFAULT_IDLE_POLL_MS = 300_000

// Each read scans keys inside the database, so only live queues poll often.
export function queueInterval(
  databases: QueueDatabase[] | undefined,
  failed: boolean,
): number {
  if (failed || databases?.some((d) => d.state === 'unreachable'))
    return envNumber(import.meta.env.VITE_QUEUE_BACKOFF_MS, DEFAULT_BACKOFF_MS)
  if (databases?.some((d) => d.queues.length > 0))
    return envNumber(import.meta.env.VITE_QUEUE_POLL_MS, DEFAULT_POLL_MS)
  return envNumber(
    import.meta.env.VITE_QUEUE_IDLE_POLL_MS,
    DEFAULT_IDLE_POLL_MS,
  )
}

export const appQueueKeys = {
  all: (app: string) => ['appQueues', app] as const,
  failed: (app: string, database: string, prefix: string, queue: string) =>
    [...appQueueKeys.all(app), 'failed', database, prefix, queue] as const,
}

const base = (app: string) => `/api/v1/apps/${encodeURIComponent(app)}/queues`

export function useAppQueues(app: string) {
  return useQuery({
    queryKey: appQueueKeys.all(app),
    queryFn: async ({ signal }): Promise<QueueDatabase[]> => {
      const body = await apiRequest<{ databases: QueueDatabase[] }>(base(app), {
        signal,
        priority: 'low',
        fallbackMessage: 'load queues failed',
      })
      // An unreadable answer must never read as an app with no queues.
      if (!Array.isArray(body?.databases))
        throw new Error('queues returned an unknown answer')
      return body.databases
    },
    retry: false,
    refetchInterval: (q) =>
      queueInterval(q.state.data, q.state.status === 'error'),
    // Also holds back focus and remount reads.
    staleTime: (q) => queueInterval(q.state.data, q.state.status === 'error'),
    // A hidden tab must not keep reading Redis.
    refetchIntervalInBackground: false,
  })
}

export function useQueueFailures(
  app: string,
  database: string,
  prefix: string,
  queue: string,
) {
  return useQuery({
    queryKey: appQueueKeys.failed(app, database, prefix, queue),
    queryFn: async ({ signal }) => {
      const path = `${base(app)}/${encodeURIComponent(database)}/${encodeURIComponent(queue)}/failed`
      const body = await apiRequest<QueueFailureList>(
        `${path}?prefix=${encodeURIComponent(prefix)}`,
        { signal, fallbackMessage: 'load failed jobs failed' },
      )
      if (!Array.isArray(body?.jobs))
        throw new Error('failed jobs returned an unknown answer')
      return body
    },
    retry: false,
  })
}

// The server samples once a minute.
const HISTORY_POLL_MS = 60_000

export function useQueueHistory(
  app: string,
  database: string,
  prefix: string,
  queue: string,
  span: string,
) {
  return useQuery({
    queryKey: [
      ...appQueueKeys.all(app),
      'history',
      database,
      prefix,
      queue,
      span,
    ],
    queryFn: async ({ signal }) => {
      const path = `${base(app)}/${encodeURIComponent(database)}/${encodeURIComponent(queue)}/history`
      const search = new URLSearchParams({ prefix, window: span })
      const body = await apiRequest<QueueHistory>(
        `${path}?${search.toString()}`,
        { signal, fallbackMessage: 'load queue history failed' },
      )
      if (!Array.isArray(body?.points))
        throw new Error('queue history returned an unknown answer')
      return body
    },
    retry: false,
    refetchInterval: HISTORY_POLL_MS,
    refetchIntervalInBackground: false,
  })
}

// ref: a47e73f62562
