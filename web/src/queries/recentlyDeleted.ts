// Undo window for deleted apps and databases (GET and POST /api/v1/recently-deleted).
import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { isHeldBody } from '../lib/heldAction'
import { appKeys } from './apps'
import { databaseKeys } from './databases'
import { useApiMutation } from './useApiMutation'

export type RecentlyDeletedKind = 'app' | 'database'

export interface RecentlyDeletedEntry {
  kind: RecentlyDeletedKind
  name: string
  deleted_at: string
  expires_at: string
  deleted_by?: string
  last_backup?: { id: string; target_id: string; object_key: string }
}

export const recentlyDeletedKeys = {
  all: ['recently-deleted'] as const,
}

export async function fetchRecentlyDeleted(
  signal?: AbortSignal,
): Promise<RecentlyDeletedEntry[]> {
  return apiRequest<RecentlyDeletedEntry[]>('/api/v1/recently-deleted', {
    fallbackMessage: 'list recently deleted failed',
    signal,
  })
}

export function useRecentlyDeleted() {
  return useQuery({
    queryKey: recentlyDeletedKeys.all,
    queryFn: ({ signal }) => fetchRecentlyDeleted(signal),
  })
}

export function useRestoreRecentlyDeleted() {
  return useApiMutation({
    fn: async (entry: Pick<RecentlyDeletedEntry, 'kind' | 'name'>) => {
      const res = await fetch(
        `/api/v1/recently-deleted/${entry.kind}/${encodeURIComponent(entry.name)}/restore`,
        {
          method: 'POST',
          // The app restore handler refuses unless confirm is the exact name.
          ...(entry.kind === 'app'
            ? {
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ confirm: entry.name }),
              }
            : {}),
        },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `restore failed: ${res.status}`),
        )
      }
      const body: unknown =
        res.status === 202 ? await res.json().catch(() => null) : null
      return { pending: isHeldBody(res.status, body) }
    },
    invalidate: [recentlyDeletedKeys.all, appKeys.all, databaseKeys.all],
  })
}

// Root only: ends an app's undo window now. The handler refuses unless confirm is the exact name.
export function usePurgeRecentlyDeleted() {
  return useApiMutation({
    fn: async (entry: Pick<RecentlyDeletedEntry, 'name'>) => {
      const res = await fetch(
        `/api/v1/recently-deleted/app/${encodeURIComponent(entry.name)}`,
        {
          method: 'DELETE',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ confirm: entry.name }),
        },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `purge failed: ${res.status}`),
        )
      }
    },
    invalidate: [recentlyDeletedKeys.all, appKeys.all],
  })
}
