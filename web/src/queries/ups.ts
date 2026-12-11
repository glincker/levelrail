import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

// Matches internal/api's upsStatusResource.
export interface UpsStatus {
  phase:
    | 'disabled'
    | 'unknown'
    | 'online'
    | 'on_battery'
    | 'stopping'
    | 'stopped'
    | 'restoring'
  status?: string
  charge_percent?: number
  runtime_seconds?: number
  model?: string
  error?: string
  read_at?: string
  stopped: string[]
  has_password: boolean
}

const key = ['system-ups'] as const
const BASE = '/api/v1/system/ups'
const REFRESH_MS = Number(import.meta.env.VITE_UPS_REFRESH_MS ?? 10000)

export function useUpsStatus() {
  return useQuery({
    queryKey: key,
    queryFn: ({ signal }) =>
      apiRequest<UpsStatus>(BASE, {
        signal,
        fallbackMessage: 'fetch ups status failed',
      }),
    refetchInterval: REFRESH_MS,
  })
}

export function useSetUpsPassword() {
  return useApiMutation({
    fn: (password: string) =>
      apiRequest<void>(`${BASE}/password`, {
        method: 'PUT',
        body: { password },
        fallbackMessage: 'save ups password failed',
      }),
    invalidate: [key],
  })
}

export function useRestoreUps() {
  return useApiMutation({
    fn: () =>
      apiRequest<void>(`${BASE}/restore`, {
        method: 'POST',
        fallbackMessage: 'start stopped resources failed',
      }),
    invalidate: [key],
  })
}

// ref: d149fefae4d2
