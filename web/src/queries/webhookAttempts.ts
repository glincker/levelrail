// Matches GET /api/v1/webhook-deliveries and POST .../{id}/redeliver (root only).

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export type WebhookAttemptKind = 'event' | 'bucket'

export interface WebhookAttempt {
  id: string
  kind: WebhookAttemptKind
  target_id: string
  delivery_id: string
  event: string
  attempt: number
  status_code: number
  duration_ms: number
  error: string
  payload_sha256: string
  payload_bytes: number
  created_at: string
}

export interface RedeliverResult {
  id: string
  kind: WebhookAttemptKind
  target_id: string
  delivery_id: string
  state: string
}

// Server accepts 1 to 200; the page size is a runtime default, not a rule.
const parsed = Number(import.meta.env.VITE_WEBHOOK_ATTEMPTS_LIMIT)
export const WEBHOOK_ATTEMPTS_LIMIT =
  Number.isInteger(parsed) && parsed >= 1 && parsed <= 200 ? parsed : 20

const BASE = '/api/v1/webhook-deliveries'
export const webhookAttemptsKey = (target: string) =>
  ['webhook-attempts', target] as const

export function useWebhookAttempts(target: string, enabled: boolean) {
  return useQuery({
    queryKey: webhookAttemptsKey(target),
    enabled,
    retry: false,
    queryFn: ({ signal }) =>
      apiRequest<WebhookAttempt[]>(
        `${BASE}?target=${encodeURIComponent(target)}&limit=${WEBHOOK_ATTEMPTS_LIMIT}`,
        { signal, fallbackMessage: 'fetch webhook attempts failed' },
      ),
  })
}

export function useRedeliverAttempt(target: string) {
  return useApiMutation<RedeliverResult, string>({
    meta: { errorToast: false },
    invalidate: [webhookAttemptsKey(target)],
    fn: (id) =>
      apiRequest<RedeliverResult>(
        `${BASE}/${encodeURIComponent(id)}/redeliver`,
        {
          method: 'POST',
          fallbackMessage: 'redeliver webhook failed',
        },
      ),
  })
}

// ref: 19aadabfd115
