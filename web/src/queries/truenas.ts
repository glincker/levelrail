import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface TrueNasOverview {
  pools: {
    name: string
    status: string
    healthy: boolean
    size: number
    allocated: number
  }[]
  datasets: { id: string; type: string }[]
  disks: { name: string; model: string; serial: string }[]
  alerts: { level: string; formatted: string }[]
}

export interface TrueNasConnect {
  host: string
  api_key: string
  fingerprint: string
}

export interface TrueNasShare {
  dataset: string
  protocol: 'nfs' | 'smb'
  path?: string
}

const key = ['truenas'] as const
const overviewKey = ['truenas', 'overview'] as const
const BASE = '/api/v1/nas/truenas'

export function useTrueNasStatus(enabled: boolean) {
  return useQuery({
    queryKey: key,
    queryFn: ({ signal }) =>
      apiRequest<{ connected: boolean; host?: string }>(BASE, {
        signal,
        fallbackMessage: 'fetch truenas status failed',
      }),
    enabled,
    retry: false,
  })
}

export function useTrueNasOverview(enabled: boolean) {
  return useQuery({
    queryKey: overviewKey,
    queryFn: ({ signal }) =>
      apiRequest<TrueNasOverview>(`${BASE}/overview`, {
        signal,
        fallbackMessage: 'fetch truenas overview failed',
      }),
    enabled,
    retry: false,
  })
}

export function useConnectTrueNas() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: (body: TrueNasConnect) =>
      apiRequest<void>(BASE, {
        method: 'PUT',
        body,
        fallbackMessage: 'connect truenas failed',
      }),
    invalidate: [key, overviewKey],
  })
}

export function useDisconnectTrueNas() {
  return useApiMutation({
    fn: () =>
      apiRequest<void>(BASE, {
        method: 'DELETE',
        fallbackMessage: 'disconnect truenas failed',
      }),
    invalidate: [key],
  })
}

export function useCreateTrueNasShare() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: ({ dataset, protocol }: TrueNasShare) =>
      apiRequest<TrueNasShare>(`${BASE}/shares`, {
        method: 'POST',
        body: { dataset, protocol, confirm: dataset },
        fallbackMessage: 'create truenas share failed',
      }),
    invalidate: [overviewKey],
  })
}

// ref: ff7cc6a3a516
