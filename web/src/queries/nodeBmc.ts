import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface NodeBmc {
  connected: boolean
  url?: string
  status?: {
    model: string
    power: string
    health: string
    sensors: {
      name: string
      kind: string
      reading?: number
      health?: string
    }[]
    events: { created: string; severity: string; message: string }[]
  }
}

export interface BmcConnect {
  url: string
  username: string
  password: string
  fingerprint: string
}

const key = (id: string) => ['node-bmc', id] as const
const path = (id: string) => `/api/v1/nodes/${encodeURIComponent(id)}/bmc`

export function useNodeBmc(id: string, enabled: boolean) {
  return useQuery({
    queryKey: key(id),
    queryFn: ({ signal }) =>
      apiRequest<NodeBmc>(path(id), {
        signal,
        fallbackMessage: 'fetch bmc failed',
      }),
    enabled,
    retry: false,
  })
}

export function useConnectBmc(id: string) {
  return useApiMutation({
    meta: { errorToast: false },
    fn: (body: BmcConnect) =>
      apiRequest<void>(`${path(id)}/connection`, {
        method: 'PUT',
        body,
        fallbackMessage: 'connect bmc failed',
      }),
    invalidate: [key(id)],
  })
}

export function useDisconnectBmc(id: string) {
  return useApiMutation({
    fn: () =>
      apiRequest<void>(`${path(id)}/connection`, {
        method: 'DELETE',
        fallbackMessage: 'disconnect bmc failed',
      }),
    invalidate: [key(id)],
  })
}

export function useBmcPower(id: string) {
  return useApiMutation({
    meta: { errorToast: false },
    fn: (body: { action: 'on' | 'cycle'; confirm: string }) =>
      apiRequest<void>(`${path(id)}/power`, {
        method: 'POST',
        body,
        fallbackMessage: 'change power failed',
      }),
    invalidate: [key(id)],
  })
}

// ref: 7f50d1706db7
