// Queries for one-time dashboard login links, /api/v1/auth/login-links.
import { removeBrowserPushSubscription } from './pushSubscriptions'
import { queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { AuthUser, MFARequiredResponse } from './auth'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

const BASE = '/api/v1/auth/login-links'
const LIST_KEY = ['auth', 'login-links'] as const

export type LoginLinkRole =
  'instance_admin' | 'owner' | 'admin' | 'developer' | 'viewer'

export interface LoginLinkPreview {
  email: string
  different_account: boolean
  current_email?: string
  expires_at: string
  role?: LoginLinkRole
}

export interface MintedLoginLink {
  id: string
  url: string
  expires_at: string
  email: string
  insecure: boolean
}

export interface LoginLinkSummary {
  id: string
  email: string
  minted_by: string
  minted_on_host?: boolean
  host_user?: string
  created_at: string
  expires_at: string
}

async function checked(res: Response, what: string): Promise<Response> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  return res
}

function post(body: unknown): RequestInit {
  return {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  }
}

export async function previewLoginLink(
  token: string,
  signal?: AbortSignal,
): Promise<LoginLinkPreview> {
  const res = await fetch(`${BASE}/redeem`, {
    ...post({ token, preview: true }),
    signal: readSignal(signal),
  })
  return (
    await checked(res, 'check login link')
  ).json() as Promise<LoginLinkPreview>
}

export function useRedeemLoginLink() {
  return useApiMutation<
    AuthUser | MFARequiredResponse,
    { token: string; switchAccount: boolean }
  >({
    meta: { errorToast: false },
    invalidate: [],
    fn: async ({ token, switchAccount }) => {
      // The old account's push row goes while its session still works.
      if (switchAccount) await removeBrowserPushSubscription()
      const res = await fetch(
        `${BASE}/redeem`,
        post({ token, switch_account: switchAccount }),
      )
      return (await checked(res, 'sign in')).json() as Promise<
        AuthUser | MFARequiredResponse
      >
    },
  })
}

export function loginLinksQueryOptions() {
  return queryOptions({
    queryKey: LIST_KEY,
    queryFn: async ({ signal }) => {
      const res = await fetch(BASE, { signal: readSignal(signal) })
      return (await checked(res, 'list login links')).json() as Promise<
        LoginLinkSummary[]
      >
    },
  })
}

export function useLoginLinks(enabled: boolean) {
  return useQuery({ ...loginLinksQueryOptions(), enabled })
}

export function useMintLoginLink() {
  return useApiMutation<
    MintedLoginLink,
    {
      user?: string
      ttl_seconds?: number
      /** Ends this browser session once the link has signed in elsewhere. */
      move_session?: boolean
    }
  >({
    meta: { errorToast: false },
    // The URL is a credential: keep it out of the query and mutation caches.
    gcTime: 0,
    invalidate: [LIST_KEY],
    fn: async (body) => {
      const res = await fetch(BASE, post(body))
      return (
        await checked(res, 'create login link')
      ).json() as Promise<MintedLoginLink>
    },
  })
}

export function useRevokeLoginLink() {
  return useApiMutation<unknown, string>({
    invalidate: [LIST_KEY],
    fn: async (id) => {
      await checked(
        await fetch(`${BASE}/${encodeURIComponent(id)}`, { method: 'DELETE' }),
        'revoke login link',
      )
    },
  })
}

// ref: 645e582c2d22
