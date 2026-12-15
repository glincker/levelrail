// Matches internal/awshub and /api/v1/aws (root only, read-only inventory).

import { keepPreviousData, queryOptions, useQuery } from '@tanstack/react-query'
import { pollMs } from '../lib/pollTier'
import { useApiMutation } from './useApiMutation'
import { cfRequest } from './cloudflareApi'

export type AwsKind = 'instances' | 'security_groups' | 'vpcs' | 'hosted_zones'

export const AWS_KINDS: readonly AwsKind[] = [
  'instances',
  'security_groups',
  'vpcs',
  'hosted_zones',
]

export interface AwsCheck {
  status: 'active' | 'limited' | 'invalid'
  valid: boolean
  readable_kinds: string[]
  missing_kinds: string[]
  counts: Record<string, number> | null
  account?: string
  checked_at: string
}

export interface AwsStatus {
  connected: boolean
  region?: string
  mode?: string
  check?: AwsCheck
  checked_at?: string
  help: { token_url: string; scope: string }
}

export interface AwsItem {
  provider: string
  kind: string
  id: string
  name: string
  status: string
  location: string
  labels: Record<string, string> | null
  created_at: string
  attrs: Record<string, string> | null
}

export interface AwsInventory {
  kind: AwsKind
  items: AwsItem[]
  total: number
  limit: number
  offset: number
}

export interface AwsConnectInput {
  region: string
  access_key_id?: string
  secret_access_key?: string
  role_arn?: string
  allow_narrower?: boolean
}

const BASE = '/api/v1/aws'
export const awsKey = ['aws'] as const
export const awsStatusKey = [...awsKey, 'status'] as const
const inventoryKey = [...awsKey, 'inventory'] as const

// Page size is a deployment knob, never a literal in a component.
export const AWS_PAGE_SIZE = (() => {
  const n = Number(import.meta.env.VITE_AWS_PAGE_SIZE)
  return Number.isFinite(n) && n > 0 ? Math.floor(n) : 25
})()

export function awsStatusQueryOptions() {
  return queryOptions({
    queryKey: awsStatusKey,
    retry: false,
    staleTime: pollMs('steady'),
    queryFn: ({ signal }) =>
      cfRequest<AwsStatus>(BASE, {
        signal,
        fallbackMessage: 'fetch aws connection failed',
      }),
  })
}

export function useAwsStatus() {
  return useQuery(awsStatusQueryOptions())
}

export function useConnectAws() {
  return useApiMutation<AwsStatus, AwsConnectInput>({
    meta: { errorToast: false },
    invalidate: [awsKey],
    fn: (input) =>
      cfRequest<AwsStatus>(BASE, {
        method: 'PUT',
        body: input,
        fallbackMessage: 'connect aws failed',
      }),
  })
}

export function useRecheckAws() {
  return useApiMutation<AwsStatus, void>({
    meta: { errorToast: false },
    invalidate: [awsKey],
    fn: () =>
      cfRequest<AwsStatus>(`${BASE}/recheck`, {
        method: 'POST',
        fallbackMessage: 'recheck aws failed',
      }),
  })
}

export function useDisconnectAws() {
  return useApiMutation<null, void>({
    meta: { errorToast: false },
    invalidate: [awsKey],
    fn: () =>
      cfRequest<null>(BASE, {
        method: 'DELETE',
        fallbackMessage: 'disconnect aws failed',
      }),
  })
}

export function awsInventoryQueryOptions(
  kind: AwsKind,
  limit: number,
  offset: number,
) {
  return queryOptions({
    queryKey: [...inventoryKey, kind, limit, offset] as const,
    retry: false,
    staleTime: pollMs('steady'),
    placeholderData: keepPreviousData,
    queryFn: ({ signal }) =>
      cfRequest<AwsInventory>(
        `${BASE}/inventory?kind=${kind}&limit=${limit}&offset=${offset}`,
        { signal, fallbackMessage: 'fetch aws inventory failed' },
      ),
  })
}

export function useAwsInventory(kind: AwsKind, limit: number, offset: number) {
  return useQuery(awsInventoryQueryOptions(kind, limit, offset))
}

// ref: 966dad80f897
