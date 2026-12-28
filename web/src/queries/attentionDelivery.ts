import { queryOptions, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'

// Mirrors internal/api's attention delivery and history resources.
export interface AttentionDelivery {
  enabled: boolean
  min_severity: 'critical' | 'warning' | 'info'
  channel_ids: string[]
  push: boolean
  hold_minutes: number
  hourly_cap: number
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

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `request failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

export function attentionDeliveryQueryOptions() {
  return queryOptions({
    queryKey: attentionDeliveryKeys.delivery,
    queryFn: () => request<AttentionDelivery>('/api/v1/attention/delivery'),
    retry: false,
  })
}

export function attentionHistoryQueryOptions() {
  return queryOptions({
    queryKey: attentionDeliveryKeys.history,
    queryFn: async () => {
      const body = await request<{ items?: AttentionHistoryEntry[] }>(
        '/api/v1/attention/history',
      )
      return body.items ?? []
    },
  })
}

export function useSaveAttentionDelivery() {
  const qc = useQueryClient()
  return useApiMutation({
    fn: (change: Partial<AttentionDelivery>) =>
      request<AttentionDelivery>('/api/v1/attention/delivery', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(change),
      }),
    invalidate: [],
    onSuccess: (data) => {
      qc.setQueryData(attentionDeliveryKeys.delivery, data)
    },
  })
}

// ref: 578a2a22ec7c
