import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { pollMs } from '../lib/pollTier'
import { methodRequest } from '@/lib/apiRequest'

export interface PrivateNetworkMemberNames {
  app: string
  names: string[]
  // Names the app does not answer to: reserved or claimed elsewhere.
  withheld?: string[]
}

export interface PrivateNetwork {
  id: string
  name: string
  project_id?: string
  default_deny: boolean
  members: string[]
  created_at: string
  member_names?: PrivateNetworkMemberNames[]
}

export interface PrivateNetworkRule {
  id: string
  from: string
  to: string
  note?: string
  created_at: string
  member_names?: PrivateNetworkMemberNames[]
}

export interface PrivateNetworkList {
  networks: PrivateNetwork[]
  rules: PrivateNetworkRule[]
}

export interface PrivateNetworkMapApp {
  id: string
  name: string
  project_id?: string
  node_id?: string
  networks: string[]
}

export type EdgeObserved = 'connected' | 'isolated' | 'unknown'
export type EdgeFix = 'allow' | 'reapply' | ''

export interface PrivateNetworkMapEdge {
  a: string
  b: string
  allowed: boolean
  via?: 'network' | 'rule'
  via_name?: string
  rule_id?: string
  cross_node: boolean
  observed: EdgeObserved
  fix?: EdgeFix
}

export interface PrivateNetworkMap {
  apps: PrivateNetworkMapApp[]
  edges: PrivateNetworkMapEdge[]
}

export interface PrivateNetworkInput {
  name: string
  default_deny: boolean
  members: string[]
}

const BASE = '/api/v1/private-networks'

export const privateNetworkKeys = {
  all: ['private-networks'] as const,
  list: ['private-networks', 'list'] as const,
  map: ['private-networks', 'map'] as const,
}

export function privateNetworkListOptions() {
  return queryOptions({
    queryKey: privateNetworkKeys.list,
    queryFn: ({ signal }) =>
      methodRequest<PrivateNetworkList>('GET', BASE, undefined, signal),
  })
}

export function privateNetworkMapOptions() {
  return queryOptions({
    queryKey: privateNetworkKeys.map,
    queryFn: ({ signal }) =>
      methodRequest<PrivateNetworkMap>('GET', `${BASE}/map`, undefined, signal),
    refetchInterval: pollMs('active'),
  })
}

export function usePrivateNetworks() {
  return useQuery(privateNetworkListOptions())
}

export function usePrivateNetworkMap() {
  return useQuery(privateNetworkMapOptions())
}

function useInvalidating<V, R>(fn: (v: V) => Promise<R>) {
  const qc = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: fn,
    onSuccess: () => qc.invalidateQueries({ queryKey: privateNetworkKeys.all }),
  })
}

export function useCreatePrivateNetwork() {
  return useInvalidating((v: PrivateNetworkInput) =>
    methodRequest<{ id: string }>('POST', BASE, v),
  )
}

export function useUpdatePrivateNetwork() {
  return useInvalidating(
    (v: { id: string } & Omit<PrivateNetworkInput, 'name'>) =>
      methodRequest<{ id: string }>(
        'PUT',
        `${BASE}/${encodeURIComponent(v.id)}`,
        {
          default_deny: v.default_deny,
          members: v.members,
        },
      ),
  )
}

export function useDeletePrivateNetwork() {
  return useInvalidating((id: string) =>
    methodRequest<{ deleted: boolean }>(
      'DELETE',
      `${BASE}/${encodeURIComponent(id)}`,
    ),
  )
}

export function useCreatePrivateNetworkRule() {
  return useInvalidating((v: { from: string; to: string; note?: string }) =>
    methodRequest<{ id: string }>('POST', `${BASE}/rules`, v),
  )
}

export function useDeletePrivateNetworkRule() {
  return useInvalidating((id: string) =>
    methodRequest<{ deleted: boolean }>(
      'DELETE',
      `${BASE}/rules/${encodeURIComponent(id)}`,
    ),
  )
}

export function useApplyPrivateNetworks() {
  return useInvalidating(() =>
    methodRequest<{ enforced: boolean }>('POST', `${BASE}/apply`),
  )
}
