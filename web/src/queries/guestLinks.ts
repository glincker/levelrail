import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'

// Mirrors internal/api's guestLinkResource.
export interface GuestLink {
  id: string
  label: string
  expires_at: string
  status: 'active' | 'expired' | 'revoked'
}

const key = (appName: string) => ['apps', appName, 'guest-links'] as const
const path = (appName: string) =>
  `/api/v1/apps/${encodeURIComponent(appName)}/guest-links`

async function request(url: string, init?: RequestInit): Promise<Response> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `guest link failed: ${res.status}`),
    )
  }
  return res
}

export function useGuestLinks(appName: string, enabled: boolean) {
  return useQuery({
    queryKey: key(appName),
    queryFn: async () =>
      (await (await request(path(appName))).json()) as GuestLink[],
    enabled,
    staleTime: 30_000,
  })
}

export function useCreateGuestLink(appName: string) {
  return useApiMutation({
    fn: async (body: { label: string; expires_in: string }) => {
      const res = await request(path(appName), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      })
      return (await res.json()) as GuestLink & { url: string }
    },
    invalidate: [key(appName)],
    // The response carries the secret, so it is not kept in the cache.
    gcTime: 0,
  })
}

export function useRevokeGuestLink(appName: string) {
  return useApiMutation({
    fn: async (id: string) => {
      await request(`${path(appName)}/${encodeURIComponent(id)}`, {
        method: 'DELETE',
      })
    },
    invalidate: [key(appName)],
  })
}

// ref: b6dfa90d303c
