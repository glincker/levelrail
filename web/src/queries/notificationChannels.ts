// Query-key factory and fetchers for /api/v1/notification-channels,
// mirroring queries/backupTargets.ts's own shared-queryOptions pattern.

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import type {
  CreateNotificationChannelRequest,
  NotificationChannel,
  NotificationDelivery,
  TestNotificationChannelRequest,
} from '../types/notificationChannel'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { withKeyedInit } from '../lib/idempotencyKey'

export const notificationChannelKeys = {
  all: ['notification-channels'] as const,
  list: () => [...notificationChannelKeys.all, 'list'] as const,
  deliveries: (id: string) =>
    [...notificationChannelKeys.all, id, 'deliveries'] as const,
}

export async function fetchNotificationChannels(
  signal?: AbortSignal,
): Promise<NotificationChannel[]> {
  return (
    (await apiRequest<NotificationChannel[] | null>(
      '/api/v1/notification-channels',
      { fallbackMessage: 'fetch notification channels failed', signal },
    )) ?? []
  )
}

export function notificationChannelListQueryOptions() {
  return queryOptions({
    queryKey: notificationChannelKeys.list(),
    queryFn: ({ signal }) => fetchNotificationChannels(signal),
  })
}

// Non-suspending counterpart for the per-app attach picker, which has no
// Suspense boundary: a failed list must degrade, not crash the page.
export function useNotificationChannelsOptional() {
  return useQuery({ ...notificationChannelListQueryOptions(), retry: false })
}

export async function createNotificationChannel(
  req: CreateNotificationChannelRequest,
): Promise<NotificationChannel> {
  return apiRequest<NotificationChannel>('/api/v1/notification-channels', {
    method: 'POST',
    body: req,
    fallbackMessage: 'create notification channel failed',
  })
}

export function useCreateNotificationChannel() {
  const queryClient = useQueryClient()
  return useMutation<
    NotificationChannel,
    ApiError,
    CreateNotificationChannelRequest
  >({
    mutationFn: createNotificationChannel,
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: notificationChannelKeys.list(),
      })
    },
  })
}

// PUT /api/v1/notification-channels/{id} (handleUpdateNotificationChannel):
// a full replace, same request shape as create.
export async function updateNotificationChannel(
  id: string,
  req: CreateNotificationChannelRequest,
): Promise<NotificationChannel> {
  return apiRequest<NotificationChannel>(
    `/api/v1/notification-channels/${encodeURIComponent(id)}`,
    {
      method: 'PUT',
      body: req,
      fallbackMessage: 'update notification channel failed',
    },
  )
}

export function useUpdateNotificationChannel() {
  const queryClient = useQueryClient()
  return useMutation<
    NotificationChannel,
    ApiError,
    { id: string; req: CreateNotificationChannelRequest }
  >({
    mutationFn: ({ id, req }) => updateNotificationChannel(id, req),
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: notificationChannelKeys.list(),
      })
    },
  })
}

// POST /api/v1/notification-channels/test (handleTestNotificationChannel):
// tests kind+notify_url before the channel is ever saved, the connect
// dialog's "Send test message" action.
export async function testNotificationChannel(
  req: TestNotificationChannelRequest,
): Promise<void> {
  const res = await fetch('/api/v1/notification-channels/test', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  })
  if (res.status === 204) {
    return
  }
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `test notification failed: ${res.status}`),
  )
}

export function useTestNotificationChannel() {
  return useMutation<void, ApiError, TestNotificationChannelRequest>({
    mutationFn: testNotificationChannel,
  })
}

// POST /api/v1/notification-channels/{id}/test
// (handleTestExistingNotificationChannel): re-check an already-connected
// channel's own kind/notify_url.
export async function testExistingNotificationChannel(
  id: string,
): Promise<void> {
  const res = await fetch(
    `/api/v1/notification-channels/${encodeURIComponent(id)}/test`,
    { method: 'POST' },
  )
  if (res.status === 204) {
    return
  }
  throw new ApiError(
    res.status,
    await readErrorMessage(res, `test notification failed: ${res.status}`),
  )
}

export function useTestExistingNotificationChannel() {
  const queryClient = useQueryClient()
  return useMutation<void, ApiError, string>({
    mutationFn: testExistingNotificationChannel,
    onSuccess: (_data, id) => {
      void queryClient.invalidateQueries({
        queryKey: notificationChannelKeys.deliveries(id),
      })
    },
    onError: (_error, id) => {
      void queryClient.invalidateQueries({
        queryKey: notificationChannelKeys.deliveries(id),
      })
    },
  })
}

export async function retryNotificationDelivery({
  id,
  deliveryId,
}: {
  id: string
  deliveryId: string
}): Promise<void> {
  const path = `/api/v1/notification-channels/${encodeURIComponent(id)}/deliveries/${encodeURIComponent(deliveryId)}/retry`
  return withKeyedInit(path, { method: 'POST' }, async (init) => {
    const res = await fetch(path, init)
    if (res.status === 204) {
      return
    }
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `retry notification failed: ${res.status}`),
    )
  })
}

export function useRetryNotificationDelivery() {
  const queryClient = useQueryClient()
  return useMutation<void, ApiError, { id: string; deliveryId: string }>({
    mutationFn: retryNotificationDelivery,
    onSettled: (_data, _error, { id }) => {
      void queryClient.invalidateQueries({
        queryKey: notificationChannelKeys.deliveries(id),
      })
    },
  })
}

// GET /api/v1/notification-channels/{id}/deliveries
// (handleListNotificationDeliveries): this channel's recorded send
// history, newest first.
export async function fetchNotificationDeliveries(
  id: string,
  signal?: AbortSignal,
): Promise<NotificationDelivery[]> {
  return (
    (await apiRequest<NotificationDelivery[] | null>(
      `/api/v1/notification-channels/${encodeURIComponent(id)}/deliveries`,
      { fallbackMessage: 'fetch notification deliveries failed', signal },
    )) ?? []
  )
}

export function notificationDeliveriesQueryOptions(id: string) {
  return queryOptions({
    queryKey: notificationChannelKeys.deliveries(id),
    queryFn: ({ signal }) => fetchNotificationDeliveries(id, signal),
  })
}

// enabled defaults true; the delivery-history dialog passes false until
// the operator actually opens it, so a channel table with many rows
// never fires one deliveries request per row on page load.
export function useNotificationDeliveries(id: string, enabled = true) {
  return useQuery({ ...notificationDeliveriesQueryOptions(id), enabled })
}
