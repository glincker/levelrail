import { queryOptions, useQueryClient } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { apiRequest } from '@/lib/apiRequest'

// Mirrors internal/api's attention delivery and history resources.
export interface AttentionDelivery {
  enabled: boolean
  min_severity: 'critical' | 'warning' | 'info'
  channel_ids: string[]
  push: boolean
  hold_minutes: number
  hourly_cap: number
  // Server wide channels that get nothing because no chosen channel can receive.
  unrouted_channel_ids?: string[]
}

export interface AttentionHistoryEntry {
  id: string
  key: string
  severity: 'critical' | 'warning' | 'info'
  title: string
  detail?: string
  link: string
  opened_at: string
  cleared_at?: string
  duration_seconds: number
  silenced_by?: string
  silenced?: boolean
  send_error?: string
}

export const attentionDeliveryKeys = {
  delivery: ['attention-delivery'] as const,
  history: ['attention-history'] as const,
}

export function attentionDeliveryQueryOptions() {
  return queryOptions({
    queryKey: attentionDeliveryKeys.delivery,
    queryFn: ({ signal }) =>
      apiRequest<AttentionDelivery>('/api/v1/attention/delivery', {
        signal,
        fallbackMessage: 'request failed',
      }),
    retry: false,
  })
}

export const ATTENTION_HISTORY_PAGE = 100
export const ATTENTION_HISTORY_MAX = 500

export function attentionHistoryQueryOptions(
  limit: number = ATTENTION_HISTORY_PAGE,
) {
  return queryOptions<AttentionHistoryEntry[]>({
    queryKey:
      limit === ATTENTION_HISTORY_PAGE
        ? attentionDeliveryKeys.history
        : [...attentionDeliveryKeys.history, limit],
    placeholderData: (previous: AttentionHistoryEntry[] | undefined) =>
      previous,
    queryFn: async ({ signal }) => {
      const body = await apiRequest<{ items?: AttentionHistoryEntry[] }>(
        limit === ATTENTION_HISTORY_PAGE
          ? '/api/v1/attention/history'
          : `/api/v1/attention/history?limit=${limit}`,
        { signal, fallbackMessage: 'request failed' },
      )
      return body.items ?? []
    },
  })
}

/** Turns server warnings on and adds one channel to the chosen ones. */
export function useSendWarningsToChannel() {
  const qc = useQueryClient()
  return useApiMutation({
    fn: async (channelId: string) => {
      const [delivery, channels] = await Promise.all([
        apiRequest<AttentionDelivery>('/api/v1/attention/delivery', {
          fallbackMessage: 'request failed',
        }),
        apiRequest<{ id: string }[]>('/api/v1/notification-channels', {
          fallbackMessage: 'request failed',
        }),
      ])
      // Ids of deleted channels would make the server refuse the whole list.
      const known = new Set(channels.map((c) => c.id))
      return apiRequest<AttentionDelivery>('/api/v1/attention/delivery', {
        method: 'PUT',
        body: {
          enabled: true,
          channel_ids: [
            ...delivery.channel_ids.filter(
              (id) => id !== channelId && known.has(id),
            ),
            channelId,
          ],
        },
        fallbackMessage: 'request failed',
      })
    },
    invalidate: [],
    onSuccess: (data) => {
      qc.setQueryData(attentionDeliveryKeys.delivery, data)
    },
  })
}

export function useSaveAttentionDelivery() {
  const qc = useQueryClient()
  return useApiMutation({
    fn: (change: Partial<AttentionDelivery>) =>
      apiRequest<AttentionDelivery>('/api/v1/attention/delivery', {
        method: 'PUT',
        body: change,
        fallbackMessage: 'request failed',
      }),
    invalidate: [],
    onSuccess: (data) => {
      qc.setQueryData(attentionDeliveryKeys.delivery, data)
    },
  })
}

// ref: 578a2a22ec7c
