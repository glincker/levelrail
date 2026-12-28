import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface UnraidStatus {
  state: string
  parity: { status: string; progress?: number }
  disks: { role: string; name: string; status: string; temp?: number }[]
  shares: { name: string }[]
  problems: string[]
}

export interface UnraidConnect {
  url: string
  api_key: string
  fingerprint: string
}

const key = ['unraid'] as const
const statusKey = ['unraid', 'status'] as const
const BASE = '/api/v1/nas/unraid'

export function useUnraidConnection(enabled: boolean) {
  return useQuery({
    queryKey: key,
    queryFn: ({ signal }) =>
      apiRequest<{ connected: boolean; url?: string }>(BASE, {
        signal,
        fallbackMessage: 'fetch unraid connection failed',
      }),
    enabled,
    retry: false,
  })
}

export function useUnraidStatus(enabled: boolean) {
  return useQuery({
    queryKey: statusKey,
    queryFn: ({ signal }) =>
      apiRequest<UnraidStatus>(`${BASE}/status`, {
        signal,
        fallbackMessage: 'fetch unraid status failed',
      }),
    enabled,
    retry: false,
  })
}

export function useConnectUnraid() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: (body: UnraidConnect) =>
      apiRequest<void>(BASE, {
        method: 'PUT',
        body,
        fallbackMessage: 'connect unraid failed',
      }),
    invalidate: [key, statusKey],
  })
}

export function useDisconnectUnraid() {
  return useApiMutation({
    fn: () =>
      apiRequest<void>(BASE, {
        method: 'DELETE',
        fallbackMessage: 'disconnect unraid failed',
      }),
    invalidate: [key],
  })
}

// ref: 25df15bb29d2
