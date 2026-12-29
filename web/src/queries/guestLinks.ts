import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

// Mirrors internal/api's guestLinkResource.
export interface GuestLink {
  id: string
  label: string
  expires_at: string
  status: 'active' | 'expired' | 'revoked'
}

// With a pull request number the links open that preview instead of the app.
const key = (appName: string, pr?: number) =>
  ['apps', appName, 'guest-links', pr ?? 'app'] as const
const path = (appName: string, pr?: number) =>
  `/api/v1/apps/${encodeURIComponent(appName)}${pr === undefined ? '' : `/previews/${pr}`}/guest-links`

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

export function useGuestLinks(appName: string, enabled: boolean, pr?: number) {
  return useQuery({
    queryKey: key(appName, pr),
    queryFn: async ({ signal }) =>
      (await (
        await request(path(appName, pr), { signal: readSignal(signal) })
      ).json()) as GuestLink[],
    enabled,
    staleTime: 30_000,
  })
}

export function useCreateGuestLink(appName: string, pr?: number) {
  return useApiMutation({
    fn: async (body: { label: string; expires_in: string }) => {
      const res = await request(path(appName, pr), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      })
      return (await res.json()) as GuestLink & { url: string }
    },
    invalidate: [key(appName, pr)],
    // The response carries the secret, so it is not kept in the cache.
    gcTime: 0,
  })
}

export function useRevokeGuestLink(appName: string, pr?: number) {
  return useApiMutation({
    fn: async (id: string) => {
      await request(`${path(appName, pr)}/${encodeURIComponent(id)}`, {
        method: 'DELETE',
      })
    },
    invalidate: [key(appName, pr)],
  })
}

// ref: b6dfa90d303c
