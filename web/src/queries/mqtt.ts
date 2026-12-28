import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

// Matches internal/api's mqttStatusResource.
export interface MqttStatus {
  enabled: boolean
  broker?: string
  has_password: boolean
  published_at?: string
  entities: number
  error?: string
  states: { topic: string; payload: string }[]
}

const key = ['mqtt'] as const
const BASE = '/api/v1/mqtt'

export function useMqttStatus() {
  return useQuery({
    queryKey: key,
    queryFn: ({ signal }) =>
      apiRequest<MqttStatus>(BASE, {
        signal,
        fallbackMessage: 'fetch mqtt status failed',
      }),
    retry: false,
  })
}

export function useSetMqttPassword() {
  return useApiMutation({
    fn: (password: string) =>
      apiRequest<void>(`${BASE}/password`, {
        method: 'PUT',
        body: { password },
        fallbackMessage: 'save mqtt password failed',
      }),
    invalidate: [key],
  })
}

export function usePublishMqtt() {
  return useApiMutation({
    fn: () =>
      apiRequest<MqttStatus>(`${BASE}/publish`, {
        method: 'POST',
        fallbackMessage: 'publish over mqtt failed',
      }),
    invalidate: [key],
    invalidateOnError: [key],
  })
}

// ref: e41b9330b838
