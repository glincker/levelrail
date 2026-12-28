// /api/v1/secret-shares (internal/api/secret_shares.go): the signed-in caller's own one-time links.
import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface SecretShareItem {
  id: string
  source: string
  created_at: string
  expires_at: string
}

export interface SecretShareList {
  items: SecretShareItem[] | null
  max_ttl_hours: number
  default_ttl_hours: number
}

export interface SecretShareCreated {
  id: string
  path: string
  expires_at: string
}

const listKey = ['secret-shares'] as const

async function send(url: string, what: string, init?: RequestInit) {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${String(res.status)}`),
    )
  }
  return res
}

export function useSecretShares() {
  return useQuery({
    queryKey: listKey,
    retry: false,
    queryFn: async ({ signal }) => {
      const res = await send('/api/v1/secret-shares', 'Loading secret links', {
        signal: readSignal(signal),
      })
      return (await res.json()) as SecretShareList
    },
  })
}

export function useCreateSecretShare() {
  return useApiMutation<
    SecretShareCreated,
    { value: string; ttlHours: number }
  >({
    meta: { errorToast: false },
    // The value and the link must not linger in the mutation cache.
    gcTime: 0,
    invalidate: [listKey],
    fn: async ({ value, ttlHours }) => {
      const res = await send('/api/v1/secret-shares', 'Creating the link', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ value, ttl_hours: ttlHours }),
      })
      return (await res.json()) as SecretShareCreated
    },
  })
}

export function useRevokeSecretShare() {
  return useApiMutation<void, string>({
    meta: { errorToast: false },
    invalidate: [listKey],
    fn: async (id) => {
      await send(
        `/api/v1/secret-shares/${encodeURIComponent(id)}`,
        'Deleting the link',
        { method: 'DELETE' },
      )
    },
  })
}

// ref: caabad5d16e4
