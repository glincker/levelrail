// Query-key factory and fetchers for /api/v1/settings/push-subscriptions,
// mirroring queries/notificationChannels.ts's own plain-fetch pattern.

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import type {
  CreatePushSubscriptionRequest,
  PushSubscription,
  PushVAPIDPublicKeyResponse,
} from '../types/pushSubscription'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import {
  currentBrowserPushEndpoint,
  unsubscribeBrowserPush,
} from '../lib/clearUserStorage'

export const pushSubscriptionKeys = {
  all: ['push-subscriptions'] as const,
  list: () => [...pushSubscriptionKeys.all, 'list'] as const,
  vapidPublicKey: () =>
    [...pushSubscriptionKeys.all, 'vapid-public-key'] as const,
}

export async function fetchPushVAPIDPublicKey(
  signal?: AbortSignal,
): Promise<string> {
  const body = await apiRequest<PushVAPIDPublicKeyResponse>(
    '/api/v1/settings/push-subscriptions/vapid-public-key',
    { fallbackMessage: 'fetch push vapid public key failed', signal },
  )
  return body.public_key
}

// retry: false, since a 501 (no master key configured) is an expected,
// permanent "feature not available" result, not a transient failure
// worth React Query's default retries.
export function usePushVAPIDPublicKey() {
  return useQuery({
    queryKey: pushSubscriptionKeys.vapidPublicKey(),
    queryFn: ({ signal }) => fetchPushVAPIDPublicKey(signal),
    retry: false,
  })
}

export async function fetchPushSubscriptions(
  signal?: AbortSignal,
): Promise<PushSubscription[]> {
  return (
    (await apiRequest<PushSubscription[] | null>(
      '/api/v1/settings/push-subscriptions',
      { fallbackMessage: 'fetch push subscriptions failed', signal },
    )) ?? []
  )
}

export function pushSubscriptionListQueryOptions() {
  return queryOptions({
    queryKey: pushSubscriptionKeys.list(),
    queryFn: ({ signal }) => fetchPushSubscriptions(signal),
  })
}

export function usePushSubscriptions(enabled = true) {
  return useQuery({
    ...pushSubscriptionListQueryOptions(),
    enabled,
    retry: false,
  })
}

export async function createPushSubscription(
  req: CreatePushSubscriptionRequest,
): Promise<PushSubscription> {
  return apiRequest<PushSubscription>('/api/v1/settings/push-subscriptions', {
    method: 'POST',
    body: req,
    fallbackMessage: 'register push subscription failed',
  })
}

export function useCreatePushSubscription() {
  const queryClient = useQueryClient()
  return useMutation<PushSubscription, ApiError, CreatePushSubscriptionRequest>(
    {
      mutationFn: createPushSubscription,
      onSuccess: () => {
        void queryClient.invalidateQueries({
          queryKey: pushSubscriptionKeys.list(),
        })
      },
    },
  )
}

export async function deletePushSubscription(id: string): Promise<void> {
  const res = await fetch(
    `/api/v1/settings/push-subscriptions/${encodeURIComponent(id)}`,
    { method: 'DELETE' },
  )
  if (res.status === 204) {
    return
  }
  throw new ApiError(
    res.status,
    await readErrorMessage(
      res,
      `revoke push subscription failed: ${res.status}`,
    ),
  )
}

// Runs while the session that owns the row is still valid: before a sign out
// or an account switch. The local unsubscribe happens either way.
export async function removeBrowserPushSubscription(): Promise<void> {
  const endpoint = await currentBrowserPushEndpoint()
  if (!endpoint) return
  await fetch('/api/v1/settings/push-subscriptions', {
    method: 'DELETE',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ endpoint }),
  }).catch(() => undefined)
  await unsubscribeBrowserPush()
}

export function useDeletePushSubscription() {
  const queryClient = useQueryClient()
  return useMutation<void, ApiError, string>({
    mutationFn: deletePushSubscription,
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: pushSubscriptionKeys.list(),
      })
    },
  })
}
