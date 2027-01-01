// Query keys, fetchers and mutations for /api/v1/event-webhooks
// (internal/api/event_webhooks.go).

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import type {
  CreateEventWebhookRequest,
  EventWebhook,
  EventWebhookDelivery,
  EventWebhookTestResult,
  UpdateEventWebhookRequest,
} from '../types/eventWebhooks'
import { pollMs } from '@/lib/pollTier'
import { apiRequest } from '@/lib/apiRequest'

export const eventWebhookKeys = {
  all: ['event-webhooks'] as const,
  list: () => [...eventWebhookKeys.all, 'list'] as const,
  deliveries: (id: string) =>
    [...eventWebhookKeys.all, 'deliveries', id] as const,
}

// Delivery counters change every few seconds, so both views are polled.
const REFETCH_MS = pollMs('active')

const base = '/api/v1/event-webhooks'

// The most rows the deliveries route returns in one read.
export const DELIVERY_READ_LIMIT = 200

export function fetchEventWebhooks(signal?: AbortSignal) {
  return apiRequest<EventWebhook[]>(base, {
    signal,
    fallbackMessage: 'fetch event webhooks failed',
  })
}

export function fetchEventDeliveries(
  id: string,
  limit?: number,
  signal?: AbortSignal,
) {
  const query = limit ? `?limit=${limit}` : ''
  return apiRequest<EventWebhookDelivery[]>(
    `${base}/${encodeURIComponent(id)}/deliveries${query}`,
    { signal, fallbackMessage: 'fetch deliveries failed' },
  )
}

export function sendEventWebhookTest(id: string) {
  return apiRequest<EventWebhookTestResult>(
    `${base}/${encodeURIComponent(id)}/test`,
    { method: 'POST', fallbackMessage: 'test event webhook failed' },
  )
}

export function replayEventDelivery(deliveryId: string) {
  return apiRequest<EventWebhookDelivery>(
    `/api/v1/event-webhook-deliveries/${encodeURIComponent(deliveryId)}/replay`,
    { method: 'POST', fallbackMessage: 'replay delivery failed' },
  )
}

export async function fetchEventWebhookTypes(
  signal?: AbortSignal,
): Promise<string[]> {
  const types = await apiRequest<unknown>('/api/v1/event-webhook-types', {
    signal,
    fallbackMessage: 'fetch event types failed',
  })
  if (!Array.isArray(types)) throw new Error('fetch event types: bad response')
  return types as string[]
}

export function useEventWebhookTypes(enabled = true) {
  return useQuery({
    queryKey: [...eventWebhookKeys.all, 'types'] as const,
    queryFn: ({ signal }) => fetchEventWebhookTypes(signal),
    staleTime: Infinity,
    retry: false,
    enabled,
  })
}

export function useEventWebhooks() {
  return useQuery(
    queryOptions({
      queryKey: eventWebhookKeys.list(),
      queryFn: ({ signal }) => fetchEventWebhooks(signal),
      refetchInterval: REFETCH_MS,
      retry: false,
    }),
  )
}

export function useEventWebhookDeliveries(id: string, enabled: boolean) {
  return useQuery(
    queryOptions({
      queryKey: eventWebhookKeys.deliveries(id),
      queryFn: ({ signal }) => fetchEventDeliveries(id, undefined, signal),
      refetchInterval: REFETCH_MS,
      enabled,
    }),
  )
}

function useInvalidatingMutation<TVars, TData>(
  fn: (vars: TVars) => Promise<TData>,
) {
  const queryClient = useQueryClient()
  return useMutation<TData, ApiError, TVars>({
    mutationFn: fn,
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: eventWebhookKeys.all }),
  })
}

export function useCreateEventWebhook() {
  return useInvalidatingMutation((req: CreateEventWebhookRequest) =>
    apiRequest<EventWebhook>(base, {
      method: 'POST',
      body: req,
      fallbackMessage: 'create event webhook failed',
    }),
  )
}

export function useUpdateEventWebhook() {
  return useInvalidatingMutation(
    (vars: { id: string; body: UpdateEventWebhookRequest }) =>
      apiRequest<EventWebhook>(`${base}/${encodeURIComponent(vars.id)}`, {
        method: 'PATCH',
        body: vars.body,
        fallbackMessage: 'update event webhook failed',
      }),
  )
}

export function useDeleteEventWebhook() {
  return useInvalidatingMutation((id: string) =>
    apiRequest<void>(`${base}/${encodeURIComponent(id)}`, {
      method: 'DELETE',
      fallbackMessage: 'delete event webhook failed',
    }),
  )
}

export function useTestEventWebhook() {
  return useInvalidatingMutation(sendEventWebhookTest)
}

export function useRotateEventWebhookSecret() {
  return useInvalidatingMutation((id: string) =>
    apiRequest<EventWebhook>(
      `${base}/${encodeURIComponent(id)}/rotate-secret`,
      { method: 'POST', fallbackMessage: 'rotate signing secret failed' },
    ),
  )
}

export function useReplayEventDelivery() {
  return useInvalidatingMutation(replayEventDelivery)
}
