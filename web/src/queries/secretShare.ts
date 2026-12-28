import { useMutation, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'

export interface SecretShareMeta {
  exists: boolean
  expires_at: string
}

const headers = { Accept: 'application/json' }

// A bare fetch: the share link is public and a 401/404 must not trigger the session redirect.
export function useSecretShareMeta(token: string) {
  return useQuery({
    queryKey: ['secret-share', token],
    retry: false,
    staleTime: Infinity,
    gcTime: 0,
    refetchOnWindowFocus: false,
    queryFn: async ({ signal }): Promise<SecretShareMeta> => {
      const res = await fetch(`/s/${encodeURIComponent(token)}`, {
        headers,
        signal: readSignal(signal),
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, 'share lookup failed'),
        )
      }
      return (await res.json()) as SecretShareMeta
    },
  })
}

export function useOpenSecretShare(token: string) {
  // Public page with no session: the shared mutation helper's toasts and invalidation do not apply.
  // eslint-disable-next-line no-restricted-syntax
  return useMutation({
    mutationFn: async (): Promise<string> => {
      const res = await fetch(`/s/${encodeURIComponent(token)}`, {
        method: 'POST',
        headers,
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, 'share open failed'),
        )
      }
      return ((await res.json()) as { value: string }).value
    },
  })
}

// ref: 4865c7a3f5f6
