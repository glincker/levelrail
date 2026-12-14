// Matches the deploy-freezes API (internal/api deploy freeze handlers).

import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export type FreezeKind = 'once' | 'weekly'
export type FreezeScope = 'all' | 'environment' | 'apps'

export interface DeployFreeze {
  id: string
  name: string
  kind: FreezeKind
  starts_at?: string
  ends_at?: string
  weekdays?: number[]
  start_time?: string
  duration_minutes?: number
  timezone: string
  scope: FreezeScope
  environment?: string
  apps?: string[]
  reason?: string
  enabled: boolean
  created_by?: string
  created_at: string
  updated_at: string
}

export type DeployFreezeInput = Omit<
  DeployFreeze,
  'id' | 'created_by' | 'created_at' | 'updated_at'
>

export interface ActiveFreeze {
  frozen: boolean
  until?: string
  freeze?: DeployFreeze
}

export const deployFreezeKeys = {
  all: ['deploy-freezes'] as const,
  list: () => [...deployFreezeKeys.all, 'list'] as const,
  active: () => [...deployFreezeKeys.all, 'active'] as const,
}

const BASE = '/api/v1/deploy-freezes'

export function useDeployFreezes() {
  return useQuery({
    queryKey: deployFreezeKeys.list(),
    retry: false,
    queryFn: ({ signal }) =>
      apiRequest<DeployFreeze[]>(BASE, {
        signal,
        fallbackMessage: 'fetch deploy freezes failed',
      }),
  })
}

export function useActiveFreeze() {
  return useQuery({
    queryKey: deployFreezeKeys.active(),
    retry: false,
    refetchInterval: 60_000,
    queryFn: ({ signal }) =>
      apiRequest<ActiveFreeze>(`${BASE}/active`, {
        signal,
        fallbackMessage: 'fetch active freeze failed',
      }),
  })
}

export function useSaveDeployFreeze() {
  return useApiMutation<
    DeployFreeze,
    { id: string | null; body: DeployFreezeInput }
  >({
    meta: { errorToast: false },
    invalidate: [deployFreezeKeys.all],
    fn: ({ id, body }) =>
      apiRequest<DeployFreeze>(
        id === null ? BASE : `${BASE}/${encodeURIComponent(id)}`,
        {
          method: id === null ? 'POST' : 'PUT',
          body,
          fallbackMessage: 'save deploy freeze failed',
        },
      ),
  })
}

export function useDeleteDeployFreeze() {
  return useApiMutation<null, string>({
    meta: { errorToast: false },
    invalidate: [deployFreezeKeys.all],
    fn: (id) =>
      apiRequest<null>(`${BASE}/${encodeURIComponent(id)}`, {
        method: 'DELETE',
        fallbackMessage: 'delete deploy freeze failed',
      }),
  })
}

// ref: e3b56b2032fb
