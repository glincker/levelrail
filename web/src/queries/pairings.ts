import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { pollMs } from '../lib/pollTier'
import { useApiMutation } from './useApiMutation'

// Matches internal/api's pairingResource. Codes themselves are never returned.
export interface Pairing {
  kind: 'cli' | 'mobile' | 'node'
  id: string
  created_by?: string
  created_at: string
  expires_at: string
}

const URL = '/api/v1/pairings'
const KEY = ['pairings'] as const

export async function fetchPairings(signal?: AbortSignal): Promise<Pairing[]> {
  const res = await fetch(URL, { signal, cache: 'no-store' })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch pairings failed: ${res.status}`),
    )
  }
  return ((await res.json()) as Pairing[] | null) ?? []
}

export function usePairings() {
  return useQuery({
    queryKey: KEY,
    queryFn: ({ signal }) => fetchPairings(signal),
    retry: false,
    refetchInterval: pollMs('steady'),
  })
}

export function useRevokePairing() {
  return useApiMutation({
    fn: async (p: Pick<Pairing, 'kind' | 'id'>): Promise<void> => {
      const res = await fetch(
        `${URL}/${encodeURIComponent(p.kind)}/${encodeURIComponent(p.id)}`,
        { method: 'DELETE' },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `revoke pairing failed: ${res.status}`),
        )
      }
    },
    invalidate: [KEY],
  })
}

// ref: 07bba3233bcc
