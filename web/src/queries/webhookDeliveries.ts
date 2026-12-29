// Query-key factory, fetcher, and replay mutation for
// GET /api/v1/apps/{name}/webhook-deliveries and
// POST .../webhook-deliveries/{id}/replay
// (internal/api/webhook_deliveries.go): recent inbound git provider
// webhook requests, and re-running one against its stored payload.

import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import type {
  ReplayWebhookDeliveryResult,
  WebhookDelivery,
} from '../types/webhookDelivery'
import { appKeys } from './apps'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'

export const webhookDeliveryKeys = {
  list: (appName: string) =>
    [...appKeys.detail(appName), 'webhook-deliveries'] as const,
}

// The server's own default page and its ceiling.
export const DELIVERY_PAGE = 50
export const DELIVERY_MAX = 200

export async function fetchWebhookDeliveries(
  appName: string,
  limit: number = DELIVERY_PAGE,
  signal?: AbortSignal,
): Promise<WebhookDelivery[]> {
  const query = limit === DELIVERY_PAGE ? '' : `?limit=${limit}`
  const body = await apiRequest<WebhookDelivery[] | null>(
    `/api/v1/apps/${encodeURIComponent(appName)}/webhook-deliveries${query}`,
    { fallbackMessage: 'fetch webhook deliveries failed', signal },
  )
  return body ?? []
}

export function useWebhookDeliveries(
  appName: string,
  limit: number = DELIVERY_PAGE,
) {
  const base = webhookDeliveryKeys.list(appName)
  return useQuery({
    queryKey: limit === DELIVERY_PAGE ? base : [...base, limit],
    queryFn: ({ signal }) => fetchWebhookDeliveries(appName, limit, signal),
    placeholderData: keepPreviousData,
  })
}

export async function replayWebhookDelivery(
  appName: string,
  deliveryId: string,
): Promise<ReplayWebhookDeliveryResult> {
  return apiRequest<ReplayWebhookDeliveryResult>(
    `/api/v1/apps/${encodeURIComponent(appName)}/webhook-deliveries/${encodeURIComponent(deliveryId)}/replay`,
    { method: 'POST', fallbackMessage: 'replay webhook delivery failed' },
  )
}

export function useReplayWebhookDelivery(appName: string) {
  const queryClient = useQueryClient()
  return useMutation<ReplayWebhookDeliveryResult, ApiError, string>({
    mutationFn: (deliveryId) => replayWebhookDelivery(appName, deliveryId),
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: webhookDeliveryKeys.list(appName),
      })
    },
  })
}
