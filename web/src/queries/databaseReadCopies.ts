import { useQuery } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { databaseKeys } from './databases'

// Wire types for internal/api/database_copies.go.
export interface DatabaseCopy {
  node_id: string
  zone: string
  role: string
  state: string
  lag_bytes?: number
  lag_seconds?: number
  message?: string
}

export interface AddedDatabaseCopy {
  copy: DatabaseCopy
  why?: string
  warnings?: string[]
}

const UNAVAILABLE_STATUS = 501
const POLL_MS = 5_000
const SETTLING = ['pending', 'seeding', 'removing', 'removing_forced']

const path = (name: string) =>
  `/api/v1/databases/${encodeURIComponent(name)}/copies`
const key = (name: string) =>
  [...databaseKeys.all, 'read-copies', name] as const

async function failed(res: Response, fallback: string): Promise<never> {
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `${fallback}: ${res.status}`),
  )
}

// null means this control plane has no read copy support.
export function useDatabaseReadCopies(name: string) {
  return useQuery({
    queryKey: key(name),
    queryFn: async ({ signal }): Promise<DatabaseCopy[] | null> => {
      const res = await fetch(path(name), { signal })
      if (res.status === UNAVAILABLE_STATUS) return null
      if (!res.ok) await failed(res, 'load read copies failed')
      const body = (await res.json()) as { copies?: DatabaseCopy[] | null }
      return body.copies ?? []
    },
    retry: false,
    refetchInterval: (query) =>
      query.state.data?.some((c) => SETTLING.includes(c.state))
        ? POLL_MS
        : false,
  })
}

export function useAddDatabaseReadCopy(name: string) {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (nodeId: string): Promise<AddedDatabaseCopy> => {
      return apiRequest<AddedDatabaseCopy>(path(name), {
        method: 'POST',
        body: { node_id: nodeId },
        fallbackMessage: 'add read copy failed',
      })
    },
    invalidate: [key(name)],
    invalidateOnError: [key(name)],
  })
}

export function useRemoveDatabaseReadCopy(name: string) {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async (nodeId: string): Promise<void> => {
      const res = await fetch(`${path(name)}/${encodeURIComponent(nodeId)}`, {
        method: 'DELETE',
      })
      if (!res.ok) await failed(res, 'remove read copy failed')
    },
    invalidate: [key(name)],
    invalidateOnError: [key(name)],
  })
}

export type FenceProof = 'holder-stopped' | 'holder-lost'

interface Promotion {
  node_id: string
  state: string
}

// Records the request, then carries it out.
export function usePromoteDatabaseReadCopy(name: string) {
  const base = `/api/v1/databases/${encodeURIComponent(name)}`
  return useApiMutation({
    meta: { errorToast: false },
    fn: async ({
      nodeId,
      proof,
    }: {
      nodeId: string
      proof: FenceProof
    }): Promise<void> => {
      try {
        await apiRequest(
          `${path(name)}/${encodeURIComponent(nodeId)}/promote`,
          {
            method: 'POST',
            body: { fence_proof: proof },
            fallbackMessage: 'promote read copy failed',
          },
        )
      } catch (err) {
        // A request left open by an earlier failed run is carried out, not repeated.
        const open = await apiRequest<Promotion>(`${base}/replica/status`, {
          fallbackMessage: 'load promotion failed',
        }).catch(() => null)
        if (open?.state !== 'requested' || open.node_id !== nodeId) throw err
      }
      await apiRequest(`${base}/replica/run`, {
        method: 'POST',
        fallbackMessage: 'run promotion failed',
      })
    },
    invalidate: [databaseKeys.all],
    invalidateOnError: [key(name)],
  })
}

// ref: 48a976c5ef27
