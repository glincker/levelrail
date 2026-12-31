import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { containerKeys } from './containers'
import { orphanKeys } from './orphans'
import { useApiMutation } from './useApiMutation'

export interface AfterRestoreItem {
  name: string
  container_id: string
  server_id: string
  app?: string
  database?: string
  main: boolean
  reason: string
  image: string
  running: boolean
  created_at?: string
  only_copy?: boolean
  kept: boolean
  details_known: boolean
  ports: number[]
  volumes: { type: string; source: string; target: string }[]
  variable_names?: string[]
}

export interface AfterRestoreReview {
  state: '' | 'open' | 'closed' | 'unreadable'
  review_id?: string
  backup_at?: string
  items: AfterRestoreItem[]
  undecided: number
  unreachable?: string[]
  ended_moves?: { kind: string; name: string; stopped: boolean }[]
}

const BASE = '/api/v1/system/after-restore'
// The most containers the server takes in one request.
const KEEP_BATCH = 500
const afterRestoreKeys = { all: ['afterRestore'] as const }

async function request<T>(
  path: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const res = await fetch(`${BASE}${path}`, {
    signal,
    ...(body === undefined
      ? {}
      : {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        }),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `after restore review failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function useAfterRestore() {
  return useQuery({
    queryKey: afterRestoreKeys.all,
    queryFn: ({ signal }) => request<AfterRestoreReview>('', undefined, signal),
    retry: false,
  })
}

const changed = [afterRestoreKeys.all, orphanKeys.all, containerKeys.all]

function ref(i: AfterRestoreItem) {
  return { server_id: i.server_id, name: i.name, container_id: i.container_id }
}

export function useKeepAfterRestore() {
  return useApiMutation({
    fn: async (items: AfterRestoreItem[]) => {
      for (let i = 0; i < items.length; i += KEEP_BATCH) {
        await request<{ kept: number }>('/keep', {
          items: items.slice(i, i + KEEP_BATCH).map(ref),
        })
      }
    },
    invalidate: changed,
  })
}

export function useRemoveAfterRestore() {
  return useApiMutation({
    fn: ({ item, confirm }: { item: AfterRestoreItem; confirm: string }) =>
      request<{ status: string }>(
        `/containers/${encodeURIComponent(item.name)}/remove`,
        {
          server_id: item.server_id,
          container_id: item.container_id,
          confirm,
        },
      ),
    invalidate: changed,
  })
}

export function useFinishAfterRestore() {
  return useApiMutation({
    fn: (reviewId: string) =>
      request<AfterRestoreReview>('/done', { review_id: reviewId }),
    invalidate: changed,
  })
}

// ref: c36f0ee7da53
