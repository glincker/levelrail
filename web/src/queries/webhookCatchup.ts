// What a webhook did not receive (internal/api/webhook_catchup.go).

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface BacklogItem {
  id: string
  event_type: string
  subject?: string
  created_at: string
}

export interface WebhookBacklog {
  paused: boolean
  capped: boolean
  missed: BacklogItem[]
  failed: BacklogItem[]
}

export type CatchUpAction = 'send' | 'latest' | 'skip'

export interface CatchUpResult {
  queued: number
  skipped: number
  unpublished: number
}

const backlogKey = (id: string) => ['webhook-backlog', id] as const
const statusBase = (id: string) =>
  `/api/v1/status-page/webhooks/${encodeURIComponent(id)}`

export function useWebhookBacklog(id: string) {
  return useQuery({
    queryKey: backlogKey(id),
    retry: false,
    staleTime: 0,
    queryFn: ({ signal }) =>
      apiRequest<WebhookBacklog>(`${statusBase(id)}/missed`, {
        signal,
        fallbackMessage: 'load missed events',
      }),
  })
}

export function useCatchUp(id: string) {
  return useApiMutation<
    CatchUpResult,
    { action: CatchUpAction; ids: string[] }
  >({
    meta: { errorToast: false },
    invalidate: [backlogKey(id)],
    fn: (body) =>
      apiRequest<CatchUpResult>(`${statusBase(id)}/catch-up`, {
        method: 'POST',
        body,
        fallbackMessage: 'send missed events',
      }),
  })
}

export function useResendFailedBucketWebhook(bucketId: string, id: string) {
  return useApiMutation<{ queued: number }, void>({
    meta: { errorToast: false },
    invalidate: [['bucket-webhooks', bucketId, id, 'deliveries']],
    fn: () =>
      apiRequest<{ queued: number }>(
        `/api/v1/storage/buckets/${encodeURIComponent(bucketId)}/webhooks/${encodeURIComponent(id)}/resend-failed`,
        { method: 'POST', fallbackMessage: 'resend failed deliveries' },
      ),
  })
}

export function useEventWebhookIntake() {
  return useQuery({
    queryKey: ['event-webhook-intake'],
    retry: false,
    queryFn: ({ signal }) =>
      apiRequest<{ dropped: number }>('/api/v1/event-webhook-intake', {
        signal,
        fallbackMessage: 'load dropped events',
      }),
  })
}

// ref: acc971fc5a21
