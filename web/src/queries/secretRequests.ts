// /api/v1/apps/{name}/secret-requests and the public /public/secret-requests/{token} (internal/api/secret_requests.go).
import { useMutation, useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export interface SecretRequestItem {
  id: string
  fields: string[]
  note?: string
  requested_by: string
  expires_at: string
}

export interface SecretRequestList {
  items: SecretRequestItem[] | null
  max_ttl_hours: number
}

export interface SecretRequestInfo {
  app: string
  fields: string[]
  note?: string
  requested_by: string
  expires_at: string
}

const listKey = (app: string) => ['secret-requests', app] as const
const listUrl = (app: string) =>
  `/api/v1/apps/${encodeURIComponent(app)}/secret-requests`
const publicUrl = (token: string) =>
  `/public/secret-requests/${encodeURIComponent(token)}`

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

export function useSecretRequests(app: string) {
  return useQuery({
    queryKey: listKey(app),
    retry: false,
    queryFn: async ({ signal }) => {
      const res = await send(listUrl(app), 'Loading secret requests', {
        signal: readSignal(signal),
      })
      return (await res.json()) as SecretRequestList
    },
  })
}

export function useCreateSecretRequest(app: string) {
  return useApiMutation<
    { path: string },
    { fields: string[]; note: string; ttlHours: number }
  >({
    meta: { errorToast: false },
    // The link must not linger in the mutation cache.
    gcTime: 0,
    invalidate: [listKey(app)],
    fn: async ({ fields, note, ttlHours }) => {
      const res = await send(listUrl(app), 'Creating the link', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ fields, note, ttl_hours: ttlHours }),
      })
      return (await res.json()) as { path: string }
    },
  })
}

export function useRevokeSecretRequest(app: string) {
  return useApiMutation<void, string>({
    invalidate: [listKey(app)],
    fn: async (id) => {
      await send(
        `${listUrl(app)}/${encodeURIComponent(id)}`,
        'Closing the request',
        { method: 'DELETE' },
      )
    },
  })
}

export function useSecretRequestInfo(token: string) {
  return useQuery({
    queryKey: ['secret-request', token],
    retry: false,
    staleTime: Infinity,
    gcTime: 0,
    refetchOnWindowFocus: false,
    queryFn: async ({ signal }) => {
      const res = await send(publicUrl(token), 'Loading the request', {
        signal: readSignal(signal),
      })
      return (await res.json()) as SecretRequestInfo
    },
  })
}

export function useAnswerSecretRequest(token: string) {
  // Public page with no session: the shared mutation helper's toasts and invalidation do not apply.
  // eslint-disable-next-line no-restricted-syntax
  return useMutation({
    gcTime: 0,
    mutationFn: async (values: Record<string, string>) => {
      await send(publicUrl(token), 'Sending', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ values }),
      })
    },
  })
}

// ref: a39e41395242
