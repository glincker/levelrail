// Query keys, fetchers and mutations for /api/v1/event-webhooks
// (internal/api/event_webhooks.go).

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type {
  CreateEventWebhookRequest,
  EventWebhook,
  EventWebhookDelivery,
  EventWebhookTestResult,
  UpdateEventWebhookRequest,
} from '../types/eventWebhooks'
import { pollMs } from '@/lib/pollTier'
import { readSignal } from '../lib/apiRequest'

export const eventWebhookKeys = {
  all: ['event-webhooks'] as const,
  list: () => [...eventWebhookKeys.all, 'list'] as const,
  deliveries: (id: string) =>
    [...eventWebhookKeys.all, 'deliveries', id] as const,
}

// Delivery counters change every few seconds, so both views are polled.
const REFETCH_MS = pollMs('active')

async function request<T>(
  path: string,
  init: RequestInit | undefined,
  what: string,
): Promise<T> {
  const res = await fetch(path, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${res.status}`),
    )
  }
  if (res.status === 204) {
    return undefined as T
  }
  return (await res.json()) as T
}

function jsonInit(method: string, body?: unknown): RequestInit {
  return {
    method,
    headers: { 'Content-Type': 'application/json' },
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  }
}

const base = '/api/v1/event-webhooks'

// The most rows the deliveries route returns in one read.
export const DELIVERY_READ_LIMIT = 200

export function fetchEventWebhooks(signal?: AbortSignal) {
  return request<EventWebhook[]>(
    base,
    { signal: readSignal(signal) },
    'fetch event webhooks',
  )
}

export function fetchEventDeliveries(
  id: string,
  limit?: number,
  signal?: AbortSignal,
) {
  const query = limit ? `?limit=${limit}` : ''
  return request<EventWebhookDelivery[]>(
    `${base}/${encodeURIComponent(id)}/deliveries${query}`,
    { signal: readSignal(signal) },
    'fetch deliveries',
  )
}

export function sendEventWebhookTest(id: string) {
  return request<EventWebhookTestResult>(
    `${base}/${encodeURIComponent(id)}/test`,
    { method: 'POST' },
    'test event webhook',
  )
}

export function replayEventDelivery(deliveryId: string) {
  return request<EventWebhookDelivery>(
    `/api/v1/event-webhook-deliveries/${encodeURIComponent(deliveryId)}/replay`,
    { method: 'POST' },
    'replay delivery',
  )
}

export async function fetchEventWebhookTypes(
  signal?: AbortSignal,
): Promise<string[]> {
  const types = await request<unknown>(
    '/api/v1/event-webhook-types',
    { signal: readSignal(signal) },
    'fetch event types',
  )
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
    request<EventWebhook>(base, jsonInit('POST', req), 'create event webhook'),
  )
}

export function useUpdateEventWebhook() {
  return useInvalidatingMutation(
    (vars: { id: string; body: UpdateEventWebhookRequest }) =>
      request<EventWebhook>(
        `${base}/${encodeURIComponent(vars.id)}`,
        jsonInit('PATCH', vars.body),
        'update event webhook',
      ),
  )
}

export function useDeleteEventWebhook() {
  return useInvalidatingMutation((id: string) =>
    request<void>(
      `${base}/${encodeURIComponent(id)}`,
      { method: 'DELETE' },
      'delete event webhook',
    ),
  )
}

export function useTestEventWebhook() {
  return useInvalidatingMutation(sendEventWebhookTest)
}

export function useRotateEventWebhookSecret() {
  return useInvalidatingMutation((id: string) =>
    request<EventWebhook>(
      `${base}/${encodeURIComponent(id)}/rotate-secret`,
      { method: 'POST' },
      'rotate signing secret',
    ),
  )
}

export function useReplayEventDelivery() {
  return useInvalidatingMutation(replayEventDelivery)
}
