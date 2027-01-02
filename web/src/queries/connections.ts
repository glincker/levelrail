// Queries for the integrations hub (internal/api connections).

import { queryOptions, useQuery } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { apiRequest } from '../lib/apiRequest'
import type {
  CatalogEntry,
  Connection,
  ConnectionCatalogResponse,
  ConnectionListResponse,
} from '../types/connections'
import { CATALOG_STALE_MS } from '../lib/queryStale'

export const connectionKeys = {
  all: ['connections'] as const,
  list: () => [...connectionKeys.all, 'list'] as const,
  catalog: () => [...connectionKeys.all, 'catalog'] as const,
}

async function getJson<T>(
  url: string,
  what: string,
  signal?: AbortSignal,
): Promise<T> {
  return apiRequest<T>(url, { fallbackMessage: `${what} failed`, signal })
}

// A null or missing array is an empty list, never a crash.
export async function fetchConnections(
  signal?: AbortSignal,
): Promise<Connection[]> {
  const body = await getJson<ConnectionListResponse | null>(
    '/api/v1/connections',
    'fetch connections',
    signal,
  )
  return body?.connections ?? []
}

export async function fetchConnectionCatalog(
  signal?: AbortSignal,
): Promise<CatalogEntry[]> {
  const body = await getJson<ConnectionCatalogResponse | null>(
    '/api/v1/connections/catalog',
    'fetch integration catalog',
    signal,
  )
  return body?.catalog ?? []
}

export function connectionsQueryOptions() {
  return queryOptions({
    queryKey: connectionKeys.list(),
    queryFn: ({ signal }) => fetchConnections(signal),
  })
}

export function connectionCatalogQueryOptions() {
  return queryOptions({
    queryKey: connectionKeys.catalog(),
    staleTime: CATALOG_STALE_MS,
    queryFn: ({ signal }) => fetchConnectionCatalog(signal),
  })
}

export function useConnections() {
  return useQuery(connectionsQueryOptions())
}

export function useConnectionCatalog() {
  return useQuery(connectionCatalogQueryOptions())
}

export interface ConnectionDates {
  ref: string
  scope_type: string
  scope_id: string
  expires_at?: string
  rotate_after?: string
}

export function useSetConnectionDates() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: async ({ ref, ...body }: ConnectionDates) => {
      return apiRequest<Connection>(
        `/api/v1/connections/${encodeURIComponent(ref)}/meta`,
        { method: 'PUT', body, fallbackMessage: 'save dates failed' },
      )
    },
    invalidate: [connectionKeys.all],
  })
}
